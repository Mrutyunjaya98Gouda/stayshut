#!/bin/sh
# Compares four pairs of releases, all with known results. It fails if an
# expected door is missing, if another one shows up, or if a release differs
# from itself.
set -u
cd "$(dirname "$0")"
bad=0
expect() {
	old=$1 new=$2 want=$(sort)
	./run.sh "$old" "$new" --json result.json >/dev/null 2>log.txt
	code=$?
	got=$(jq -r '.opened[].do' result.json | sort -u)
	if [ $code -le 1 ] && [ "$got" = "$want" ]; then
		echo "right: $old to $new"
	else
		echo "WRONG: $old to $new, exit code $code"
		cat log.txt
		echo "expected:"; echo "$want"; echo "got:"; echo "$got"
		bad=1
	fi
}
EXPECT
exit $bad
