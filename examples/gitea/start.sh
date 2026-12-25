#!/bin/sh
# start.sh GITEA PORT DIR: starts Gitea with all its data in DIR.
set -eu
gitea=$1 port=$2 dir=$3
export GITEA_WORK_DIR="$dir" HOME="$dir" GITEA_I_AM_BEING_UNSAFE_RUNNING_AS_ROOT=true
if [ ! -f "$dir/app.ini" ]; then
	cat >"$dir/app.ini" <<-END
		[server]
		HTTP_ADDR = 127.0.0.1
		HTTP_PORT = $port
		ROOT_URL = http://127.0.0.1:$port/
		DISABLE_SSH = true
		OFFLINE_MODE = true
		[database]
		DB_TYPE = sqlite3
		[security]
		INSTALL_LOCK = true
		SECRET_KEY = only-for-this-test
		PASSWORD_HASH_ALGO = pbkdf2\$1\$50
		[oauth2]
		JWT_SECRET = b25seS1mb3ItdGhpcy10ZXN0LW9ubHktZm9yLXRoaXM
		[log]
		LEVEL = Error
		[cron]
		ENABLED = false
		[indexer]
		ISSUE_INDEXER_TYPE = db
		[webhook]
		ALLOWED_HOST_LIST = loopback
	END
	"$gitea" --config "$dir/app.ini" migrate >/dev/null
	"$gitea" --config "$dir/app.ini" admin user create --admin --username root --password made-up-1234 --email root@example.invalid --must-change-password=false >/dev/null
fi
exec "$gitea" --config "$dir/app.ini" web
