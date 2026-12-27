#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
dest=${1:-run}
mkdir -p "$dest"
go build -o "$dest/driver" ./load
url=http://127.0.0.1:8080/analyze
a=$(curl -fsS "$url?cache=off")
b=$(curl -fsS "$url")
test "$a" = "$b" && test "$(jq .count <<<"$a")" = 1000 || exit 1
echo "Identical summary $a"
for mode in bypass hit hit bypass; do
  curl -fsS "$url" >/dev/null
  "$dest/driver" -mode "$mode" -rps 200 -seconds 15
done
