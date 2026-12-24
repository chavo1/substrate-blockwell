#!/usr/bin/env bash
# Opens one player's game and suspends it when you stop.
# Substrate never suspends an actor for you: whoever drives it has to. That is us.
source "$(dirname "$0")/lib.sh"
need kubectl curl jq
player="${1:?usage: scripts/play.sh PLAYER [LOCAL_PORT]}"
port="${2:-8000}"
url="http://127.0.0.1:$port"

kubectl ate get actor "$player" -a "$ATESPACE" >/dev/null 2>&1 ||
  kubectl ate create actor "$player" -a "$ATESPACE" --template "$TEMPLATE"

kubectl ate proxy actor "$player" "$port:80" -a "$ATESPACE" &
proxy=$!
finish() {
  trap - EXIT INT TERM
  kill "$proxy" 2>/dev/null || true
  echo "Suspending $player."
  # sync: return only when the snapshot is in object storage, not just on the node.
  kubectl ate suspend actor "$player" -a "$ATESPACE" --mode=sync
}
trap finish EXIT
trap 'exit 0' INT TERM

resumed() { curl -fsS -m 15 -X POST -H 'Content-Type: application/json' -d '{}' "$url/api/session/resumed" >/dev/null 2>&1; }
wait_for 90 resumed || { echo "The game did not answer on $url." >&2; exit 1; }
echo "Playing as $player on $url. Press Ctrl+C to suspend."

# When the worker is being evicted, move the game to another one.
while kill -0 "$proxy" 2>/dev/null; do
  if curl -fsS -m 5 "$url/api/session" 2>/dev/null | jq -e .draining >/dev/null; then
    echo "The worker is going away. Moving the game."
    kubectl ate suspend actor "$player" -a "$ATESPACE" --mode=sync
    wait_for 90 resumed
  fi
  sleep 5
done
