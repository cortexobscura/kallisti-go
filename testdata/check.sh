#!/bin/sh
set -eu
root=$(pwd)
server=$(cd "${1:?supply the path to kallisti/server}" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
go work init "$server" "$root"
python3 - "$server" "$root" <<'PY'
import json, sys
with open("overlay.json","w") as f:
    json.dump({"Replace": {sys.argv[1]+"/internal/sidecar/client_contract_test.go":sys.argv[2]+"/testdata/agent_test.go"}}, f)
PY
export GOWORK="$tmp/go.work"
cd "$server"
go test -overlay="$tmp/overlay.json" -count=1 -run '^TestKallistiGoContract$' ./internal/sidecar
