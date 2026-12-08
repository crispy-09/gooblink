#!/usr/bin/env bash
# Builds GoobLink from this checkout and installs it for the current user (macOS and Linux).
# Run with --help for the options. Nothing is downloaded except GoobKit (asked first) and the npm and Go
# packages the build needs; nothing outside the install targets below is written, apart from this checkout's
# own build output (bin/, frontend/node_modules, frontend/dist, frontend/bindings).
set -eu

APP_NAME=GoobLink
BUNDLE_ID=dev.goob.link
GOOBKIT_URL=https://github.com/crispy-09/goobkit.git
STATE_NAME=.gooblink-install # written next to the app (macOS) or in the prefix (Linux)

REPO=$(cd "$(dirname "$0")/.." && pwd)
GOOBKIT="$(dirname "$REPO")/GoobKit"
OS=$(uname -s)

usage() {
	cat <<'EOF'
Usage: scripts/install.sh [options]

Builds GoobLink from this checkout and installs it for you (no sudo).

  macOS   ~/Applications/GoobLink.app             (--system: /Applications/GoobLink.app)
  Linux   ~/.local/opt/goob/GoobLink               the program
          ~/.local/share/applications/dev.goob.link.desktop
          ~/.local/share/icons/hicolor/512x512/apps/GoobLink.png

Options:
  --prefix DIR   install into DIR instead (macOS: DIR/GoobLink.app; Linux: DIR/GoobLink;
                 the Linux launcher and icon still go to ~/.local/share so menus find them)
  --system       macOS only: install into /Applications
  --yes          don't ask (clone GoobKit next to this folder, replace an earlier install)
  --sign-id ID   macOS: sign with this code-signing identity (name or SHA-1, as
                 `security find-identity -p codesigning` lists them); the same as setting
                 GOOBLINK_SIGN_ID. Remembered for updates. No Apple developer account? Make your
                 own certificate: GoobBar's README, "No Apple developer account?"
  --no-bar-plugin  macOS: don't build GoobLink's plugin for GoobBar (the Touch Bar). With a signing
                 identity it is otherwise built too and put in GoobBar's Plugins folder, where GoobBar
                 finds it at its next start; without one it can't be made (GoobBar only runs plugins
                 signed by the same team, or with the same certificate, as itself).
  --uninstall    remove what this script installed (never settings or the pairing key)
  -h, --help     this text

Environment:
  GOOBLINK_SIGN_ID   macOS: a code-signing identity; the app is then signed with it through
                     scripts/sign-macos.sh instead of ad hoc (see README, "Install")

Needs Go, Node.js 20+ with npm, the Wails v3 command line (wails3) at the version in go.mod,
GoobKit in ../GoobKit, and the Xcode command line tools (macOS) or the GTK 3 and
WebKitGTK 4.1 development packages (Linux). Missing pieces are named with how to get them.
EOF
}

say() { printf '%s\n' "$*"; }
warn() { printf '%s\n' "$*" >&2; }
die() {
	printf 'install.sh: %s\n' "$*" >&2
	exit 1
}

PREFIX=""
SYSTEM=0
YES=0
UNINSTALL=0
BAR_PLUGIN=1
while [ $# -gt 0 ]; do
	case "$1" in
	--prefix)
		[ $# -ge 2 ] && [ -n "$2" ] || die "--prefix needs a folder"
		PREFIX=$2
		shift 2
		;;
	--prefix=*)
		PREFIX=${1#--prefix=}
		[ -n "$PREFIX" ] || die "--prefix needs a folder"
		shift
		;;
	--system)
		SYSTEM=1
		shift
		;;
	--yes | -y)
		YES=1
		shift
		;;
	--uninstall)
		UNINSTALL=1
		shift
		;;
	--sign-id)
		[ $# -ge 2 ] && [ -n "$2" ] || die "--sign-id needs an identity"
		GOOBLINK_SIGN_ID=$2
		export GOOBLINK_SIGN_ID
		shift 2
		;;
	--sign-id=*)
		GOOBLINK_SIGN_ID=${1#--sign-id=}
		export GOOBLINK_SIGN_ID
		shift
		;;
	--no-bar-plugin)
		BAR_PLUGIN=0
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*) die "unknown option: $1 (see --help)" ;;
	esac
done

