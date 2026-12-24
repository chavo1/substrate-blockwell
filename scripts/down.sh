#!/usr/bin/env bash
# Deletes the local kind cluster and its registry.
source "$(dirname "$0")/lib.sh"
"$SUBSTRATE_DIR/hack/delete-kind-cluster.sh"
