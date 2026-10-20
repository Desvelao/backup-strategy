#!/usr/bin/env bash

set -Eeuo pipefail

BACKUP_ROOT="/opt/backup"
COMMANDS_DIR="${BACKUP_ROOT}/commands"
SCRIPTS_DIR="${BACKUP_ROOT}/scripts"

PASSWORD_FILE="${BACKUP_ROOT}/password"
PROFILE_FILE="${BACKUP_ROOT}/profiles.yaml"

RESTIC_ROOT="/var/backups/restic"
RESTIC_REPOSITORY="${RESTIC_ROOT}/repository"
DB_BACKUP_DIR="${RESTIC_ROOT}/db"

PROFILE_NAME="docker-backup"

DRY_RUN=false

info() {
    printf '\033[1;34m[INFO]\033[0m %s\n' "$*"
}

warn() {
    printf '\033[1;33m[WARN]\033[0m %s\n' "$*"
}

error() {
    printf '\033[1;31m[ERROR]\033[0m %s\n' "$*" >&2
}

run() {
    if "$DRY_RUN"; then
        printf '\033[0;36m[DRY-RUN]\033[0m '
        printf '%q ' "$@"
        printf '\n'
    else
        "$@"
    fi
}

write_file() {
    local file="$1"
    local mode="$2"

    if "$DRY_RUN"; then
        info "[DRY-RUN] Would create/update: ${file}"
        return 0
    fi

    cat > "$file"
    chmod "$mode" "$file"
}

usage() {
    cat <<EOF
Usage:
  $0 [--dry-run]

Options:
  --dry-run    Show what would be changed without modifying the system.
  -h, --help   Show this help.
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --dry-run)
            DRY_RUN=true
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            error "Unknown option: $1"
            usage
            exit 1
            ;;
    esac
done

if [[ "${EUID}" -ne 0 ]]; then
    error "This script must be run as root."
    exit 1
fi

check_command() {
    local command="$1"

    if command -v "$command" >/dev/null 2>&1; then
        info "Found: ${command}"
    else
        error "Required command not found: ${command}"
        return 1
    fi
}

info "Checking dependencies..."

check_command docker
check_command restic
check_command resticprofile
check_command openssl

if docker info >/dev/null 2>&1; then
    info "Docker daemon is accessible."
elif "$DRY_RUN"; then
    warn "Docker daemon is not accessible; continuing because this is a dry run."
else
    error "Docker daemon is not accessible."
    exit 1
fi

info "Creating directory structure..."

run mkdir -p "$BACKUP_ROOT"
run mkdir -p "$COMMANDS_DIR"
run mkdir -p "$SCRIPTS_DIR"
run mkdir -p "$RESTIC_ROOT"
run mkdir -p "$DB_BACKUP_DIR"

run chmod 700 "$BACKUP_ROOT" "$RESTIC_ROOT" "$DB_BACKUP_DIR"

if [[ -f "$PASSWORD_FILE" ]]; then
    info "Restic password already exists."
elif "$DRY_RUN"; then
    info "[DRY-RUN] Would generate a random restic password."
else
    info "Generating restic password..."
    umask 077
    openssl rand -base64 48 > "$PASSWORD_FILE"
    chmod 600 "$PASSWORD_FILE"
    warn "Back up ${PASSWORD_FILE} securely."
fi

info "Installing PostgreSQL backup adapter..."

write_file "${COMMANDS_DIR}/postgres" 700 <<'EOF'
#!/usr/bin/env bash

set -Eeuo pipefail

CONTAINER="${1:?container is required}"
DATABASE="${2:?database is required}"
USER="${3:-postgres}"
OUTPUT="${4:?output file is required}"

echo "      PostgreSQL: ${CONTAINER}/${DATABASE}"

docker exec "$CONTAINER" \
    pg_dump \
        --username="$USER" \
        --format=custom \
        --no-owner \
        --no-acl \
        "$DATABASE" \
    > "$OUTPUT"

test -s "$OUTPUT"

echo "      Dump completed: $OUTPUT"
EOF

info "Installing MariaDB backup adapter..."

write_file "${COMMANDS_DIR}/mariadb" 700 <<'EOF'
#!/usr/bin/env bash

set -Eeuo pipefail

CONTAINER="${1:?container is required}"
DATABASE="${2:?database is required}"
USER="${3:-}"
OUTPUT="${4:?output file is required}"

echo "      MariaDB: ${CONTAINER}/${DATABASE}"

