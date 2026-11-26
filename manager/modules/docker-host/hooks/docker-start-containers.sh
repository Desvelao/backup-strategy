#!/usr/bin/env bash
set -Eeuo pipefail

STATE_FILE="/run/resticprofile/stopped-containers"

echo "==> Restarting containers stopped for backup..."

if [[ ! -f "$STATE_FILE" ]]; then
    echo "No recorded containers to restart."
    exit 0
fi

status=0

while IFS= read -r container; do
    [[ -n "$container" ]] || continue

    if ! docker container inspect "$container" >/dev/null 2>&1; then
        echo "WARNING: Container no longer exists: $container" >&2
        status=1
        continue
    fi

    label_value="$(
        docker inspect \
            --format '{{ index .Config.Labels "backup.container_stop" }}' \
            "$container"
    )"

    if [[ "$label_value" != "true" ]]; then
        echo "WARNING: Label changed; skipping $container" >&2
        status=1
        continue
    fi

    running="$(
        docker inspect \
            --format '{{.State.Running}}' \
            "$container"
    )"

    if [[ "$running" == "true" ]]; then
        echo "Already running: $container"
    else
        echo "Starting: $container"
        if ! docker start "$container"; then
            echo "ERROR: Failed to start $container" >&2
            status=1
        fi
    fi
done < "$STATE_FILE"

if [[ "$status" -eq 0 ]]; then
    rm -f "$STATE_FILE"
else
    echo "WARNING: Some containers need attention. State file preserved." >&2
fi

echo "==> Container restart phase completed."

exit "$status"
