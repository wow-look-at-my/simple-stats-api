#!/bin/sh
# Start the built stats-api on port $1, run the rest of the arguments as one
# shell command with BASE_URL set, then stop the server. Every test gets its
# own port, so tests never share a process.
set -eu
port=$1
shift
bin="${GO_TOOLCHAIN_DATS_BUILD_DIR:-build}/stats-api"
log="${TMPDIR:-/tmp}/stats-api.$port.log"
PORT="$port" HOST_PROC=/proc DISK_PATH=/ SAMPLE_INTERVAL=0.2 DOCKER_SOCKET=/nonexistent "$bin" >"$log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null || true' EXIT
i=0
until curl -fs "http://127.0.0.1:$port/api/v1/health.json" >/dev/null 2>&1; do
	i=$((i + 1))
	if [ "$i" -gt 100 ]; then
		echo "stats-api did not come up on $port:" >&2
		cat "$log" >&2
		exit 1
	fi
	sleep 0.1
done
# Rates need a second tick.
sleep 0.5
BASE_URL="http://127.0.0.1:$port" sh -c "$*"