docker exec "$CONTAINER" \
    sh -c '
        set -eu

        if command -v mariadb-dump >/dev/null 2>&1; then
            DUMP="mariadb-dump"
        elif command -v mysqldump >/dev/null 2>&1; then
            DUMP="mysqldump"
        else
            echo "No MariaDB/MySQL dump utility found." >&2
            exit 1
        fi

        DB_USER="${MARIADB_USER:-root}"
        DB_PASSWORD="${MARIADB_PASSWORD:-${MARIADB_ROOT_PASSWORD:-}}"

        if [ -z "$DB_PASSWORD" ]; then
            echo "No MariaDB password found." >&2
            exit 1
        fi

        export MYSQL_PWD="$DB_PASSWORD"

        exec "$DUMP" \
            --user="$DB_USER" \
            --single-transaction \
            --routines \
            --triggers \
            "$1"
    ' \
    sh "$DATABASE" \
    | gzip > "$OUTPUT"

test -s "$OUTPUT"

echo "      Dump completed: $OUTPUT"
EOF

info "Installing MySQL backup adapter..."

write_file "${COMMANDS_DIR}/mysql" 700 <<'EOF'
#!/usr/bin/env bash

set -Eeuo pipefail

CONTAINER="${1:?container is required}"
DATABASE="${2:?database is required}"
USER="${3:-}"
OUTPUT="${4:?output file is required}"

echo "      MySQL: ${CONTAINER}/${DATABASE}"

docker exec "$CONTAINER" \
    sh -c '
        set -eu

        if command -v mysqldump >/dev/null 2>&1; then
            DUMP="mysqldump"
        elif command -v mariadb-dump >/dev/null 2>&1; then
            DUMP="mariadb-dump"
        else
            echo "No MySQL/MariaDB dump utility found." >&2
            exit 1
        fi

        DB_USER="${MYSQL_USER:-root}"
        DB_PASSWORD="${MYSQL_PASSWORD:-${MYSQL_ROOT_PASSWORD:-}}"

        if [ -z "$DB_PASSWORD" ]; then
            echo "No MySQL password found." >&2
            exit 1
        fi

        export MYSQL_PWD="$DB_PASSWORD"

        exec "$DUMP" \
            --user="$DB_USER" \
            --single-transaction \
            --routines \
            --triggers \
            --no-tablespaces \
            "$1"
    ' \
    sh "$DATABASE" \
    | gzip > "$OUTPUT"

test -s "$OUTPUT"

echo "      Dump completed: $OUTPUT"
EOF

info "Installing Docker database discovery hook..."

write_file "${SCRIPTS_DIR}/dump-databases.sh" 700 <<EOF
#!/usr/bin/env bash

set -Eeuo pipefail
umask 077

BACKUP_DIR="${DB_BACKUP_DIR}"
COMMANDS_DIR="${COMMANDS_DIR}"

mkdir -p "\$BACKUP_DIR"

