#!/bin/sh
# run.sh OLD NEW [options]: compares two releases of Gitea, for example
#   ./run.sh 1.25.5 1.25.4
# Takes several minutes, because Gitea needs half a second for each start.
# Needs curl, git, and stayshut in the PATH.
set -eu
[ $# -ge 2 ] || { sed -n '2,5p' "$0"; exit 2; }
cd "$(dirname "$0")"
get() {
	[ -f "$1" ] && return
	curl -fsSL -o "$1.part" "https://github.com/go-gitea/gitea/releases/download/v$1/gitea-$1-linux-amd64"
	chmod +x "$1.part"
	mv "$1.part" "$1"
}
get "$1"
get "$2"
ln -sf "$1" old
ln -sf "$2" new
shift 2
exec stayshut run "$@"
