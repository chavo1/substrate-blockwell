#!/usr/bin/env bash
# Proves on a real cluster what the README claims.
source "$(dirname "$0")/lib.sh"
need kubectl curl jq
pids=()
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  for a in e2e-a e2e-b; do
    if kubectl ate get actor "$a" -a "$ATESPACE" >/dev/null 2>&1; then kubectl ate delete actor "$a" -a "$ATESPACE" || true; fi
  done
}
trap cleanup EXIT
fail() { echo "FAIL: $*" >&2; exit 1; }
api() { curl -fsS -m 20 -H 'Content-Type: application/json' "http://127.0.0.1:$1/api/$2" "${@:3}"; }
up() { api "$1" state >/dev/null 2>&1; }

port=8101
for a in e2e-a e2e-b; do
  kubectl ate create actor "$a" -a "$ATESPACE" --template "$TEMPLATE"
  kubectl ate proxy actor "$a" "$port:80" -a "$ATESPACE" >/dev/null & pids+=($!)
  wait_for 90 up "$port" || fail "$a did not wake"
  [[ "$(api "$port" state | jq -r .session.actor)" == "$a" ]] || fail "$a has the wrong identity"
  api "$port" new -d '{}' >/dev/null
  for _ in 1 2 3 4 5; do
    rev="$(api "$port" state | jq .rev)"
    api "$port" action -d "{\"rev\":$rev,\"action\":\"drop\"}" >/dev/null
  done
  port=$((port + 1))
done
echo "ok: two actors from one golden snapshot know their own names"
[[ "$(api 8101 state | jq -c .cells)" != "$(api 8102 state | jq -c .cells)" ]] || fail "both players got the same pieces"
echo "ok: they got different pieces"

before="$(api 8101 state | jq -c .)"
kubectl ate suspend actor e2e-a -a "$ATESPACE" --mode=sync
grep -q ACTOR_STATE_SUSPENDED <<<"$(kubectl ate get actor e2e-a -a "$ATESPACE" -o json)" || fail "the actor is not suspended"
start="$(date +%s%N)"
after="$(api 8101 state | jq -c .)"
ms=$((($(date +%s%N) - start) / 1000000))
[[ "$before" == "$after" ]] || fail "state changed across suspend: $before / $after"
echo "ok: suspended and resumed in the same process, state identical (first answer after ${ms} ms)"

# A new template restores volumes only, so this is a cold boot from the save.
kubectl ate suspend actor e2e-a -a "$ATESPACE" --mode=sync
if ! kubectl ate get actor-template "$TEMPLATE-next" -a "$ATESPACE" >/dev/null 2>&1; then
  kubectl ate get actor-template "$TEMPLATE" -a "$ATESPACE" -o json |
    jq --arg n "$TEMPLATE-next" --arg a "$ATESPACE" '(.actorTemplates[0]? // .) | .metadata = {atespace: $a, name: $n} | del(.status)' |
    kubectl ate create actor-template -f -
fi
kubectl ate update actor e2e-a --template="$TEMPLATE-next" -a "$ATESPACE"
wait_for 90 up 8101 || fail "the actor did not wake on the new template"
upgraded="$(api 8101 state)"
[[ "$(jq .score <<<"$upgraded")" == "$(jq .score <<<"$before")" ]] || fail "the score was lost in the upgrade"
[[ "$(jq -c .cells <<<"$upgraded")" == "$(jq -c .cells <<<"$before")" ]] || fail "the well was lost in the upgrade"
[[ "$(jq -r .session.started <<<"$upgraded")" != "$(jq -r .session.started <<<"$before")" ]] || fail "expected a new process"
echo "ok: a new template version started a new process and kept the game"