rm -rf "\${BACKUP_DIR:?}"/*

echo "==> Discovering Docker database containers..."

found=0

while IFS= read -r container; do
    [[ -n "\$container" ]] || continue

    found=1

    command_name="\$(
        docker inspect \\
            --format '{{ index .Config.Labels "backup.command" }}' \\
            "\$container"
    )"

    database="\$(
        docker inspect \\
            --format '{{ index .Config.Labels "backup.database" }}' \\
            "\$container"
    )"

    user="\$(
        docker inspect \\
            --format '{{ index .Config.Labels "backup.user" }}' \\
            "\$container"
    )"

    echo
    echo "==> Container: \$container"
    echo "    Command:   \$command_name"
    echo "    Database:  \$database"

    if [[ -z "\$command_name" ]]; then
        echo "ERROR: backup.command is missing." >&2
        exit 1
    fi

    if [[ -z "\$database" ]]; then
        echo "ERROR: backup.database is missing." >&2
        exit 1
    fi

    case "\$command_name" in
        postgres|mariadb|mysql)
            ;;
        *)
            echo "ERROR: unsupported backup.command: \$command_name" >&2
            exit 1
            ;;
    esac

    command_adapter="\${COMMANDS_DIR}/\${command_name}"

    if [[ ! -x "\$command_adapter" ]]; then
        echo "ERROR: backup adapter not found:" >&2
        echo "       \$command_adapter" >&2
        exit 1
    fi

    safe_container="\$(printf '%s' "\$container" | tr '/: ' '___')"
    safe_database="\$(printf '%s' "\$database" | tr '/: ' '___')"

    case "\$command_name" in
        postgres)
            output="\${BACKUP_DIR}/\${safe_container}-\${safe_database}.dump"
            ;;
        mariadb|mysql)
            output="\${BACKUP_DIR}/\${safe_container}-\${safe_database}.sql.gz"
            ;;
        *)
            output="\${BACKUP_DIR}/\${safe_container}-\${safe_database}.backup"
            ;;
    esac

    "\$command_adapter" \\
        "\$container" \\
        "\$database" \\
        "\$user" \\
        "\$output"

    test -s "\$output"

done < <(
    docker ps \\
        --filter "label=backup.enabled=true" \\
        --format '{{.Names}}'
)

if [[ "\$found" -eq 0 ]]; then
    echo
    echo "WARNING: no Docker containers found with backup.enabled=true"
else
    echo
    echo "==> Database dumps completed:"
    find "\$BACKUP_DIR" -maxdepth 1 -type f -printf '    %p (%s bytes)\\n'
fi
EOF

info "Installing cleanup hook..."

write_file "${SCRIPTS_DIR}/cleanup.sh" 700 <<EOF
#!/usr/bin/env bash

set -u

BACKUP_DIR="${DB_BACKUP_DIR}"

echo "==> Removing temporary database dumps..."

rm -rf "\${BACKUP_DIR:?}"/*

echo "==> Cleanup completed."
EOF

info "Installing optional container stop/start hooks..."

write_file "${SCRIPTS_DIR}/docker-stop-containers.sh" 700 <<'EOF'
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
EOF

write_file "${SCRIPTS_DIR}/docker-start-containers.sh" 700 <<'EOF'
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
EOF

info "Installing resticprofile configuration..."

if [[ -f "$PROFILE_FILE" ]]; then
    info "${PROFILE_FILE} already exists, not overwriting."
else
write_file "$PROFILE_FILE" 600 <<EOF
version: "1"

${PROFILE_NAME}:

  repository: "${RESTIC_REPOSITORY}"
  password-file: "${PASSWORD_FILE}"

  backup:

    source:
      - "/etc"
      - "/opt"
      - "${DB_BACKUP_DIR}"

    exclude:
      - "${RESTIC_REPOSITORY}"

    tag:
      - "docker"
      - "server"

    check-after: true

    run-before:
      - "${SCRIPTS_DIR}/dump-databases.sh"

    run-after-fail:
      - "echo 'ERROR: Docker/restic backup failed' >&2"

    run-finally:
      - "${SCRIPTS_DIR}/cleanup.sh"

  retention:
    keep-daily: 7
    keep-weekly: 4
    keep-monthly: 6

  forget:
    prune: true
EOF
fi

if [[ -f "${RESTIC_REPOSITORY}/config" ]]; then
    info "Restic repository already initialized."
elif "$DRY_RUN"; then
    info "[DRY-RUN] Would initialize restic repository: ${RESTIC_REPOSITORY}"
else
    info "Initializing restic repository..."

    restic \
        --repo "$RESTIC_REPOSITORY" \
        --password-file "$PASSWORD_FILE" \
        init
fi

if "$DRY_RUN"; then
    info "[DRY-RUN] Would validate resticprofile configuration."
else
    info "Validating resticprofile configuration..."

    resticprofile \
        --config "$PROFILE_FILE" \
        "${PROFILE_NAME}.show"
fi

cat <<EOF

Setup complete.

Configuration:
  ${PROFILE_FILE}

Restic repository:
  ${RESTIC_REPOSITORY}

Password:
  ${PASSWORD_FILE}

Database adapters:
  ${COMMANDS_DIR}

Database dump hook:
  ${SCRIPTS_DIR}/dump-databases.sh

Test a database dump:

  sudo ${SCRIPTS_DIR}/dump-databases.sh

Run the backup:

  sudo resticprofile \
    --config ${PROFILE_FILE} \
    ${PROFILE_NAME}.backup

List snapshots:

  sudo restic \
    --repo ${RESTIC_REPOSITORY} \
    --password-file ${PASSWORD_FILE} \
    snapshots

Docker labels:

  backup.enabled=true
  backup.command=postgres|mariadb|mysql
  backup.database=myapp
  backup.user=postgres

EOF

if "$DRY_RUN"; then
    warn "DRY-RUN completed. No changes were made."
fi
