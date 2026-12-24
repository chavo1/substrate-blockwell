# shellcheck shell=bash
# Shared settings. Sourced by the other scripts.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export SUBSTRATE_VERSION="v1.1.0"
SUBSTRATE_DIR="${SUBSTRATE_DIR:-$ROOT/.substrate}"
export ATESPACE="blockwell"
export TEMPLATE="${TEMPLATE:-blockwell-v1}"
export ATE_INSTALL_KIND=true
export KO_DOCKER_REPO="localhost:5001"
KO_DEFAULTPLATFORMS="linux/$(go env GOARCH)"
export KO_DEFAULTPLATFORMS
export PATH="$ROOT/.bin:$PATH"

need() { for t in "$@"; do command -v "$t" >/dev/null || { echo "Please install $t first." >&2; exit 1; }; done; }
# wait_for SECONDS COMMAND...
wait_for() { local end=$((SECONDS + $1)); shift; until "$@"; do ((SECONDS < end)) || return 1; sleep 1; done; }
