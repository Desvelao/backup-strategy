#!/usr/bin/env bash

set -Eeuo pipefail
umask 077

BACKUP_DIR="<% .db_backup_dir %>"
COMMANDS_DIR="<% .commands_dir %>"

mkdir -p "$BACKUP_DIR"

rm -rf "${BACKUP_DIR:?}"/*

echo "==> Discovering Docker database containers..."

found=0

while IFS= read -r container; do
    [[ -n "$container" ]] || continue

    found=1

    command_name="$(
        docker inspect \
            --format '{{ index .Config.Labels "backup.command" }}' \
            "$container"
    )"

    database="$(
        docker inspect \
            --format '{{ index .Config.Labels "backup.database" }}' \
            "$container"
    )"

    user="$(
        docker inspect \
            --format '{{ index .Config.Labels "backup.user" }}' \
            "$container"
    )"

    echo
    echo "==> Container: $container"
    echo "    Command:   $command_name"
    echo "    Database:  $database"

    if [[ -z "$command_name" ]]; then
        echo "ERROR: backup.command is missing." >&2
        exit 1
    fi

    if [[ -z "$database" ]]; then
        echo "ERROR: backup.database is missing." >&2
        exit 1
    fi

    case "$command_name" in
        postgres|mariadb|mysql)
            ;;
        *)
            echo "ERROR: unsupported backup.command: $command_name" >&2
            exit 1
            ;;
    esac

    command_adapter="${COMMANDS_DIR}/${command_name}"

    if [[ ! -x "$command_adapter" ]]; then
        echo "ERROR: backup adapter not found:" >&2
        echo "       $command_adapter" >&2
        exit 1
    fi

    safe_container="$(printf '%s' "$container" | tr '/: ' '___')"
    safe_database="$(printf '%s' "$database" | tr '/: ' '___')"

    case "$command_name" in
        postgres)
            output="${BACKUP_DIR}/${safe_container}-${safe_database}.dump"
            ;;
        mariadb|mysql)
            output="${BACKUP_DIR}/${safe_container}-${safe_database}.sql.gz"
            ;;
        *)
            output="${BACKUP_DIR}/${safe_container}-${safe_database}.backup"
            ;;
    esac

    "$command_adapter" \
        "$container" \
        "$database" \
        "$user" \
        "$output"

    test -s "$output"

done < <(
    docker ps \
        --filter "label=backup.enabled=true" \
        --format '{{.Names}}'
)

if [[ "$found" -eq 0 ]]; then
    echo
    echo "WARNING: no Docker containers found with backup.enabled=true"
else
    echo
    echo "==> Database dumps completed:"
    find "$BACKUP_DIR" -maxdepth 1 -type f -printf '    %p (%s bytes)\n'
fi
