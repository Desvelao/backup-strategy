# Android Automated Backup Plan

## 1. Objective

Automatically back up selected Android directories and 2FA credentials to a LAN server.

Components:
- Aegis Authenticator: encrypted 2FA vault and automatic local backups.
- Syncthing-Fork: Android-to-server LAN synchronization.
- Syncthing: Linux server receiver.
- Restic: encrypted, deduplicated, versioned backups.
- resticprofile: backup configuration, scheduling and retention.

## 2. Android Configuration

### Aegis Authenticator

1. Install Aegis Authenticator.
2. Export all accounts from Google Authenticator.
3. Import the accounts into Aegis.
4. Verify imported accounts and generated codes.
5. Configure a strong vault password.
6. Enable automatic encrypted backups.
7. Configure local backup directory:

   /storage/emulated/0/Backups/Aegis/

8. Keep the Aegis vault password separate from the backup.

### Syncthing-Fork

Install Syncthing-Fork.

Configure these folders for synchronization:

- DCIM
- Pictures
- Documents
- Download
- Movies
- Recordings
- Backups/Aegis

Phone folder mode: Send Only.

Configure synchronization over home Wi-Fi.

## 3. Linux Server Setup

Assumption: Debian/Ubuntu Linux.

Install packages:

    sudo apt update
    sudo apt install restic syncthing

Install resticprofile following its official documentation:

https://creativeprojects.github.io/resticprofile/installation/

Create backup directories:

    sudo mkdir -p /srv/backups/android/incoming
    sudo mkdir -p /srv/backups/android/restic
    sudo mkdir -p /etc/resticprofile

Use a dedicated backup account for Syncthing and Restic.

Example permissions:

    sudo chown -R backup:backup /srv/backups/android
    sudo chmod -R 750 /srv/backups/android

## 4. Server Syncthing Configuration

1. Run Syncthing under the backup account.
2. Open its local administration interface.
3. Pair the Android device.
4. Accept the shared Android folders.
5. Set server destinations under:

   /srv/backups/android/incoming/

6. Set server folders to Receive Only.
7. Set Android folders to Send Only.
8. Restrict connections to the home LAN where practical.
9. Do not expose the administration interface publicly.

## 5. Restic Configuration

Create a strong repository password:

    sudo sh -c 'umask 077; openssl rand -base64 32 > /etc/resticprofile/password'

Store a separate secure copy of this password.

Create:

    /etc/resticprofile/profiles.toml

Configuration:

    version = "1"

    [default]
    repository = "/srv/backups/android/restic"
    password-file = "/etc/resticprofile/password"

    [default.backup]
    source = [
        "/srv/backups/android/incoming"
    ]
    schedule = "daily"
    schedule-permission = "system"
    verbose = true

    [default.retention]
    after-backup = true
    keep-daily = 14
    keep-weekly = 8
    keep-monthly = 12
    prune = true

## 6. Initialize Repository

Run as the backup account:

    sudo -u backup resticprofile \
      --config /etc/resticprofile/profiles.toml init

## 7. First Backup

    sudo -u backup resticprofile \
      --config /etc/resticprofile/profiles.toml backup

## 8. Enable Scheduling

    sudo -u backup resticprofile \
      --config /etc/resticprofile/profiles.toml schedule

Verify that the scheduler has been installed and that the backup account has the necessary permissions.

## 9. Backup Verification

List snapshots:

    sudo -u backup resticprofile \
      --config /etc/resticprofile/profiles.toml snapshots

Check repository integrity:

    sudo -u backup resticprofile \
      --config /etc/resticprofile/profiles.toml check

Test restoration:

    sudo -u backup restic \
      -r /srv/backups/android/restic \
      restore latest \
      --target /tmp/android-restore-test

## 10. Retention Policy

- Daily: 14 snapshots.
- Weekly: 8 snapshots.
- Monthly: 12 snapshots.
- Prune obsolete snapshots after backup.

## 11. Security Requirements

- Encrypt Restic repositories.
- Keep Restic and Aegis passwords separately.
- Never synchronize plaintext 2FA exports.
- Keep at least one additional copy of the Restic password.
- Restrict server administration to trusted LAN access.
- Consider a second independent backup repository.
- Do not rely on synchronization alone as a backup.

## 12. Recovery Procedure

If the phone is lost:

1. Install Aegis on a replacement phone.
2. Restore the encrypted Aegis vault.
3. Enter the Aegis vault password.
4. Verify 2FA accounts.
5. Restore other phone directories from the server if needed.

If the server is lost:

1. Recover the Restic repository from the secondary storage.
2. Retrieve the Restic password.
3. Run Restic snapshots and check.
4. Restore the required backup.

## 13. Official Documentation

Aegis:
https://getaegis.app/

Syncthing-Fork:
https://github.com/Catfriend1/syncthing-android

Syncthing:
https://syncthing.net/

Restic:
https://restic.net/

resticprofile:
https://creativeprojects.github.io/resticprofile/

