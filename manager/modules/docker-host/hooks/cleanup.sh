#!/usr/bin/env bash

set -u

BACKUP_DIR="<% .db_backup_dir %>"

echo "==> Removing temporary database dumps..."

rm -rf "${BACKUP_DIR:?}"/*

echo "==> Cleanup completed."
