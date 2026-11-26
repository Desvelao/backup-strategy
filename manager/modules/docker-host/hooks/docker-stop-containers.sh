#!/usr/bin/env bash
set -Eeuo pipefail

LABEL="backup.container_stop=true"
STATE_DIR="/run/resticprofile"
STATE_FILE="${STATE_DIR}/stopped-containers"

mkdir -p "$STATE_DIR"
chmod 700 "$STATE_DIR"

if [[ -e "$STATE_FILE" ]]; then
    echo "ERROR: State file already exists: $STATE_FILE" >&2
    echo "Recover or inspect it before starting another backup." >&2
    exit 1
fi

touch "$STATE_FILE"
chmod 600 "$STATE_FILE"

echo "==> Stopping containers labeled ${LABEL}..."

while IFS= read -r container; do
    [[ -n "$container" ]] || continue

    echo "Stopping: $container"

    # Record the container before attempting to stop it.
    printf '%s\n' "$container" >> "$STATE_FILE"
    docker stop "$container"
done < <(
    docker ps \
        --filter "label=${LABEL}" \
        --format '{{.Names}}'
)

echo "==> Container stop phase completed."
