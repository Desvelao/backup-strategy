# backup-strategy

Scripts and docs for backing up my infrastructure.

| Directory | What |
|---|---|
| [`manager/`](manager/README.md) | Single Go binary (built in a container) that embeds the backup modules `docker-host`, `syncthing` and `files` (each installed under `/opt/bkp/modules/<module>/`) and manages them: install, diff, status, run, restore, doctor. |
| [`phone/`](phone/android-backup-plan.md) | Android backup plan (Aegis + Syncthing-Fork); the server side is the generic `syncthing` module (Android phone is one use case). |
| [`server/`](server/README.md) | Legacy standalone version of the Docker host backup (superseded by the `docker-host` module of `manager/`). |
