# Black-box tests of the HTTP API against the freshly built binary. Each test
# starts its own server on its own port through dats/with-server.sh, so no
# container and no shared process is involved. go-toolchain runs this suite as
# its dats phase; standalone: `dats test dats` from the repo root after a build.
#
# Assertions are substrings of the raw response. The encoder writes struct
# fields in declaration order, so a fragment like "valueType":"percent","unit":"%"
# is stable. Bash is the only tool used: the fallback sandbox image ships
# neither curl nor jq.
#
# Container metrics need a Docker daemon, which a sandboxed test never has.
# That path, and the schema-covers-every-category check, live in the Go
# unit tests.

sandbox:
	network: false

tests:
	- desc: health endpoint returns ok
	  cmd: dats/with-server.sh 38471 'dats/get.sh $PORT /api/v1/health.json'
	  exit: 0
	  outputs:
		stdout:
			- HTTP/1.0 200
			- '"status":"ok"'

	- desc: stats carries a $schema link and the sampling block
	  cmd: dats/with-server.sh 38472 'dats/get.sh $PORT "/api/v1/stats.json?history=0"'
	  exit: 0
	  outputs:
		stdout:
			- stats.schema.json
			- '"intervalSeconds":0.2'
			- '"maxHistorySize":300'
			- '"lastSampleTime":"'

	- desc: cpu reports the aggregate and a per-core array
	  cmd: dats/with-server.sh 38473 'dats/get.sh $PORT "/api/v1/stats.json?history=0"'
	  exit: 0
	  outputs:
		stdout:
			- '"cpu":{"cores":[{"percent":{'
			- '"valueType":"percent","unit":"%"'

	- desc: network and system metrics are present with their value types
	  cmd: dats/with-server.sh 38474 'dats/get.sh $PORT "/api/v1/stats.json?history=0"'
	  exit: 0
	  outputs:
		stdout:
			- '"rx_rate":{'
			- '"unit":"B/s"'
			- '"valueType":"bytes_per_sec"'
			- '"load":{"15m":{'
			- '"1m_per_core":{'
			- '"procs_running":{'
			- '"count":{'
			- '"context_switches":{'
			- '"valueType":"per_sec","unit":"/s"'
			- '"uptime":{'
			- '"valueType":"seconds"'

	- desc: ram and disk metrics are present with their value types
	  cmd: dats/with-server.sh 38475 'dats/get.sh $PORT "/api/v1/stats.json?history=0"'
	  exit: 0
	  outputs:
		stdout:
			- '"ram":{"percent":{'
			- '"valueType":"bytes"'
			- '"disk":{"io":{"read_1m":{'
			- '"read_rate":{'

	- desc: no metric reports an underflowed counter
	  cmd: dats/with-server.sh 38476 'dats/get.sh $PORT /api/v1/stats.json | grep -c -E "\"value\":[0-9]{16,}"; true'
	  exit: 0
	  outputs:
		stdout:
			0: ^0$

	- desc: schema endpoint returns a draft-07 schema
	  cmd: dats/with-server.sh 38477 'dats/get.sh $PORT /api/v1/stats.schema.json'
	  exit: 0
	  outputs:
		stdout:
			- http://json-schema.org/draft-07/schema#
			- '"metrics":{'

	- desc: unknown paths return 404
	  cmd: dats/with-server.sh 38479 'dats/get.sh $PORT /api/v1/nope.json | head -1'
	  exit: 0
	  outputs:
		stdout:
			0: ^HTTP/1.0 404

	- desc: CORS allows every origin
	  cmd: dats/with-server.sh 38480 'dats/get.sh $PORT "/api/v1/stats.json?history=0" | grep -i "^access-control-allow-origin:"'
	  exit: 0
	  outputs:
		stdout:
			- '*'

	- desc: the redirect chain leads to stats.json
	  cmd: dats/with-server.sh 38481 'for p in / /api /api/v1; do dats/get.sh $PORT $p | grep -i -E "^(HTTP/1.0|Location:)" | tr -d "\r" | paste -sd " "; done'
	  exit: 0
	  outputs:
		stdout:
			0: ^HTTP/1.0 302 .*Location: /api$
			1: ^HTTP/1.0 302 .*Location: /api/v1$
			2: ^HTTP/1.0 301 .*Location: /api/v1/stats.json$

	- desc: history=N caps every history array
	  cmd: dats/with-server.sh 38482 'r0=$(dats/get.sh $PORT "/api/v1/stats.json?history=0"); echo "$r0" | grep -c -E "\"history\":\[[0-9-]"; echo "$r0" | grep -c "\"history\":\[\]"; dats/get.sh $PORT "/api/v1/stats.json?history=2" | grep -c -E "\"history\":\[[^]]*,[^]]*,"; true'
	  exit: 0
	  outputs:
		stdout:
			0: ^0$
			1: ^[1-9][0-9]*$
			2: ^0$

	- desc: a negative history is a 400
	  cmd: dats/with-server.sh 38483 'dats/get.sh $PORT "/api/v1/stats.json?history=-1" | head -1'
	  exit: 0
	  outputs:
		stdout:
			0: ^HTTP/1.0 400

	- desc: a missing docker socket leaves the containers category out and says so
	  cmd: dats/with-server.sh 38484 'r=$(dats/get.sh $PORT "/api/v1/stats.json?history=0"); echo "$r" | grep -c "\"containers\":{"; echo "$r" | grep -c "\"docker\":{"; grep "Container metrics disabled" "$LOG"; true'
	  exit: 0
	  outputs:
		stdout:
			0: ^0$
			1: ^0$
			2: Container metrics disabled: docker socket /nonexistent

	- desc: categories=a,b keeps only those top-level categories
	  cmd: dats/with-server.sh 38485 'r=$(dats/get.sh $PORT "/api/v1/stats.json?history=0&categories=cpu,ram"); echo "$r" | grep -c "\"cpu\":{"; echo "$r" | grep -c "\"ram\":{"; echo "$r" | grep -c "\"network\":{"; true'
	  exit: 0
	  outputs:
		stdout:
			0: ^1$
			1: ^1$
			2: ^0$

	- desc: an empty categories filter is a 400
	  cmd: dats/with-server.sh 38486 'dats/get.sh $PORT "/api/v1/stats.json?categories=" | head -1'
	  exit: 0
	  outputs:
		stdout:
			0: ^HTTP/1.0 400
