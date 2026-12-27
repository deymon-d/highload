#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
ctx=kind-highload-s
k=(kubectl --context "$ctx" -n highload)
"${k[@]}" create namespace highload --dry-run=client -o yaml | "${k[@]}" apply -f -
bash scripts/build.sh
kind load docker-image stream:1.0 --name highload-s
install_chart() {
  local name=$1 chart=$2 version=$3 repo=$4
  shift 4
  local src="$chart" extra=()
  if [[ -n ${CHART_DIR:-} ]]; then
    src="$CHART_DIR/$chart-$version.tgz"
  elif [[ $repo == oci:* ]]; then
    src="$repo/$chart"
  else
    extra=(--repo "$repo")
  fi
  helm upgrade --install "$name" "$src" "${extra[@]}" --version "$version" --kube-context "$ctx" -n highload --hide-notes "$@"
}
install_chart metrics metrics-server 3.12.2 https://kubernetes-sigs.github.io/metrics-server/ --set 'args[0]=--kubelet-insecure-tls' --set 'args[1]=--metric-resolution=15s'
install_chart edge ingress-nginx 4.12.1 https://kubernetes.github.io/ingress-nginx -f k8s/nginx-values.yaml
install_chart redis redis 20.11.3 oci://registry-1.docker.io/bitnamicharts -f k8s/redis-values.yaml
"${k[@]}" apply -f k8s/app.yaml -f k8s/hpa.yaml -f k8s/ingress.yaml
"${k[@]}" rollout restart deployment/stream
install_chart prometheus prometheus 27.11.0 https://prometheus-community.github.io/helm-charts -f k8s/prometheus-values.yaml
"${k[@]}" create configmap stream-dashboards --from-file=dashboards --dry-run=client -o yaml | "${k[@]}" apply -f -
"${k[@]}" label configmap stream-dashboards grafana_dashboard=1 --overwrite
install_chart grafana grafana 8.10.4 https://grafana.github.io/helm-charts -f k8s/grafana-values.yaml
"${k[@]}" rollout status deployment --timeout=8m
"${k[@]}" rollout status statefulset --timeout=5m
"${k[@]}" get pods,ingress,hpa