case "$OS" in
Darwin | Linux) ;;
*) die "this script is for macOS and Linux; on Windows see README, \"Install\"" ;;
esac
[ "$SYSTEM" = 1 ] && [ "$OS" != Darwin ] && die "--system is macOS only (on Linux use --prefix; this script never uses sudo)"
[ "$SYSTEM" = 1 ] && [ -n "$PREFIX" ] && die "use --system or --prefix, not both"

# ask QUESTION: yes with --yes; otherwise a y/N answer from the terminal; no terminal means no.
ask() {
	[ "$YES" = 1 ] && return 0
	if [ -t 0 ]; then
		printf '%s [y/N] ' "$1"
		read -r answer || return 1
		case "$answer" in y | Y | yes | YES) return 0 ;; esac
		return 1
	fi
	return 1
}

# Absolute form of a folder that may not exist yet.
absdir() {
	case "$1" in
	/*) printf '%s' "${1%/}" ;;
	*) printf '%s/%s' "$(pwd)" "${1%/}" ;;
	esac
}

# The install targets.
if [ "$OS" = Darwin ]; then
	if [ "$SYSTEM" = 1 ]; then
		PREFIX=/Applications
	elif [ -z "$PREFIX" ]; then
		PREFIX="$HOME/Applications"
	fi
	PREFIX=$(absdir "$PREFIX")
	TARGET="$PREFIX/$APP_NAME.app"
	EXE="$TARGET/Contents/MacOS/$APP_NAME"
	STATE="$PREFIX/$STATE_NAME"
	SETTINGS_AT="$HOME/Library/Application Support/$BUNDLE_ID (settings, control socket), the login keychain item \"$BUNDLE_ID\" (pairing key), $HOME/Library/Caches/$BUNDLE_ID"
else
	[ -n "$PREFIX" ] || PREFIX="$HOME/.local/opt/goob"
	PREFIX=$(absdir "$PREFIX")
	TARGET="$PREFIX/$APP_NAME"
	EXE="$TARGET"
	STATE="$PREFIX/$STATE_NAME"
	DATA_HOME=${XDG_DATA_HOME:-$HOME/.local/share}
	DESKTOP="$DATA_HOME/applications/$BUNDLE_ID.desktop"
	ICON="$DATA_HOME/icons/hicolor/512x512/apps/$APP_NAME.png"
	SETTINGS_AT="${XDG_CONFIG_HOME:-$HOME/.config}/$BUNDLE_ID (settings), the Secret Service item \"$BUNDLE_ID\" (pairing key), ${XDG_CACHE_HOME:-$HOME/.cache}/$BUNDLE_ID"
	case "$TARGET" in
	*[\"\`\$\\%]*) die "the install path may not contain \" \` \$ \\ or % (they can't be written into a desktop file safely)" ;;
	esac
fi

# Is the installed program running? Matches processes whose command line starts with its path.
running() {
	P="$EXE" ps -A -o args= 2>/dev/null | P="$EXE" awk 'index($0, ENVIRON["P"]) == 1 { found = 1 } END { exit !found }'
}

# The value of KEY in the state file, if there is one.
state_get() {
	[ -f "$STATE" ] || return 0
	sed -n "s/^$1=//p" "$STATE" | head -n 1
}

bundle_id_of() {
	/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$1/Contents/Info.plist" 2>/dev/null || true
}

if [ "$UNINSTALL" = 1 ]; then
	[ -f "$STATE" ] || die "nothing installed by this script at $PREFIX (no $STATE_NAME there). For another location pass the same --prefix or --system as when installing."
	if running; then die "GoobLink is running from $EXE: quit it first (menu bar or tray icon › Quit), then run this again"; fi
	removed=0
	if [ "$OS" = Darwin ]; then
		if [ -d "$TARGET" ]; then
			[ "$(bundle_id_of "$TARGET")" = "$BUNDLE_ID" ] || die "$TARGET is not GoobLink ($BUNDLE_ID); left alone"
			rm -rf -- "$TARGET"
			say "removed $TARGET"
			removed=1
		fi
		plug=$(state_get bar_plugin)
		case "$plug" in
		*/Plugins/dev.goob.link.bar.goobplugin)
			if [ -d "$plug" ]; then
				rm -rf -- "$plug"
				say "removed $plug (GoobBar stops showing it at its next start)"
			fi
			;;
		esac
	else
		if [ -f "$TARGET" ]; then
			rm -f -- "$TARGET"
			say "removed $TARGET"
			removed=1
		fi
		for f in "$(state_get desktop)" "$(state_get icon)"; do
			[ -n "$f" ] && [ -f "$f" ] || continue
			case "$f" in
			*.desktop) grep -q '^X-GoobLink-Installer=1$' "$f" || {
				warn "$f was not written by this script; left alone"
				continue
			} ;;
			esac
			rm -f -- "$f"
			say "removed $f"
		done
		command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$DATA_HOME/applications" >/dev/null 2>&1 || true
	fi
	rm -f -- "$STATE"
	rmdir -- "$PREFIX" 2>/dev/null || true # only if nothing else is in it
	[ "$removed" = 1 ] || say "(the app itself was already gone)"
	say ""
	say "Left in place (yours to delete if you want): $SETTINGS_AT."
	say "If you had turned on start at login, that entry stays too: turn it off in GoobLink (General) before uninstalling, or remove it in your system's login items."
	say "The phone app is separate: uninstall it on the phone."
	exit 0
