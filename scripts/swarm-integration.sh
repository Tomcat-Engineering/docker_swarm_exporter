#!/usr/bin/env bash
# Spin up a single-node Swarm, run the exporter, and assert metrics.
set -euo pipefail

SERVICE_NAME="ci-swarm-exporter-web"
REPLICAS=2
METRICS_URL="http://127.0.0.1:9675/metrics"
EXPORTER_IMAGE="${EXPORTER_IMAGE:-docker_swarm_exporter:ci}"

cleanup() {
  docker rm -f swarm-exporter-ci >/dev/null 2>&1 || true
  docker service rm "${SERVICE_NAME}" >/dev/null 2>&1 || true
  if docker info --format '{{.Swarm.LocalNodeState}}' 2>/dev/null | grep -qx active; then
    docker swarm leave --force >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

cleanup

echo "==> Initializing single-node Swarm"
docker swarm init

echo "==> Creating service ${SERVICE_NAME} with ${REPLICAS} replicas"
docker service create \
  --name "${SERVICE_NAME}" \
  --replicas "${REPLICAS}" \
  --update-order stop-first \
  nginx:alpine >/dev/null

echo "==> Waiting for service tasks to become running"
deadline=$((SECONDS + 120))
while true; do
  running="$(docker service ps "${SERVICE_NAME}" --filter 'desired-state=running' --format '{{.CurrentState}}' | grep -c '^Running' || true)"
  if [[ "${running}" -ge "${REPLICAS}" ]]; then
    break
  fi
  if (( SECONDS >= deadline )); then
    echo "Timed out waiting for service tasks" >&2
    docker service ps "${SERVICE_NAME}" >&2 || true
    exit 1
  fi
  sleep 2
done

echo "==> Starting exporter container"
docker run -d \
  --name swarm-exporter-ci \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -p 9675:9675 \
  "${EXPORTER_IMAGE}" >/dev/null

echo "==> Waiting for /metrics"
deadline=$((SECONDS + 30))
metrics=""
while true; do
  if metrics="$(curl -fsS "${METRICS_URL}" 2>/dev/null)"; then
    break
  fi
  if (( SECONDS >= deadline )); then
    echo "Timed out waiting for metrics endpoint" >&2
    docker logs swarm-exporter-ci >&2 || true
    exit 1
  fi
  sleep 1
done

echo "==> Asserting expected metrics"
fail=0
assert_match() {
  local pattern="$1"
  local label="$2"
  if ! grep -E "${pattern}" <<<"${metrics}" >/dev/null; then
    echo "Missing expected metric: ${label}" >&2
    fail=1
  fi
}

assert_match "swarm_service_desired_replicas\\{service_name=\"${SERVICE_NAME}\"\\} ${REPLICAS}" \
  "desired replicas == ${REPLICAS}"
assert_match "swarm_service_tasks\\{service_name=\"${SERVICE_NAME}\",state=\"running\"\\} ${REPLICAS}" \
  "running tasks == ${REPLICAS}"
assert_match "swarm_service_info\\{image=\"nginx:alpine@sha256:[0-9a-f]+\",service_name=\"${SERVICE_NAME}\"\\} 1" \
  "service info for nginx:alpine"
assert_match "swarm_service_change_time\\{service_name=\"${SERVICE_NAME}\"\\} [0-9]+" \
  "change time present"

if [[ "${fail}" -ne 0 ]]; then
  echo "---- /metrics ----" >&2
  echo "${metrics}" >&2
  exit 1
fi

echo "==> Swarm integration test passed"
