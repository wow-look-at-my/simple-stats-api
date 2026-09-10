# Black-box tests of the HTTP API against the freshly built binary. Each test
# starts its own server on its own port through dats/with-server.sh, so no
# container and no shared process is involved. go-toolchain runs this suite as
# its dats phase; standalone: `dats test dats` from the repo root after a build.
#
# Container metrics need a Docker daemon socket, which a sandboxed test never
# has. That path is covered by the fake-daemon unit test in internal/sources.

sandbox:
	network: false

tests:
	- desc: health endpoint returns ok
	  cmd: dats/with-server.sh 38471 'curl -s "$BASE_URL/api/v1/health.json"'
	  exit: 0
	  outputs:
		stdout:
			- '"status":"ok"'

	- desc: stats carries a $schema link and the sampling block
	  cmd: dats/with-server.sh 38472 'curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq -c "{s: .[\"\$schema\"], i: .sampling.intervalSeconds, h: .sampling.maxHistorySize, t: (.sampling.lastSampleTime != null)}"'
	  exit: 0
	  outputs:
		stdout:
			- stats.schema.json
			- '"i":0.2'
			- '"h":300'
			- '"t":true'

	- desc: cpu reports the aggregate and a per-core array
	  cmd: dats/with-server.sh 38473 'curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq -c "{vt: .metrics.cpu.percent.valueType, u: .metrics.cpu.percent.unit, lo: .metrics.cpu.percent.rangePossible[0], hi: (.metrics.cpu.percent.rangePossible[1] >= 100), v: (.metrics.cpu.percent.value != null), cores: (.metrics.cpu.cores | length >= 1), c0: .metrics.cpu.cores[0].percent.valueType}"'
	  exit: 0
	  outputs:
		stdout:
			- '"vt":"percent"'
			- '"u":"%"'
			- '"lo":0'
			- '"hi":true'
			- '"v":true'
			- '"cores":true'
			- '"c0":"percent"'

	- desc: network and system metrics are present with their value types
	  cmd: dats/with-server.sh 38474 'curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq -c "{rx: .metrics.network.rx_rate.valueType, rxu: .metrics.network.rx_rate.unit, up: .metrics.system.uptime.valueType, load: (.metrics.system.load[\"1m\"].value != null)}"'
	  exit: 0
	  outputs:
		stdout:
			- '"rx":"bytes_per_sec"'
			- '"rxu":"B/s"'
			- '"up":"seconds"'
			- '"load":true'

	- desc: ram and disk metrics are present with their value types
	  cmd: dats/with-server.sh 38475 'curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq -c "{ru: .metrics.ram.percent.unit, rt: .metrics.ram.total.valueType, rv: (.metrics.ram.total.value > 0), dr: .metrics.disk.io.read_rate.valueType, dp: .metrics.disk.percent.valueType}"'
	  exit: 0
	  outputs:
		stdout:
			- '"ru":"%"'
			- '"rt":"bytes"'
			- '"rv":true'
			- '"dr":"bytes_per_sec"'
			- '"dp":"percent"'

	- desc: no metric reports an underflowed counter
	  cmd: dats/with-server.sh 38476 'curl -s "$BASE_URL/api/v1/stats.json" | jq "[.. | objects | select(has(\"valueType\")) | select(.value > 1e15)] | length"'
	  exit: 0
	  outputs:
		stdout:
			0: ^0$

	- desc: schema endpoint returns a draft-07 schema
	  cmd: dats/with-server.sh 38477 'curl -s "$BASE_URL/api/v1/stats.schema.json" | jq -c "{s: .[\"\$schema\"], t: .properties.metrics.type}"'
	  exit: 0
	  outputs:
		stdout:
			- http://json-schema.org/draft-07/schema#
			- '"t":"object"'

	- desc: schema describes every metric category the response returns
	  cmd: dats/with-server.sh 38478 'd=$(curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq -S ".metrics | keys"); s=$(curl -s "$BASE_URL/api/v1/stats.schema.json" | jq -S ".properties.metrics.properties | keys"); [ "$d" = "$s" ] && echo same || { echo "data=$d schema=$s"; exit 1; }'
	  exit: 0
	  outputs:
		stdout:
			0: ^same$

	- desc: unknown paths return 404
	  cmd: dats/with-server.sh 38479 'curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/api/v1/nope.json"'
	  exit: 0
	  outputs:
		stdout:
			0: ^404$

	- desc: CORS allows every origin
	  cmd: dats/with-server.sh 38480 'curl -s -D - -o /dev/null "$BASE_URL/api/v1/stats.json?history=0" | grep -i "^access-control-allow-origin:"'
	  exit: 0
	  outputs:
		stdout:
			- '*'

	- desc: the redirect chain leads to stats.json
	  cmd: dats/with-server.sh 38481 'for p in / /api /api/v1; do curl -s -o /dev/null -w "$p %{http_code} %{redirect_url}\n" "$BASE_URL$p"; done'
	  exit: 0
	  outputs:
		stdout:
			0: ^/ 302 .*/api$
			1: ^/api 302 .*/api/v1$
			2: ^/api/v1 301 .*/api/v1/stats.json$

	- desc: history=N caps every history array
	  cmd: dats/with-server.sh 38482 'curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq "[.. | objects | select(has(\"history\")) | .history | length] | max"; curl -s "$BASE_URL/api/v1/stats.json?history=2" | jq "[.. | objects | select(has(\"history\")) | .history | length] | max <= 2"'
	  exit: 0
	  outputs:
		stdout:
			0: ^0$
			1: ^true$

	- desc: a negative history is a 400
	  cmd: dats/with-server.sh 38483 'curl -s -o /dev/null -w "%{http_code}" "$BASE_URL/api/v1/stats.json?history=-1"'
	  exit: 0
	  outputs:
		stdout:
			0: ^400$

	- desc: a missing docker socket leaves the containers category out and says so
	  cmd: dats/with-server.sh 38484 'curl -s "$BASE_URL/api/v1/stats.json?history=0" | jq -c "{c: has(\"containers\"), d: has(\"docker\")}"; cat "${TMPDIR:-/tmp}/stats-api.38484.log"'
	  exit: 0
	  outputs:
		stdout:
			- '"c":false'
			- '"d":false'
			- "Container metrics disabled: docker socket /nonexistent"
