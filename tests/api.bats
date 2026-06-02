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
