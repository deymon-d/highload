#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
for tool in docker go helm kind kubectl jq; do command -v "$tool" >/dev/null; done
kind create cluster --config k8s/kind.yaml --image kindest/node:v1.32.2 --name highload-s --wait 120s
kubectl --context kind-highload-s get nodes