fi

# ---------------------------------------------------------------------------------------------------------
# Prerequisites: collect everything missing, then stop once with the whole list.

missing=""
need() { missing="$missing
  - $*"; }

# version_ge A B: is dotted version A at least B?
version_ge() {
	awk -v a="$1" -v b="$2" 'BEGIN {
		n = split(a, x, "."); m = split(b, y, ".");
		for (i = 1; i <= (n > m ? n : m); i++) { if (x[i] + 0 > y[i] + 0) exit 0; if (x[i] + 0 < y[i] + 0) exit 1 }
		exit 0 }'
}

GO_WANT=$(sed -n 's/^go \([0-9.]*\).*/\1/p' "$REPO/go.mod")
WAILS_WANT=$(sed -n 's/^[[:space:]]*github.com\/wailsapp\/wails\/v3 \(v[0-9.]*\).*/\1/p' "$REPO/go.mod" | head -n 1)
WAILS_GET="go install github.com/wailsapp/wails/v3/cmd/wails3@$WAILS_WANT"

if command -v go >/dev/null 2>&1; then
	have=$(go env GOVERSION 2>/dev/null | sed 's/^go//; s/[^0-9.].*//')
	version_ge "${have:-0}" "$GO_WANT" || need "Go $GO_WANT or newer (found ${have:-an unknown version}): https://go.dev/dl/"
	PATH="$PATH:$(go env GOPATH)/bin" # where go install puts wails3
	export PATH
else
	need "Go $GO_WANT or newer: https://go.dev/dl/ (or your package manager)"
fi

if command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
	have=$(node --version | sed 's/^v//')
	version_ge "$have" 20 || need "Node.js 20 or newer (found $have): https://nodejs.org/"
else
	need "Node.js 20 or newer with npm: https://nodejs.org/ (or your package manager)"
fi

if command -v wails3 >/dev/null 2>&1; then
	have=$(wails3 version 2>&1 | head -n 1 | tr -d '[:space:]') # it prints to stderr
	[ "$have" = "$WAILS_WANT" ] || need "the Wails command line at $WAILS_WANT (found ${have:-an unknown version}): $WAILS_GET"
else
	need "the Wails v3 command line (wails3) at $WAILS_WANT: $WAILS_GET"
fi

if [ "$OS" = Darwin ]; then
	if ! xcode-select -p >/dev/null 2>&1 || ! xcrun --find clang >/dev/null 2>&1; then
		need "the Xcode command line tools: xcode-select --install"
	fi
else
	command -v gcc >/dev/null 2>&1 || command -v clang >/dev/null 2>&1 || need "a C compiler (gcc or clang; without one Wails tries to build in Docker instead):
      Debian, Ubuntu: sudo apt install build-essential   Fedora: sudo dnf install gcc   Arch: sudo pacman -S --needed base-devel"
	if ! command -v pkg-config >/dev/null 2>&1; then
		need "pkg-config and the GTK 3 / WebKitGTK 4.1 development packages:
      Debian, Ubuntu:  sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
      Fedora:          sudo dnf install gcc pkgconf-pkg-config gtk3-devel webkit2gtk4.1-devel
      Arch:            sudo pacman -S --needed base-devel pkgconf gtk3 webkit2gtk-4.1"
	elif ! pkg-config --exists gtk+-3.0 webkit2gtk-4.1; then
		need "the GTK 3 and WebKitGTK 4.1 development packages:
      Debian, Ubuntu:  sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev
      Fedora:          sudo dnf install gtk3-devel webkit2gtk4.1-devel
      Arch:            sudo pacman -S --needed gtk3 webkit2gtk-4.1"
	fi
fi
command -v git >/dev/null 2>&1 || need "git"

