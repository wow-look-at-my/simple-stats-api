#!/usr/bin/env bats

BASE_URL="http://localhost:3847"

@test "health endpoint returns ok" {
  result=$(curl -s "$BASE_URL/api/v1/health.json")
  [[ $(echo "$result" | jq -r '.status') == "ok" ]]
}

@test "stats endpoint has \$schema property" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq -r '.["$schema"]') == *"stats.schema.json"* ]]
}

@test "stats endpoint has sampling object" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq -r '.sampling.intervalSeconds') == "1" ]]
  [[ $(echo "$result" | jq -r '.sampling.maxHistorySize') == "300" ]]
  [[ $(echo "$result" | jq -r '.sampling.lastSampleTime') != "null" ]]
}

@test "stats endpoint has metrics object" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq '.metrics | keys | length') -gt 0 ]]
}

@test "cpu metric has required fields" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  cpu=$(echo "$result" | jq '.metrics.cpu.percent')
  [[ $(echo "$cpu" | jq -r '.valueType') == "percent" ]]
  [[ $(echo "$cpu" | jq -r '.unit') == "%" ]]
  [[ $(echo "$cpu" | jq -r '.rangePossible[0]') == "0" ]]
  [[ $(echo "$cpu" | jq -r '.rangePossible[1]') -ge 100 ]]
  [[ $(echo "$cpu" | jq '.value') != "null" ]]
  [[ $(echo "$cpu" | jq '.history | type') == '"array"' ]]
}

@test "cpu exposes a per-core array" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq '.metrics.cpu.cores | type') == '"array"' ]]
  [[ $(echo "$result" | jq '.metrics.cpu.cores | length') -ge 1 ]]
  [[ $(echo "$result" | jq -r '.metrics.cpu.cores[0].percent.valueType') == "percent" ]]
}

@test "network and system metrics are present" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq -r '.metrics.network.rx_rate.valueType') == "bytes_per_sec" ]]
  [[ $(echo "$result" | jq -r '.metrics.network.rx_rate.unit') == "B/s" ]]
  [[ $(echo "$result" | jq -r '.metrics.system.uptime.valueType') == "seconds" ]]
  [[ $(echo "$result" | jq '.metrics.system.load["1m"].value') != "null" ]]
}

@test "ram and disk metrics are present" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq -r '.metrics.ram.percent.unit') == "%" ]]
  [[ $(echo "$result" | jq -r '.metrics.ram.total.valueType') == "bytes" ]]
  [[ $(echo "$result" | jq '.metrics.ram.total.value') -gt 0 ]]
  [[ $(echo "$result" | jq -r '.metrics.disk.io.read_rate.valueType') == "bytes_per_sec" ]]
}

@test "no metric reports an underflowed counter" {
  # A backwards byte counter used to underflow into a ~1.8e19 B/s reading.
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq '[.. | objects | select(has("valueType")) | select(.value > 1e15)] | length') == "0" ]]
}

@test "schema endpoint returns a draft-07 schema" {
  result=$(curl -s "$BASE_URL/api/v1/stats.schema.json")
  [[ $(echo "$result" | jq -r '.["$schema"]') == "http://json-schema.org/draft-07/schema#" ]]
  [[ $(echo "$result" | jq -r '.properties.metrics.type') == "object" ]]
}

@test "schema describes every metric category the response returns" {
  # The schema sets additionalProperties:false, so a category present in the
  # data but missing from the schema is a client-visible break.
  data_keys=$(curl -s "$BASE_URL/api/v1/stats.json" | jq -S '.metrics | keys')
  schema_keys=$(curl -s "$BASE_URL/api/v1/stats.schema.json" | jq -S '.properties.metrics.properties | keys')
  [[ "$data_keys" == "$schema_keys" ]]
}

@test "unknown paths return 404" {
  status=$(curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/api/v1/nope.json")
  [[ "$status" == "404" ]]
}

@test "CORS headers are present" {
  header=$(curl -s -D - -o /dev/null "$BASE_URL/api/v1/stats.json" | grep -i '^access-control-allow-origin:')
  [[ "$header" == *"*"* ]]
}

@test "root redirects to /api" {
  status=$(curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/")
  [[ "$status" == "302" ]]
}

@test "/api redirects to /api/v1" {
  status=$(curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/api")
  [[ "$status" == "302" ]]
}

@test "/api/v1 redirects to /api/v1/stats.json" {
  status=$(curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/api/v1")
  [[ "$status" == "301" ]]
}

@test "history query parameter caps every history array" {
  result=$(curl -s "$BASE_URL/api/v1/stats.json?history=0")
  [[ $(echo "$result" | jq '[.. | objects | select(has("history")) | .history | length] | max') == "0" ]]
  result=$(curl -s "$BASE_URL/api/v1/stats.json?history=2")
  [[ $(echo "$result" | jq '[.. | objects | select(has("history")) | .history | length] | max') -le 2 ]]
  [[ $(curl -s -o /dev/null -w '%{http_code}' "$BASE_URL/api/v1/stats.json?history=-1") == "400" ]]
}

@test "docker container metrics cover the api's own container" {
  # docker-compose.yml mounts the daemon socket, so the container that
  # serves this request is one of the containers it reports on.
  result=$(curl -s "$BASE_URL/api/v1/stats.json")
  [[ $(echo "$result" | jq '.metrics.docker.containers.value') -ge 1 ]]
  self=$(echo "$result" | jq '.metrics.containers["system-stats-api"]')
  [[ "$self" != "null" ]]
  [[ $(echo "$self" | jq -r '.cpu.percent.valueType') == "percent" ]]
  [[ $(echo "$self" | jq -r '.ram.used.valueType') == "bytes" ]]
  [[ $(echo "$self" | jq '.ram.used.value') -gt 0 ]]
  [[ $(echo "$self" | jq -r '.network.rx_rate.valueType') == "bytes_per_sec" ]]
  [[ $(echo "$self" | jq -r '.disk.io.read_rate.valueType') == "bytes_per_sec" ]]
  [[ $(echo "$self" | jq '.pids.value') -ge 1 ]]
}

@test "container writable-layer size appears after the first size refresh" {
  # The first refresh starts on the first tick and is applied on a later one.
  for _ in $(seq 1 20); do
    used=$(curl -s "$BASE_URL/api/v1/stats.json" | jq '.metrics.containers["system-stats-api"].disk.used')
    [[ "$used" != "null" ]] && break
    sleep 0.5
  done
  [[ $(echo "$used" | jq -r '.valueType') == "bytes" ]]
  [[ $(echo "$used" | jq '.value') -ge 0 ]]
}

@test "docker data root disk metrics" {
  # docker-compose.yml mounts the host's /var/lib/docker and sets DOCKER_ROOT_PATH.
  disk=$(curl -s "$BASE_URL/api/v1/stats.json" | jq '.metrics.docker.disk')
  [[ $(echo "$disk" | jq '.total.value') -gt 0 ]]
  [[ $(echo "$disk" | jq -r '.used.valueType') == "bytes" ]]
  [[ $(echo "$disk" | jq -r '.percent.valueType') == "percent" ]]
}
