#!/usr/bin/env bash
# Updates an install made by scripts/install.sh: pulls this checkout and ../GoobKit (fast-forward only), then
# builds and installs again with the options of the last install. There is no automatic updater; this is it.
set -eu

STATE_NAME=.gooblink-install
REPO=$(cd "$(dirname "$0")/.." && pwd)
GOOBKIT="$(dirname "$REPO")/GoobKit"
OS=$(uname -s)

usage() {
	cat <<'EOF'
Usage: scripts/update.sh [--prefix DIR | --system] [--rebuild]

Pulls this checkout and ../GoobKit with git pull --ff-only, then runs scripts/install.sh with the
options it was last run with (read from the .gooblink-install file it left beside the app).

  --prefix DIR   the install to update, when it was installed with --prefix DIR
  --system       macOS: the install in /Applications
  --rebuild      build and install again even when nothing new was pulled
  -h, --help     this text

It stops, changing nothing, when either checkout has uncommitted changes to tracked files or has
diverged from its upstream, and when GoobLink is running from the install (quit it first; this
script never stops it). When nothing new was pulled and the install is of the current commits,
it says so and doesn't rebuild (unless --rebuild).
EOF
}

die() {
	printf 'update.sh: %s\n' "$*" >&2
	exit 1
}

PREFIX=""
SYSTEM=0
REBUILD=0
while [ $# -gt 0 ]; do
	case "$1" in
	--prefix)
		[ $# -ge 2 ] && [ -n "$2" ] || die "--prefix needs a folder"
		PREFIX=$2
		shift 2
		;;
	--prefix=*)
		PREFIX=${1#--prefix=}
		shift
		;;
	--system)
		SYSTEM=1
		shift
		;;
	--rebuild)
		REBUILD=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*) die "unknown option: $1 (see --help)" ;;
	esac
done

# Where the last install's state file is.
if [ "$SYSTEM" = 1 ]; then
	PREFIX=/Applications
elif [ -z "$PREFIX" ]; then
	if [ "$OS" = Darwin ]; then PREFIX="$HOME/Applications"; else PREFIX="$HOME/.local/opt/goob"; fi
fi
case "$PREFIX" in /*) ;; *) PREFIX="$(pwd)/$PREFIX" ;; esac
PREFIX=${PREFIX%/}
STATE="$PREFIX/$STATE_NAME"
[ -f "$STATE" ] || die "no install by scripts/install.sh found in $PREFIX (no $STATE_NAME). Install first with scripts/install.sh, or pass the --prefix or --system you installed with."

get() { sed -n "s/^$1=//p" "$STATE" | head -n 1; }
APP=$(get app)
LAST_SYSTEM=$(get system)
LAST_SIGNED=$(get signed)
LAST_COMMIT=$(get commit)
LAST_KIT=$(get goobkit)
[ -n "$APP" ] || die "$STATE is incomplete; run scripts/install.sh again"

if [ "$OS" = Darwin ]; then EXE="$APP/Contents/MacOS/GoobLink"; else EXE="$APP"; fi
if P="$EXE" ps -A -o args= 2>/dev/null | P="$EXE" awk 'index($0, ENVIRON["P"]) == 1 { f = 1 } END { exit !f }'; then
	die "GoobLink is running from $APP. Quit it (menu bar or tray icon › Quit), run this again, then open GoobLink again. Nothing was changed."
fi

# Fast-forward one checkout, or explain why not. Prints "pulled" when new commits arrived.
pull() {
	dir=$1
	git -C "$dir" rev-parse --git-dir >/dev/null 2>&1 || die "$dir is not a git checkout; update it by hand"
	if [ -n "$(git -C "$dir" status --porcelain --untracked-files=no)" ]; then
		git -C "$dir" status --short --untracked-files=no >&2
		die "$dir has local changes (above): commit or stash them, then run this again"
	fi
	git -C "$dir" rev-parse --abbrev-ref --symbolic-full-name '@{u}' >/dev/null 2>&1 ||
		die "$dir: the branch $(git -C "$dir" rev-parse --abbrev-ref HEAD) has no upstream to pull from"
	git -C "$dir" fetch --quiet
	here=$(git -C "$dir" rev-parse HEAD)
	there=$(git -C "$dir" rev-parse '@{u}')
	if [ "$here" = "$there" ] || git -C "$dir" merge-base --is-ancestor "$there" "$here"; then
		echo "$dir: already up to date" >&2
		return 0
	fi
	git -C "$dir" merge-base --is-ancestor "$here" "$there" ||
		die "$dir has diverged from its upstream (local commits that aren't upstream, and upstream commits that aren't here): sort it out by hand, then run this again"
	git -C "$dir" pull --ff-only --quiet
	echo "$dir: updated to $(git -C "$dir" rev-parse --short HEAD)" >&2
	echo pulled
}

[ -d "$GOOBKIT" ] || die "no GoobKit at $GOOBKIT (scripts/install.sh offers to clone it)"
a=$(pull "$REPO") || exit 1
b=$(pull "$GOOBKIT") || exit 1

if [ -z "$a$b" ] && [ "$REBUILD" = 0 ] && { [ -d "$APP" ] || [ -f "$APP" ]; } &&
	[ "$LAST_COMMIT" = "$(git -C "$REPO" rev-parse --short HEAD)" ] &&
	[ "$LAST_KIT" = "$(git -C "$GOOBKIT" rev-parse --short HEAD)" ]; then
	echo "GoobLink at $APP is already up to date; nothing rebuilt (--rebuild to build it again anyway)."
	exit 0
fi

if [ "$LAST_SIGNED" = identity ] && [ -z "${GOOBLINK_SIGN_ID:-}" ]; then
	echo "Note: the last install was signed with GOOBLINK_SIGN_ID, which isn't set now: this build will be signed ad hoc." >&2
fi

if [ "$LAST_SYSTEM" = 1 ]; then
	"$REPO/scripts/install.sh" --system
else
	"$REPO/scripts/install.sh" --prefix "$PREFIX"
fi
echo ""
echo "Updated. Open GoobLink again when you want it."