# GoobKit, next to this folder, named exactly GoobKit.
if [ ! -d "$GOOBKIT" ]; then
	for other in "$(dirname "$REPO")"/goobkit "$(dirname "$REPO")"/Goobkit; do
		if [ -d "$other" ] && [ "$other" != "$GOOBKIT" ]; then
			die "found $other, but it must be named exactly GoobKit (go.mod and frontend/package.json point at ../GoobKit): rename it, then run this again"
		fi
	done
fi
if [ -n "$missing" ]; then
	warn "Missing before GoobLink can be built:$missing"
	[ -d "$GOOBKIT" ] || warn "  - GoobKit next to this folder ($GOOBKIT): this script offers to clone it once the above is there"
	exit 1
fi
if [ ! -d "$GOOBKIT" ]; then
	say "GoobLink needs GoobKit (the suite's design system) at $GOOBKIT."
	if ask "Clone $GOOBKIT_URL there now?"; then
		git clone "$GOOBKIT_URL" "$GOOBKIT"
	else
		die "GoobKit is missing: git clone $GOOBKIT_URL \"$GOOBKIT\", then run this again"
	fi
fi
[ -f "$GOOBKIT/go/theme/go.mod" ] && [ -f "$GOOBKIT/ui/package.json" ] || die "$GOOBKIT doesn't look like GoobKit (no go/theme or ui)"

# ---------------------------------------------------------------------------------------------------------
# Before building: will the install be allowed?

if running; then die "GoobLink is running from $EXE: quit it first (menu bar or tray icon › Quit); this script doesn't stop it"; fi
mkdir -p -- "$PREFIX" 2>/dev/null || die "can't create $PREFIX"
[ -w "$PREFIX" ] || die "$PREFIX isn't writable by you (this script never uses sudo); choose another --prefix"
if [ -e "$TARGET" ]; then
	if [ "$OS" = Darwin ]; then
		id=$(bundle_id_of "$TARGET")
		[ "$id" = "$BUNDLE_ID" ] || die "$TARGET exists and is not this GoobLink (its id is \"${id:-unknown}\", not $BUNDLE_ID): move it away or install with --prefix"
	fi
	if [ ! -f "$STATE" ]; then
		ask "$TARGET exists but wasn't installed by this script. Replace it?" || die "left $TARGET alone"
	fi
fi

# ---------------------------------------------------------------------------------------------------------
# Build, the way the README documents it.

cd "$REPO"
say "== Installing the page's packages (npm ci)"
(cd frontend && npm ci --no-audit --no-fund)

PLUGIN_AT=""
if [ "$OS" = Darwin ]; then
	# An update signs as the install did, without the identity having to be given again.
	if [ -z "${GOOBLINK_SIGN_ID:-}" ] && [ -f "$STATE" ]; then
		GOOBLINK_SIGN_ID=$(state_get sign_id)
		[ -n "$GOOBLINK_SIGN_ID" ] && export GOOBLINK_SIGN_ID
	fi
	say "== Building (wails3 package)"
	wails3 package
	BUILT="$REPO/bin/$APP_NAME.app"
	[ -d "$BUILT" ] || die "the build made no $BUILT"
	if [ -n "${GOOBLINK_SIGN_ID:-}" ]; then
		say "== Signing with GOOBLINK_SIGN_ID"
		scripts/sign-macos.sh "$BUILT"   # says which trust mode it has (team or own certificate)
		SIGNED=identity
		if [ "$BAR_PLUGIN" = 1 ]; then
			say "== Building GoobLink's plugin for GoobBar (the Touch Bar)"
			scripts/bar-plugin-macos.sh --install
			PLUGIN_AT="${GOOBBAR_HOME:-$HOME/Library/Application Support/GoobBar}/Plugins/dev.goob.link.bar.goobplugin"
		fi
	else
		SIGNED=adhoc # wails3 package signs ad hoc
		say "trust mode: ad hoc: nobody (trusts no other Goob app)"
	fi
else
	say "== Building (wails3 build EXTRA_TAGS=gtk3)"
	wails3 build EXTRA_TAGS=gtk3
	BUILT="$REPO/bin/$APP_NAME"
	[ -f "$BUILT" ] || die "the build made no $BUILT"
	SIGNED=none
fi

# The app may have been started while it built.
if running; then die "GoobLink was started while it built: quit it, then run this again (the build is in $BUILT)"; fi

# ---------------------------------------------------------------------------------------------------------
# Install: copy beside the target, then swap.

