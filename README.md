# Blockwell

A 3D falling-block game where every player gets a private sandbox on [Agent Substrate](https://github.com/agent-substrate/substrate). Suspend it in the middle of a move, and the same process carries on later, possibly on a different worker.

![Coloured blocks stacked in a 3D well](docs/blockwell.png)

## Why a game?

A player who has gone to make coffee looks a lot like an AI agent waiting for a model: a stateful process with nothing to do. Substrate snapshots such a process, frees its worker, and restores it when a request arrives. A half-finished game makes it obvious whether the state really survived.

## Play without a cluster

You need Go 1.25 or later.

```bash
go run ./cmd/blockwell
```

Open <http://localhost:8080>.

## Play on Substrate

You need Git, Go, Docker with buildx, `kubectl` and `jq`, on Linux, macOS or WSL 2. The first run builds Substrate v1.1.0 from source, so give it some time.

```bash
bash scripts/up.sh          # kind cluster, Substrate, worker pool, template
bash scripts/play.sh alice  # http://127.0.0.1:8000
```

Make a few moves and press Ctrl+C. The script suspends the game. Run `play.sh alice` again and it continues from the same move. `play.sh bob 8001` opens a second game beside it.

```bash
bash scripts/e2e.sh         # check all of this automatically
bash scripts/down.sh        # delete the cluster
```

`up.sh` uses kind's default cluster name, `kind`, and switches your `kubectl` context to it.

## Practices this example follows

| Practice | Where |
| --- | --- |
| One actor per player, sized with limits | [`actor-template.yaml`](deploy/actor-template.yaml) |
| Nothing unique is created before the golden snapshot. The random seed is drawn when a game starts, and the actor's name is read from a file on every call | [`server.go`](internal/server/server.go) |
| RAM snapshot for speed, durable volume for the cases where RAM cannot be restored | [`actor-template.yaml`](deploy/actor-template.yaml) |
| Saves are written to a temporary file and renamed, because a snapshot can happen at any moment | [`server.go`](internal/server/server.go) |
| No timers on the server. A paused game sends no requests | [`main.js`](internal/server/web/main.js) |
| Actions carry a revision, so a retry after a 503 cannot move a block twice | [`server.go`](internal/server/server.go) |
| `SIGTERM` does not exit. The process saves and waits to be suspended | [`main.go`](cmd/blockwell/main.go) |
| Whoever drives the actor suspends it, with `--mode=sync` | [`play.sh`](scripts/play.sh) |
| A wakeup probe, so a resumed actor is ready before it gets traffic | [`actor-template.yaml`](deploy/actor-template.yaml) |
| Non-root, all capabilities dropped, no outbound network, images pinned by digest | [`actor-template.yaml`](deploy/actor-template.yaml) |
| Templates are versioned and never edited | [`e2e.sh`](scripts/e2e.sh) |

## What it does not do

`kubectl ate proxy` is for local use. To put this on the internet you need your own gateway that signs players in, picks the actor for them, and suspends actors that have gone quiet.

## Licence

Apache 2.0. Blockwell includes [three.js](https://threejs.org), under the [MIT licence](internal/server/web/vendor/THREE-LICENSE).
