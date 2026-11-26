# manager

A single static Go binary that embeds the backup modules ([restic](https://restic.net) + [resticprofile](https://creativeprojects.github.io/resticprofile/), scheduled by systemd) and manages them: install, status, run, restore, doctor, uninstall.

All installed modules share **one resticprofile profile (`backup`), one repository and one systemd timer**. A module contributes what to back up (sources, excludes, tags) and the scripts to run before/after the backup; the manager merges the contributions of the installed modules into a single `profiles.yaml`. Installing or removing a module adds or removes its sources and hooks (for example the script stopping containers) from that profile.

It supersedes the standalone Docker host backup in [`../server/`](../server/README.md), which stays as the legacy version.

In the examples `$BIN` is the binary you built (its name comes only from the build, see below; the program prints whatever name it was invoked with).

## Build (in a container, nothing installed on the host)

Only Docker (with buildx) is needed.

```bash
cd manager
make test                    # go vet + go test, in a container
make build                   # bin/<BIN_NAME>-linux-{amd64,arm64}, ~4 MB each, static; always rebuilt without Docker cache
make build BIN_NAME=mytool BASE_DIR=/srv/mods VERSION=1.0.0
make tidy                    # regenerate go.mod / go.sum after changing dependencies
```

`BIN_NAME` and `BASE_DIR` (defaults in the `Makefile`) are build settings; the Go source never mentions either default. `BIN_NAME` names the output file. `BASE_DIR` is the directory holding one subdirectory per installed module (default `/opt/bkp/modules`, so a module `x` lives in `/opt/bkp/modules/x`); `--base-dir` overrides it at runtime. The build fails if either is empty.

## Deploy

```bash
scp bin/$BIN-linux-amd64 server:/usr/local/bin/$BIN     # on the target server
```

Install `restic` and `resticprofile` on the server first (see [`../server/README.md`](../server/README.md) and the resticprofile [installation docs](https://creativeprojects.github.io/resticprofile/installation/)), then:

```bash
$BIN list
sudo $BIN install <module> --dry-run     # preview
sudo $BIN install <module>
sudo $BIN enable                         # start the timer (once)
```

`install` shows what it will do and asks `Proceed? [y/N]` (`--yes` skips the question). The timer runs daily at `*-*-* 02:00:00` unless you pass `--schedule` (any systemd `OnCalendar`); a later install keeps the installed schedule.

**Copy the password file (`<base>/.shared/password`) somewhere safe, off the host. Without it the backups cannot be restored.**

## Commands

| Command | What it does |
|---|---|
| `list` | Modules (embedded and from `--modules-dir`) and whether they are installed. |
| `install <module> [--dry-run] [--force/-f] [--yes/-y] [--schedule CAL] [--root DIR] [--base-dir DIR]` | Checks dependencies, creates the user, directories, password (random, 0600, only the first time), the module's files, regenerates the shared `profiles.yaml` with the module included, initializes the repository (first time), validates the profile and installs the single service/timer. Idempotent. Prints the steps and asks `Proceed? [y/N]` unless `--yes`. Asks before overwriting a file you edited (see below); never touches an existing password or repository. `--dry-run` prints the steps; failed dependency checks are warnings in a dry run and errors otherwise. |
| `uninstall <module> [--yes/-y] [--force/-f] [--dry-run]` | Removes the module from the profile (its sources and hooks disappear) and its installed marker; asks first. The module's files (scripts, data), the repository and the password are kept. With the last module it also disables the timer and removes the units. `uninstall --legacy` removes the per-module timers (`resticprofile-backup@*`) of older versions. |
| `profile` | Prints the profile generated from the installed modules. |
| `enable` / `disable` | `systemctl enable --now` / `disable --now` on the timer. |
| `status` | Installed modules, snapshot count and last snapshot, timer and last service result. |
| `run` | `resticprofile backup.backup` then `.forget`, like the systemd service. |
| `restore [--target DIR] [--include PATH]...` | `restic restore latest` (default target `/var/tmp/backup-restore`). |
| `doctor` | Commands, password file mode, profile, repository, timer enabled, hook scripts executable, containers running. |
| `diff [--all] [--no-color]` | Compares every file the installed modules consist of (module files, `profiles.yaml`, systemd units, drop-in) with the file on the host and prints unified diffs, `missing` for files not installed and a summary line. Identical files are listed only with `--all`. Exit status 0 when everything matches, 1 otherwise. The password is never read. |
| `new-module <name> [--dir DIR]` | Scaffolds a module to use with `--modules-dir`. |
| `version` | Build version. |

Messages that refer to a file, directory or repository always show its absolute path, in dry runs and real runs alike. `install` labels each file `Create`, `Unchanged`, `Overwrite` or `Keep existing`.

### Overwriting existing files

When a file `install` writes already exists and differs from the embedded version (content, or only permissions), `install` asks before replacing it. `profiles.yaml` is the exception while it is still exactly what the manager generated for the previous set of modules: adding or removing a module updates it without a question. Once you edit it by hand it is asked about like any other file, so edit-then-reinstall never loses your changes silently. The same applies to the timer after `--schedule` (explicit, so no question) versus a hand-edited unit (asked). All questions are asked first, before anything is changed:

```
Overwrite /opt/bkp/modules/docker-host/scripts/cleanup.sh (module file, differs from embedded)
  [y]es / [n]o (default) / [d]iff / [a]ll remaining / [q]uit:
```

| Answer | Effect |
|---|---|
| `y` | overwrite this file |
| `n` or Enter | keep it (shown as `Keep existing ... declined`) |
| `d` | show the unified diff (installed vs embedded), then ask again |
| `a` | overwrite this and every remaining file without asking |
| `q` or end of input | abort; nothing has been changed |

- `--force` / `-f` overwrites every differing file without asking, `profiles.yaml` included. The password and the repository are never touched.
- Without a terminal (cron, pipes, CI) it cannot ask: `install` fails before changing anything and tells you to use `--force` (overwrite questions) or `--yes` (confirmation).
- `--dry-run` never asks; it lists the files it would overwrite (`[asks first, or pass --force]` or `[--force]`).
- Files that are identical are not touched (`Unchanged`). Use `diff` to review all differences beforehand. `run`, `restore` and `status` print the config, repository and password file they use.

Example:

```
$ sudo $BIN diff
== embedded vs installed
differs  /opt/bkp/modules/docker-host/scripts/cleanup.sh (module file)
--- /opt/bkp/modules/docker-host/scripts/cleanup.sh (installed)
+++ /opt/bkp/modules/docker-host/scripts/cleanup.sh (embedded)
@@ -8,4 +8,4 @@
 rm -rf "${BACKUP_DIR:?}"/*
 
-echo "==> Cleanup finished."
+echo "==> Cleanup completed."
missing  /etc/systemd/system/resticprofile-backup.timer (systemd unit, not installed)
1 differ, 1 missing, 11 identical
```

Common options: `--base-dir DIR` (where modules are installed), `--modules-dir DIR` (modules found there take precedence over the embedded ones) and `--root DIR` (operate on a directory tree instead of `/`; commands that change the system such as `useradd`, `chown`, `systemctl` and `restic init` are skipped; used by the tests).

## Modules

Each module is a directory under `modules/` (embedded at build time) or under `--modules-dir`, and is installed under `<base>/<module>/` (default `/opt/bkp/modules/<module>/`): scripts, data and its own configuration. What all modules share lives in `<base>/.shared/`: `profiles.yaml` (generated), `password` and `repository/`.

| Module | What it contributes | Installed tree |
|---|---|---|
| `docker-host` | `/etc`, `/opt` and database dumps of a Docker host. Hooks: stop containers labeled `backup.container_stop=true` and dump databases (`backup.*` labels) before, clean the dumps and start the containers after. Same behaviour as [`../server/`](../server/README.md), now wired automatically. | `db/`, `scripts/`, `commands/` |
| `syncthing` | Folders received by a Syncthing instance running in Docker from other devices or servers. | `data/<source>/<folder>/`, `syncthing/` (compose project and config) |
| `files` | Regular files and directories listed in `sources.txt` (restic `files-from`). | `sources.txt` |

```
modules/<name>/
  module.yaml          manifest (below)
  <dir>/...            files copied to the host, listed under `files:`
```

The single snapshot covers the sources of every installed module. `docker-host` backs up `/opt`, which contains the module trees and the password file (the repository itself is always excluded): keep the off-host copy of the password.

### Hooks

A module declares scripts for the four resticprofile backup hooks. The manager merges them across installed modules into the profile, sorted by `order` (then module name), so a stop script can run first and the start script last no matter which modules are installed:

```yaml
hooks:
  run-before:                  # before restic backup; a failure aborts the backup
    - {script: "<% .scripts_dir %>/docker-stop-containers.sh", order: 10}
    - {script: "<% .scripts_dir %>/dump-databases.sh", order: 20}
  run-after: []                # after a successful backup
  run-after-fail: []           # after a failed backup
  run-finally:                 # always, after everything else
    - {script: "<% .scripts_dir %>/cleanup.sh", order: 10}
    - {script: "<% .scripts_dir %>/docker-start-containers.sh", order: 90}
```

`script` is a command line whose program must live inside the module's directory (`<% .module_dir %>`); the module ships it under `files:`. Check the result with `$BIN profile`; `doctor` verifies the scripts exist and are executable.

### Manifest

```yaml
name: my-module                # must equal the directory name
description: what it backs up
vars: {key: value}             # extra template variables
requires: [docker]             # commands that must exist (restic and resticprofile always)
preflight: ["docker info"]     # commands that must succeed
user: {name: backup, system: true}
dirs:  [{path: ..., mode: "0750", owner: backup}]
files: [{from: hooks, to: /opt/my/scripts, mode: "0700"}]
backup:                        # merged into the shared profile's backup section
  source: [/etc]
  files_from: ["<% .module_dir %>/sources.txt"]   # files listing paths, read at backup time
  exclude: []
  tag: [my-tag]
hooks: {}                      # see Hooks
requires_units: [docker.service]   # systemd units the service requires (merged)
containers: [syncthing]        # checked by `doctor`
post_install: |                # printed after install
```

Unknown fields, unresolved variables and bad modes are rejected when the module loads.

### Templates

Templates use `<% .name %>` (custom delimiters, so shell `${}`, Docker `{{ }}` and YAML in module files are left alone). Available variables: `name`, `base_dir`, `module_dir` (`<base_dir>/<name>`), `shared_dir` (`<base_dir>/.shared`), `profile` (`backup`), `repository`, `password_file`, `profile_file` and everything under `vars:`. Values may reference each other; unknown keys and cycles are errors. Every file under `files:`, the `backup:` and `hooks:` entries are rendered.

### files

Backs up regular files and directories. The default list in `sources.txt` (`/home`) is only an example; skip paths another module already covers (such as `/etc` or `/opt`, backed up by `docker-host`). restic reads the file at every backup, so edits apply without reinstalling (reinstalling asks before overwriting it).

```bash
sudo $BIN install files
sudo $EDITOR /opt/bkp/modules/files/sources.txt
```

### syncthing

Other devices or servers share folders (Send Only) with Syncthing running in Docker on the server, which receives them (Receive Only) under `data/<source>/<folder>`. Restic backs up `data/` and the Syncthing config with the shared schedule and retention (7 daily / 4 weekly / 6 monthly; the profile is generated, see Retention below).

```bash
sudo $BIN install syncthing
id backup                                              # uid / gid for .env
cd /opt/bkp/modules/syncthing/syncthing && sudo cp .env.example .env && sudo $EDITOR .env
sudo install -d -o backup -g backup -m 0750 config     # owner = PUID:PGID from .env
sudo docker compose config && sudo docker compose up -d
```

- Create `config/` and give it to `PUID:PGID` **before the first `up`**. If it is missing, Docker creates it owned by root and Syncthing, running as `PUID`, loops with `Failed to acquire lock ... syncthing.lock: permission denied` and `chmod /var/syncthing/config: operation not permitted`. To fix an existing directory: `sudo chown -R backup: config` (use the account whose uid/gid you put in `.env`; if you changed `syncthing_user`, use that name), then `docker compose up -d`.
- Use one `<source>` directory per device or server (for example `phone`, `laptop`, `web01`), so the backup tree stays readable and restores can target one source.
- The admin GUI listens on `127.0.0.1:8384` only (`GUI_BIND` in `.env`): use `ssh -L 8384:127.0.0.1:8384 <server>`. Never expose it to the internet.
- On each remote device add the server as `tcp://<server-ip>:22000` (local discovery does not cross Docker's bridge network). Share folders as Send Only and accept them on the server as Receive Only under `/var/syncthing/data/<source>/<folder>` (host: `data/<source>/<folder>`). Only `22000` and `21027/udp` need to be reachable; do not forward them on the router.
- The restic repository (`<base>/.shared/repository`) is root-owned (0700), outside the container's reach.
- Many Debian/Ubuntu systems already have a system user called `backup` (uid 34). `install` reuses it; change `syncthing_user` in the manifest for a dedicated account.
- For a second independent copy of the repository use `restic copy` or `resticprofile --config <profile_file> backup.copy` after adding a `copy` section by hand (the manager asks before overwriting it).
- Restore: `$BIN restore --target DIR [--include <data path>]`. The snapshots also contain the Syncthing config, so re-pairing is optional after a server loss. If the server is lost, recover the repository from your secondary copy and the restic password, then `restore`.

#### Use case: Android phone

Plan: [`../phone/android-backup-plan.md`](../phone/android-backup-plan.md). Source name `phone`.

- On the phone, Aegis writes encrypted backups to `/storage/emulated/0/Backups/Aegis/`. Never sync plaintext 2FA exports; the Aegis vault password is never stored on the server.
- In Syncthing-Fork share `DCIM`, `Pictures`, `Documents`, `Download`, `Movies`, `Recordings` and `Backups/Aegis` as Send Only, Wi-Fi only. On the server accept them as Receive Only under `/var/syncthing/data/phone/<folder>`.
- Phone lost: install Aegis on the new phone, restore the encrypted vault (`$BIN restore --include <data_dir>/phone/Aegis`), enter the vault password and verify the accounts.

## Retention and the schedule

The generated profile keeps 7 daily / 4 weekly / 6 monthly snapshots (`forget --prune`, `check-after`). The schedule is the timer's `OnCalendar` (`install --schedule`). To use other values, edit `profiles.yaml`: it is yours from then on, and the manager asks before replacing it.

## Upgrading from per-module timers

Older versions gave each module its own profile, repository, `/etc/resticprofile/<module>.env` and `resticprofile-backup@<module>.timer`. `install` warns when it finds them; `sudo $BIN uninstall --legacy` removes those timers and units. The old repositories under `<base>/<module>/repository` are not deleted or migrated: remove them yourself once you no longer need the old snapshots.

## CI builds

Pushes to `main`, pull requests and manual runs (`workflow_dispatch`) run `.github/workflows/build.yml`: it runs the tests, builds the binaries with version `dev-<short sha>` and uploads the artifact `manager-<sha>` with `<BIN_NAME>-linux-amd64`, `<BIN_NAME>-linux-arm64` and `SHA256SUMS`. On pull requests `<sha>` is that of the merge commit GitHub builds. The repository variables `BIN_NAME` and `BASE_DIR` apply as for releases.

Download it from the run's page or with the GitHub CLI. Artifacts do not keep the executable bit:

```bash
gh run download <run-id> --dir dist
chmod +x dist/manager-*/*-linux-*
```

## Releases

Pushing a `vX.Y.Z` tag runs `.github/workflows/release.yml`: it runs the tests, builds the binaries with the tag as version and creates a GitHub release with `<BIN_NAME>-linux-amd64`, `<BIN_NAME>-linux-arm64` and `SHA256SUMS`. A tag with a suffix (`v1.2.0-rc1`) is marked as a pre-release.

The version is shared by the whole repository. The release notes are built from every `<app>/CHANGELOG.md` that has a `## [X.Y.Z]` section for the tag, each under the app's name; if none has one (for example for `-rc` tags), GitHub generates them. Before tagging, add the version's section to [CHANGELOG.md](CHANGELOG.md) and push it.

```bash
git tag -a v1.0.0 -m v1.0.0 && git push origin v1.0.0
```

The repository variables `BIN_NAME` and `BASE_DIR` (Settings, Variables) override the Makefile defaults when set.

## Validate on the server

```bash
sudo $BIN install <module> --dry-run
sudo $BIN doctor
sudo $BIN profile
sudo docker compose -f <base>/syncthing/syncthing/docker-compose.yml config   # syncthing
sudo resticprofile --config <base>/.shared/profiles.yaml backup.show
systemd-analyze verify /etc/systemd/system/resticprofile-backup.service
```

## Layout

```
cmd/main/            command dispatch
internal/module/     manifest loading and validation
internal/render/     <% %> templates
internal/plan/       ordered steps (dry run prints, execute applies)
internal/system/     files and commands, all under an optional --root
internal/restic/     snapshots listing
internal/diff/       unified diff (stdlib only)
internal/profile/    builds the shared profile from the modules' contributions
internal/ops/        install, uninstall, artifacts (files to write), diff, status, run, restore, doctor
internal/units/      embedded systemd units (service, timer)
modules/             embedded modules
```
