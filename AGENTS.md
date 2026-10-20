# AGENTS.md

Scripts and docs for backing up my infrastructure. See [README.md](README.md).

## Layout

- `server/`: restic + resticprofile backup of a Docker host (`installer.sh`, systemd units, `profiles.example.yaml`). Documented in [server/README.md](server/README.md).

## Conventions

- Keep `server/README.md` in sync when changing `installer.sh`, the systemd units or the profile template.
- Shell scripts stay executable.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org): `type(scope): description`, e.g. `feat(server): add mariadb adapter`. Types: `feat`, `fix`, `docs`, `refactor`, `chore`.
