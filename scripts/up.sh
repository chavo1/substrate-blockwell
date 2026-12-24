#!/usr/bin/env bash
# Creates a local kind cluster with Substrate and deploys Blockwell on it.
source "$(dirname "$0")/lib.sh"
need git go docker kubectl jq

if [[ ! -d "$SUBSTRATE_DIR" ]]; then
  git clone --quiet --depth 1 --branch "$SUBSTRATE_VERSION" https://github.com/agent-substrate/substrate.git "$SUBSTRATE_DIR"
fi
cd "$SUBSTRATE_DIR"
mkdir -p "$ROOT/.bin"
go build -o "$ROOT/.bin/kubectl-ate" ./cmd/kubectl-ate
ko="$(cd hack/tools/ko && go tool -n ko)"

if ! grep -qx kind-kind <<<"$(kubectl config get-contexts -o name)"; then
  hack/create-kind-cluster.sh
fi
kubectl config use-context kind-kind
go run ./cmd/ate-setup deploy ate-system \
  --sandbox-classes=gvisor \
  --credential-provider='{"name":"k8s.io"}' \
  --ingress-allowed-spiffe-ids=spiffe://cluster.local/ns/ate-system/sa/atenet-client

# ko builds each image where its source lives and pins it by digest.
"$ko" resolve --base-import-paths -f "$ROOT/deploy/workerpool.yaml" | kubectl apply -f -
pool_ready() { [[ "$(kubectl get pods -n blockwell -o json | jq '[.items[] | select(any(.status.conditions[]?; .type == "Ready" and .status == "True"))] | length')" -ge 2 ]]; }
wait_for 300 pool_ready || { echo "The worker pool did not become ready." >&2; exit 1; }

cd "$ROOT"
kubectl ate get atespace "$ATESPACE" >/dev/null 2>&1 || kubectl ate create atespace "$ATESPACE"
if kubectl ate get actor-template "$TEMPLATE" -a "$ATESPACE" >/dev/null 2>&1; then
  echo "Template $TEMPLATE already exists. Templates are immutable: use a new name to ship a change."
else
  "$ko" resolve --base-import-paths -f deploy/actor-template.yaml | kubectl ate create actor-template -f -
fi

golden() {
  local s
  s="$(kubectl ate get actor-template "$TEMPLATE" -a "$ATESPACE" -o json | jq -c '[.. | objects | .goldenSnapshotStatus? // empty][0] // {}')"
  if jq -e '.errorMessage // "" | length > 0' <<<"$s" >/dev/null; then jq -r .errorMessage <<<"$s" >&2; exit 1; fi
  jq -e '.goldenTag.name // "" | length > 0' <<<"$s" >/dev/null
}
echo "Waiting for the golden snapshot."
wait_for 300 golden || { echo "The golden snapshot was not ready in time." >&2; exit 1; }
echo "Ready. Start a game with: scripts/play.sh alice"
