#!/usr/bin/env bash
# ./run.sh <language> <tool>    starts one app and checks it against every rule
set -euo pipefail
cd "$(dirname "$0")"
language=$1 tool=$2
export TOOL=$tool PORT=${PORT:-55400}
export URL=http://127.0.0.1:$PORT OUT=$PWD/results/$language-$tool.json
mkdir -p results

# Permify's and SpiceDB's Go clients each register validate.proto, and one binary here has both.
export GOLANG_PROTOBUF_REGISTRATION_CONFLICT=warn

case $language in
  typescript) start=(node server.ts) ;;
  python) start=(.venv/bin/python server.py) ; (cd python && uv sync --quiet) ;;
  go) start=(./authz-experiments) ; (cd go && GOWORK=off go build -o authz-experiments .) ;;
  # The Cerbos crate makes its code with protoc while it builds.
  rust) start=(target/debug/authz-experiments) ; (cd rust && mise exec protoc@36.1 -- cargo build --quiet) ;;
esac

(cd "$language" && exec "${start[@]}") >"results/$language-$tool.log" 2>&1 &
server=$!
trap 'kill $server 2>/dev/null; wait $server 2>/dev/null || true' EXIT

for _ in $(seq 100); do
  curl -s -o /dev/null "$URL/ready" && break
  kill -0 $server 2>/dev/null || { cat "results/$language-$tool.log"; exit 1; }
  sleep 0.2
done
node app/check.mjs
