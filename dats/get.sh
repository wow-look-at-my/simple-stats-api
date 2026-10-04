#!/bin/bash
# Print the raw HTTP/1.0 response (status line, headers, body) for GET $2 on
# port $1. Bash only: the sandbox image may have no curl.
set -eu
exec 3<>"/dev/tcp/127.0.0.1/$1"
printf 'GET %s HTTP/1.0\r\nHost: localhost\r\n\r\n' "$2" >&3
cat <&3
