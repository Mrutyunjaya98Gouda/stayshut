#!/bin/sh
# Compares four pairs of releases, all with known results. It fails if an
# expected door is missing, if another one shows up, or if a release differs
# from itself.
set -u
export LC_ALL=C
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
expect 2.4.0 2.3.0 <<'END'
DELETE /projects/{project}/views/{id}
HEADER /X-Content-Type-Options
POST /projects/{id}
POST /projects/{projectID}/views/{view}/buckets/{bucketID}
POST /projects/{project}/views/{view}/buckets/{bucket}/tasks
PUT /projects/{projectID}/duplicate
END
expect 2.6.0 2.5.0 <<'END'
DELETE /tasks/{taskID}/relations/{relationKind}/{otherTaskID}
GET /projects/{id}/views/{view}/tasks
GET /projects/{project}/shares/{share}
GET /tasks
POST /tasks/{id}/position
PUT /projects/{id}/teams
END
expect 2.3.0 2.2.2 <<'END'
GET /labels/{id}
POST /projects/{id}
PUT /tasks/{task}/labels
END
expect 2.7.0 2.7.0 <<'END'
END
exit $bad
