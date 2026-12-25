#!/bin/sh
# run.sh OLD NEW [options]: compares two releases of Memos, for example
#   ./run.sh 0.25.3 0.25.2
# Needs curl, tar, go, and stayshut in the PATH.
set -eu
[ $# -ge 2 ] || { sed -n '2,4p' "$0"; exit 2; }
cd "$(dirname "$0")"
get() {
	[ -f "$1.yaml" ] && return
	curl -fsSL "https://github.com/usememos/memos/releases/download/v$1/memos_v$1_linux_amd64.tar.gz" | tar xz memos
	mv memos "$1"
	curl -fsSL -o "$1.part" "https://raw.githubusercontent.com/usememos/memos/v$1/proto/gen/openapi.yaml"
	mv "$1.part" "$1.yaml"
}
get "$1"
get "$2"
go build -o front front.go
ln -sf "$1" old
ln -sf "$2" new
ln -sf "$1.yaml" old.yaml
ln -sf "$2.yaml" new.yaml
shift 2
exec stayshut run "$@"
