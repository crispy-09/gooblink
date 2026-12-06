#!/bin/zsh
# Signs bin/GoobLink.app (made by `wails3 package`) with the Goob team's identity, so it can connect to media
# sources (GoobKit's contract: the App Group <TeamID>.dev.goob, the team checked on both sides). Adapted from
# GoobMusic's script of the same name.
#   GOOBLINK_SIGN_ID="<identity>" scripts/sign-macos.sh [path/to/GoobLink.app] [identifier]
#   GOOBLINK_SIGN_ID="<identity>" scripts/sign-macos.sh --tool <binary> <identifier>   (a development tool)
# The identifier defaults to dev.goob.link (the bundle id). The sources' list of consumers (GoobKit
# mediasource.KnownConsumers) names dev.gooblink.mac, so until that list changes, a build that should reach the
# sources is signed below it: dev.gooblink.mac.next (see docs/feedback.md).
# The Team ID is read from the identity at signing time and written only to a temporary entitlements file.
# --timestamp=none: a development signature.
set -euo pipefail
cd "${0:A:h}/.."
SIGN="${GOOBLINK_SIGN_ID:?set GOOBLINK_SIGN_ID to a code-signing identity of the Goob team}"

# codesign, showing its output only when it fails ("replacing existing signature" is expected)
sign() {
  local out
  out=$(codesign "$@" 2>&1) || { print -u2 -- "$out"; print -u2 "codesign failed: $*"; exit 1 }
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# the Team ID of the identity: sign a scratch copy of a tiny program and read it back
cp /usr/bin/true "$TMP/probe"
sign --force -s "$SIGN" "$TMP/probe"
TEAM=$(codesign -dv "$TMP/probe" 2>&1 | sed -n 's/^TeamIdentifier=//p')
[[ "$TEAM" =~ ^[A-Z0-9]{10}$ ]] || { echo "no Team ID in that identity's certificate" >&2; exit 1 }

ENT="$TMP/goob.entitlements"
cat > "$ENT" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>com.apple.security.application-groups</key><array><string>$TEAM.dev.goob</string></array>
</dict></plist>
PLIST

if [[ "${1:-}" == "--tool" ]]; then
  [[ -f "${2:-}" && -n "${3:-}" ]] || { echo "usage: $0 --tool <binary> <identifier>" >&2; exit 1 }
  sign --force --options runtime --timestamp=none --identifier "$3" --entitlements "$ENT" -s "$SIGN" "$2"
  echo "signed: $2 as $3"
  exit 0
fi

APP="${1:-bin/GoobLink.app}"
ID="${2:-dev.goob.link}"
[[ -d "$APP" ]] || { echo "no $APP: run wails3 package first" >&2; exit 1 }
sign --force --deep --options runtime --timestamp=none --identifier "$ID" --entitlements "$ENT" -s "$SIGN" "$APP"
sign --verify --strict "$APP"
echo "signed: $APP as $ID"
