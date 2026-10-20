# Backup strategy

Daily backup of a Docker host with [restic](https://restic.net) + [resticprofile](https://creativeprojects.github.io/resticprofile/), scheduled by systemd.

- Backs up `/etc`, `/opt` and fresh database dumps.
- Databases are discovered from Docker labels and dumped before each backup.
- Containers labeled for it are stopped during the backup so their volumes are copied consistently (optional).
- Local repository: `/var/backups/restic/repository`.
- Retention: 7 daily, 4 weekly, 6 monthly (pruned).
- Runs every day at 02:00 (+ up to 10 min random delay).

## Files

| File | Purpose |
|---|---|
| `installer.sh` | Installer. Creates dirs, password, DB adapters, hooks, `profiles.yaml`, inits the repo. Supports `--dry-run`. |
| `installer.md` | Commands to install the `restic` and `resticprofile` binaries. |
| `resticprofile-backup.service` | systemd oneshot: `backup` then `forget`. |
| `resticprofile-backup.timer` | systemd timer, daily 02:00. |
| `profiles.example.yaml` | Fuller resticprofile template (placeholders + comments) to copy to `/opt/backup/profiles.yaml` and adapt. |

## Installed locations

| Path | What |
|---|---|
| `/opt/backup/profiles.yaml` | resticprofile config (profile `docker-backup`) |
| `/opt/backup/password` | restic repository password |
| `/opt/backup/commands/` | DB adapters: `postgres`, `mariadb`, `mysql` |
| `/opt/backup/scripts/` | `dump-databases.sh` (pre-backup), `cleanup.sh` (post-backup), `docker-stop-containers.sh` / `docker-start-containers.sh` (optional) |
| `/var/backups/restic/repository` | restic repository |
| `/var/backups/restic/db` | temporary DB dumps (emptied after each run) |
| `/etc/systemd/system/resticprofile-backup.{service,timer}` | schedule |

## Deploy

```bash
# 1. Install restic + resticprofile (see installer.md)

# 2. Run the setup from this directory (preview first)
sudo ./installer.sh --dry-run
sudo ./installer.sh

# 3. Enable the daily timer
sudo cp resticprofile-backup.{service,timer} /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now resticprofile-backup.timer
```

**Copy `/opt/backup/password` somewhere safe (off the host). Without it the backups cannot be restored.**

## Schedule (systemd)

`resticprofile-backup.service` is a oneshot that runs `docker-backup.backup`, then `docker-backup.forget` (only if the backup succeeded). `resticprofile-backup.timer` triggers it:

- `OnCalendar=*-*-* 02:00:00`: daily at 02:00.
- `RandomizedDelaySec=10m`: up to 10 minutes of extra delay.
- `Persistent=true`: runs a missed backup after the host comes back up.

If `resticprofile` is not at `/usr/local/bin/resticprofile` (check with `which resticprofile`), fix `ExecStart` and `ExecStartPost` in the service before copying it. `forget` needs the retention settings in `profiles.yaml` and a resticprofile version that supports `docker-backup.forget`.

## Configuration

Both features are driven by Docker labels on the containers. `installer.sh` never overwrites an existing `/opt/backup/profiles.yaml`, so re-running it is safe; edit that file to enable the optional parts below (see `profiles.example.yaml`).

### Dump databases

For every running container labeled `backup.enabled=true`, `dump-databases.sh` runs the matching adapter before the backup and writes the dump to `/var/backups/restic/db` (emptied afterwards by `cleanup.sh`).

```yaml
# docker-compose.yml
services:
  db:
    image: postgres:16
    labels:
      backup.enabled: "true"
      backup.command: "postgres"   # postgres | mariadb | mysql
      backup.database: "myapp"
      backup.user: "postgres"      # postgres only
```

- `backup.command` and `backup.database` are required; any other `backup.command` value, or a missing label, aborts the backup.
- `postgres`: `pg_dump` custom format as `backup.user` (default `postgres`) -> `*.dump`.
- `mariadb` / `mysql`: use the credentials already in the container's environment (`MARIADB_USER`/`MARIADB_PASSWORD` or `MYSQL_USER`/`MYSQL_PASSWORD`, falling back to `root` + `*_ROOT_PASSWORD`) -> `*.sql.gz`. The mysql adapter uses `--no-tablespaces`, so the dump user does not need the `PROCESS` privilege.
- `profiles.yaml` must list `/var/backups/restic/db` in `backup.source` and `dump-databases.sh` in `run-before`. The generated profile already does.
- Try it without backing up: `sudo /opt/backup/scripts/dump-databases.sh`.

### Stop/start containers to copy their volumes

For apps whose data is plain files that must be consistent on disk (SQLite, config databases...), stop the container while restic copies the volume.

```yaml
services:
  app:
    labels:
      backup.container_stop: "true"
```

Then in `/opt/backup/profiles.yaml`:

```yaml
backup:
  source:
    - "/path/to/app/compose-dir"   # compose file, .env
    - "/path/to/app/data"          # the volume / bind mount
  run-before:
    - "/opt/backup/scripts/docker-stop-containers.sh"    # first, so nothing writes during the dump/copy
    - "/opt/backup/scripts/dump-databases.sh"
  run-finally:
    - "/opt/backup/scripts/cleanup.sh"
    - "/opt/backup/scripts/docker-start-containers.sh"   # last, runs even if the backup failed
```

- The scripts are installed by `installer.sh` but only run if referenced in `profiles.yaml`.
- Stopped containers are recorded in `/run/resticprofile/stopped-containers`. `docker-start-containers.sh` starts only those, and only if they still carry the label.
- If a run dies and leaves that file behind, the next backup refuses to start. Check which containers are down, start them, then delete the file.
- Containers are down for the whole backup window. Do not use this on a container that has to stay up (e.g. DNS); dump its database instead.
- Mount paths must be in `source`; the label only stops the container, it does not select what is backed up.

## Usage

```bash
CFG=/opt/backup/profiles.yaml
REPO=/var/backups/restic/repository
PW=/opt/backup/password

# Test DB dumps only
sudo /opt/backup/scripts/dump-databases.sh

# Run a backup now
sudo resticprofile --config $CFG docker-backup.backup

# Apply retention
sudo resticprofile --config $CFG docker-backup.forget

# List snapshots / check repo integrity
sudo restic --repo $REPO --password-file $PW snapshots
sudo restic --repo $REPO --password-file $PW check

# Timer / logs
systemctl list-timers resticprofile-backup.timer
sudo systemctl start resticprofile-backup.service
sudo systemctl status resticprofile-backup.service
sudo journalctl -u resticprofile-backup.service -n 100 --no-pager
```

## Restore

```bash
# Restore the latest snapshot (or a snapshot ID) to a scratch dir
sudo restic --repo $REPO --password-file $PW restore latest --target /tmp/restore

# Only some paths
sudo restic --repo $REPO --password-file $PW restore latest --target /tmp/restore --include /opt/myapp

# Browse a snapshot instead
sudo restic --repo $REPO --password-file $PW mount /mnt/restic
```

Database dumps are under `/tmp/restore/var/backups/restic/db/`:

```bash
# PostgreSQL (*.dump, custom format)
docker exec -i <container> pg_restore -U postgres -d <database> --clean --if-exists < <file>.dump

# MariaDB / MySQL (*.sql.gz)
gunzip -c <file>.sql.gz | docker exec -i -e MYSQL_PWD="$DB_PASSWORD" <container> mysql -u root <database>
```

## Notes

- Host is assumed to be Debian/Ubuntu (`apt`) on amd64.
- The repository lives on the same host: it protects against deletion/corruption, not loss of the host. Copy the repository elsewhere for offsite protection.
