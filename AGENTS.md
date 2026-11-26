# AGENTS.md

Scripts and docs for backing up my infrastructure. See [README.md](README.md).

## Layout

- `manager/`: Go binary embedding the backup modules (`modules/`), built in a container (`make test`, `make build`). Documented in [manager/README.md](manager/README.md). The binary's name must not appear in its source; it comes from the `BIN_NAME` build arg. Modules install under `<BASE_DIR>/<module>` (build arg `BASE_DIR`, default in the Makefile, `--base-dir` at runtime); modules must stay generic (no use-case names).
- `phone/`: Android backup plan; its server side is the generic `syncthing` module.
- `server/`: legacy standalone Docker host backup (`installer.sh`, systemd units, `profiles.example.yaml`). Not modified; superseded by `manager/modules/docker-host`. Documented in [server/README.md](server/README.md).

## Conventions

- Keep `server/README.md` in sync when changing `installer.sh`, the systemd units or the profile template.
- Keep `manager/README.md` in sync when changing the CLI or a manifest. A new backup type is a new module, not a copy of another one.
- This repo is authored on a dev machine and deployed on other servers: do not run installers or install packages locally. Building and testing in containers is fine (`make -C manager test build`); run the built binary only inside a throwaway container, never on the host.
- Shell scripts stay executable.
- Each released app keeps its own `CHANGELOG.md` (e.g. `manager/CHANGELOG.md`), updated for user-visible changes. The `vX.Y.Z` tag version is shared by the repo.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org): `type(scope): description`, e.g. `feat(server): add mariadb adapter`. Types: `feat`, `fix`, `docs`, `refactor`, `chore`.
