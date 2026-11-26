# Changelog

All notable changes to the manager are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/). The version number is shared by the whole repository.

## [0.1.0] - 2026-11-26

First release.

### Added

- Single static binary for linux/amd64 and linux/arm64 that embeds the backup modules (restic and resticprofile, scheduled by systemd), published with `SHA256SUMS`.
- One shared resticprofile profile, repository and systemd timer for all installed modules, keeping 7 daily, 4 weekly and 6 monthly snapshots.
- Commands: `list`, `install`, `uninstall`, `profile`, `enable`, `disable`, `status`, `run`, `restore`, `doctor`, `diff`, `new-module` and `version`.
- Module `docker-host`: backs up `/etc`, `/opt` and database dumps (PostgreSQL, MariaDB, MySQL) selected with Docker labels, and can stop labeled containers during the backup.
- Module `syncthing`: backs up folders received by a Syncthing instance running in Docker, and its configuration.
- Module `files`: backs up the paths listed in `sources.txt`.
- Custom modules through `--modules-dir`, with manifests, templates and ordered backup hooks.
- `--dry-run` previews, confirmation before changes, and a prompt before overwriting files that differ (`--force` to skip it).
- Configurable binary name and module directory at build time (`BIN_NAME`, `BASE_DIR`), and `--base-dir` at runtime.
- `uninstall --legacy` to remove the per-module timers of earlier setups.
