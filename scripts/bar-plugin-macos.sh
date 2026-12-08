#!/bin/zsh
# Builds GoobLink's GoobBar plugin as a bundle GoobBar can run: bin/GoobLink.goobplugin, signed as
# dev.goob.link.bar with the Goob team's identity, or with the same certificate of your own as GoobBar (GoobBar
# starts an installed first-party plugin only when it is signed the way GoobBar is). With --install it is copied into GoobBar's Plugins folder; GoobBar picks it up at its next start
# (or add the bundle in GoobBar's settings: Plugins > Add Plugin…).
#   GOOBLINK_SIGN_ID="<identity>" scripts/bar-plugin-macos.sh [--install]
set -euo pipefail
cd "${0:A:h}/.."
: "${GOOBLINK_SIGN_ID:?set GOOBLINK_SIGN_ID to the code-signing identity GoobBar is signed with (a team's, or a certificate of your own: GoobBar's README, "No Apple developer account?")}"
B=bin/GoobLink.goobplugin
rm -rf "$B"
mkdir -p "$B/Contents/MacOS"
go build -o "$B/Contents/MacOS/gooblinkbar" ./cmd/gooblinkbar
cat > "$B/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>dev.goob.link.bar</string>
  <key>CFBundleName</key><string>GoobLink</string>
  <key>CFBundleExecutable</key><string>gooblinkbar</string>
  <key>CFBundlePackageType</key><string>BNDL</string>
  <key>CFBundleShortVersionString</key><string>0.1</string>
</dict></plist>
PLIST
scripts/sign-macos.sh "$B" dev.goob.link.bar
if [[ "${1:-}" == "--install" ]]; then
  D="${GOOBBAR_HOME:-$HOME/Library/Application Support/GoobBar}/Plugins"
  mkdir -p "$D"
  rm -rf "$D/dev.goob.link.bar.goobplugin"
  cp -R "$B" "$D/dev.goob.link.bar.goobplugin"
  echo "installed: $D/dev.goob.link.bar.goobplugin"
fi
