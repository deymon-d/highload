#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o stream .
docker build -t stream:1.0 .
docker image inspect stream:1.0 --format 'stream:1.0 {{.Size}} bytes'
