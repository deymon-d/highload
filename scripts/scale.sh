#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
dest=${1:-run}
mkdir -p "$dest"
k=(kubectl --context kind-highload-s -n highload)
"${k[@]}" rollout status deployment/stream --timeout=90s
echo 'time,cpu_percent,desired,ready' >"$dest/scale.csv"
snapshot() {
  "${k[@]}" get hpa/stream deploy/stream -o json | jq -r --arg now "$(date -u +%FT%TZ)" '
    (.items[] | select(.kind=="HorizontalPodAutoscaler").status) as $h |
    (.items[] | select(.kind=="Deployment")) as $d |
    [$now, ($h.currentMetrics[0].resource.current.averageUtilization // "NA"),
     ($h.desiredReplicas // $d.spec.replicas), ($d.status.readyReplicas // 0)] | @csv' | tee -a "$dest/scale.csv"
}
go build -o "$dest/driver" ./load
snapshot
status=0
for run in '500 300' '1100 90'; do
  read -r rate duration <<<"$run"
  "$dest/driver" -rps "$rate" -seconds "$duration" >"$dest/$rate.log" &
  pid=$!
  while kill -0 "$pid" 2>/dev/null; do sleep 5; snapshot; done
  wait "$pid" || status=1
  cat "$dest/$rate.log"
  "${k[@]}" get hpa/stream >"$dest/hpa-$rate.log"
done
for i in {1..30}; do
  sleep 5
  snapshot
  [[ $(tail -1 "$dest/scale.csv" | cut -d, -f4) == 2 ]] && break
done
"${k[@]}" describe hpa stream >"$dest/scaling.log"
exit "$status"
