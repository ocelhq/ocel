#!/usr/bin/env bash
# model.json is model.fga for the languages that can't read the original (Python and Rust).
cd "$(dirname "$0")"
docker run --rm -v "$PWD:/model:ro" openfga/cli:latest model transform --file /model/model.fga >model.json