NEW="$TARGET.new.$$"
rm -rf -- "$NEW"
if [ "$OS" = Darwin ]; then
	ditto "$BUILT" "$NEW"
	codesign --verify --deep --strict "$NEW" || die "the copied app's signature doesn't verify"
	rm -rf -- "$TARGET"
	mv -- "$NEW" "$TARGET"
else
	cp -- "$BUILT" "$NEW"
	chmod 755 "$NEW"
	mv -f -- "$NEW" "$TARGET"
	mkdir -p -- "$(dirname "$DESKTOP")" "$(dirname "$ICON")"
	cp -- "$REPO/build/appicon.png" "$ICON"
	cat >"$DESKTOP" <<EOF
[Desktop Entry]
Type=Application
Version=1.0
Name=GoobLink
Comment=Links an Android phone and this computer
Exec="$TARGET"
Icon=$APP_NAME
Terminal=false
Categories=Utility;
StartupWMClass=$APP_NAME
X-GoobLink-Installer=1
EOF
	command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$(dirname "$DESKTOP")" >/dev/null 2>&1 || true
	command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q -t "$DATA_HOME/icons/hicolor" >/dev/null 2>&1 || true
fi

{
	say "# Written by GoobLink's scripts/install.sh: what it installed, so update.sh and --uninstall can find it."
	say "version=1"
	say "prefix=$PREFIX"
	say "system=$SYSTEM"
	say "app=$TARGET"
	say "signed=$SIGNED"
	[ -n "${GOOBLINK_SIGN_ID:-}" ] && [ "$SIGNED" = identity ] && say "sign_id=$GOOBLINK_SIGN_ID"
	[ -n "$PLUGIN_AT" ] && say "bar_plugin=$PLUGIN_AT"
	say "source=$REPO"
	[ "$OS" = Linux ] && say "desktop=$DESKTOP" && say "icon=$ICON"
	say "commit=$(git -C "$REPO" rev-parse --short HEAD 2>/dev/null || echo unknown)"
	say "goobkit=$(git -C "$GOOBKIT" rev-parse --short HEAD 2>/dev/null || echo unknown)"
} >"$STATE"
chmod 600 "$STATE"

say ""
say "Installed: $TARGET"
if [ -n "$PLUGIN_AT" ]; then
	say "Touch Bar plugin: $PLUGIN_AT"
	say "  GoobBar (signed with the same team or the same certificate) shows it after you quit and reopen GoobBar; its switches are in"
	say "  GoobBar's settings under Plugins, and GoobLink's own switch is Settings > General > Touch Bar."
fi
[ "$OS" = Linux ] && say "Launcher:  $DESKTOP" && say "Icon:      $ICON"
if [ "$SIGNED" = adhoc ]; then
	say ""
	say "This build is signed ad hoc (GOOBLINK_SIGN_ID was not set). On macOS that means:"
	say "  - GoobLink's command line (GoobLink --status, --ring, ...) can't reach the running app: its control"
	say "    channel accepts only programs signed the same way as the app (same team or same certificate);"
	say "  - it can't connect to media sources (GoobMusic and others) and the GoobBar Touch Bar plugin can't be"
	say "    used with it: both check a signature with a certificate;"
	say "  - macOS may ask again for Bluetooth, notification or keychain access after each update, since every"
	say "    ad hoc build has a new signature."
	say "  Pairing and the link to the phone aren't known to need a team signature, but an ad hoc build has"
	say "  not been tried with a real phone. See README, \"Install\", for signing with your own Apple Development identity,"
	say "  or with a certificate you make yourself (GoobBar's README, \"No Apple developer account?\")."
fi
if [ "$OS" = Linux ]; then
	say ""
	say "GoobLink on Linux had not been built with its window or run by its author: see README, \"Status\"."
	say "Clipboard sync needs wl-clipboard (Wayland) or xclip (X11); Bluetooth needs BlueZ running."
fi
say ""
say "Your settings and the pairing key live outside the app: $SETTINGS_AT."
again=""
if [ "$SYSTEM" = 1 ]; then
	again=" --system"
elif [ "$OS" = Darwin ] && [ "$PREFIX" != "$HOME/Applications" ]; then
	again=" --prefix \"$PREFIX\""
elif [ "$OS" = Linux ] && [ "$PREFIX" != "$HOME/.local/opt/goob" ]; then
	again=" --prefix \"$PREFIX\""
fi
say "Update later with scripts/update.sh$again; remove with scripts/install.sh --uninstall$again."
