#!/bin/sh
# run.sh OLD NEW [options]: compares two releases of Vikunja, for example
#   ./run.sh 2.4.0 2.3.0
# The release with the fixes plays "old", so every fixed flaw is an opened door.
# Needs docker to fetch the releases and stayshut in the PATH.
set -eu
[ $# -ge 2 ] || { sed -n '2,5p' "$0"; exit 2; }
cd "$(dirname "$0")"
get() {
	[ -f "$1" ] && return
	id=$(docker create "${VIKUNJA_IMAGE:-vikunja/vikunja}:$1")
	docker cp "$id:/app/vikunja/vikunja" "$1"
	docker rm "$id" >/dev/null
}
get "$1"
get "$2"
ln -sf "$1" old
ln -sf "$2" new
shift 2
exec stayshut run "$@"
