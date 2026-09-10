#!/bin/bash
# Start the built stats-api on port $1, run the rest of the arguments as one
# shell command with PORT set, then stop the server. Every test gets its own
# port, so tests never share a process. Bash only: no curl, no jq.
set -eu
port=$1
shift
bin="${GO_TOOLCHAIN_DATS_BUILD_DIR:-build}/stats-api"
log="${TMPDIR:-/tmp}/stats-api.$port.log"
PORT="$port" HOST_PROC=/proc DISK_PATH=/ SAMPLE_INTERVAL=0.2 DOCKER_SOCKET=/nonexistent "$bin" >"$log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null || true' EXIT
i=0
until dats/get.sh "$port" /api/v1/health.json 2>/dev/null | grep -q '"status":"ok"'; do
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
PORT="$port" LOG="$log" bash -c "$*"
