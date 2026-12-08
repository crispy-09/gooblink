#!/bin/zsh
# Signs bin/GoobLink.app (made by `wails3 package`) with the Goob team's identity, or with a certificate of your own
# that has no Team ID, so it can connect to media sources and GoobBar (GoobKit's contract: the team, or the same
# certificate, checked on both sides; the App Group <TeamID>.dev.goob for a team). Adapted from GoobMusic's script.
# No Apple developer account? See GoobBar's README, "No Apple developer account? Make your own signing certificate".
#   GOOBLINK_SIGN_ID="<identity>" scripts/sign-macos.sh [path/to/GoobLink.app] [identifier]
#   GOOBLINK_SIGN_ID="<identity>" scripts/sign-macos.sh --tool <binary> <identifier>   (a development tool)
# The identifier defaults to dev.goob.link (the bundle id), which the sources' list of consumers (GoobKit
# mediasource.KnownConsumers) names.
# The Team ID is read from the identity at signing time and written only to a temporary entitlements file. One
# line says which trust mode the build has.
# --timestamp=none: a development signature.
set -euo pipefail
cd "${0:A:h}/.."
SIGN="${GOOBLINK_SIGN_ID:?set GOOBLINK_SIGN_ID to a code-signing identity (the Goob team's, or a certificate of your own: GoobBar's README, "No Apple developer account?")}"

# codesign, showing its output only when it fails ("replacing existing signature" is expected)
sign() {
  local out
  out=$(codesign "$@" 2>&1) || { print -u2 -- "$out"; print -u2 "codesign failed: $*"; exit 1 }
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# How the identity signs, which decides the trust mode: team (a Team ID in its certificate: the App Group
# entitlement <TeamID>.dev.goob), own certificate (a certificate without a Team ID, such as one made in Keychain
# Access: the Goob apps signed with that same certificate trust each other, and no App Group, which needs a Team
# ID), or no certificate at all (refused: such a build trusts nobody; leave the identity out for ad hoc).
cp /usr/bin/true "$TMP/probe"
sign --force -s "$SIGN" "$TMP/probe"
TEAM=$(codesign -dv "$TMP/probe" 2>&1 | sed -n 's/^TeamIdentifier=//p')
if [[ "$TEAM" =~ ^[A-Z0-9]{10}$ ]]; then
  MODE=team
elif [[ -n "$(codesign -dvv "$TMP/probe" 2>&1 | sed -n 's/^Authority=//p')" ]]; then
  MODE=cert TEAM=""
else
  echo "that identity signs without a certificate; use a code-signing certificate (no Apple developer account? GoobBar's README, \"No Apple developer account? Make your own signing certificate\")" >&2; exit 1
fi
if [[ $MODE == team ]]; then echo "trust mode: team (trusts the Goob apps signed by the same team)"
else echo "trust mode: own certificate (trusts the Goob apps signed with this same certificate; sign them all with it)"; fi

ENT="$TMP/goob.entitlements"
if [[ $MODE == team ]]; then
  cat > "$ENT" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>com.apple.security.application-groups</key><array><string>$TEAM.dev.goob</string></array>
</dict></plist>
PLIST
else
  cat > "$ENT" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
</dict></plist>
PLIST
fi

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
