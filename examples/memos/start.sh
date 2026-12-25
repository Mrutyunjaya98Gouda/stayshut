#!/bin/sh
# start.sh MEMOS PORT DIR: starts Memos with all its data in DIR, behind front.
"$1" --mode prod --data "$3" --unix-sock "$3/s" &
exec ./front "$2" "$3/s"
