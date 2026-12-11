# Verifying the Offline Installer on an Empty Windows VM

This is the real acceptance test the plan (`docs/offline-installer-plan.md`) is
actually written for: a machine with **nothing preinstalled and no internet
access**. Everything up to now has been tested on this dev box (which already
has Go, Docker, git-bash, etc.) or inside Docker containers simulating a clean
Linux host. This guide walks through proving it works on a genuinely empty
Windows machine.

Current implementation status this guide exercises: native-mode
install/start/stop/restart/status/uninstall/diagnose/upgrade/rollback (all
flag-driven — **there is no interactive TUI wizard yet**, so every step below
uses `pinger-setup <command> --flag value --yes`), plus the optional k8s
add-on. Admin-mode native services (WinSW) are not implemented; the non-admin
path below is the one that must work.

## 0. Set up the VM

- Fresh Windows 11 or Windows Server 2019+, no dev tools, no Docker, no
  Visual C++ redistributables — as bare as you can get it.
- **Take a snapshot immediately after OS setup, before installing anything.**
  You'll want to revert between test runs (install → uninstall → reinstall
  gets messy otherwise, and a snapshot is the cleanest way back to zero).
- Create **two user accounts** to test both real-world shapes:
  1. A genuine standard (non-administrator) user.
  2. An administrator account, logged in **without** running anything
     elevated — this is the single most common Windows desktop
     configuration (one user, that user an admin, UAC filtering the token by
     default) and is the specific case that hit the `schtasks` bug
     documented below.
- To actually test "no internet," disconnect the VM's network adapter (or
  set a firewall rule blocking outbound) **after** transferring the bundle
  in step 2. Don't rely on "I just won't click anything network-y" — the
  whole point is proving the installer never needs it.

## 1. Build the bundle on your dev machine (not the VM)

```powershell
cd pinger
powershell -File scripts\fetch-third-party.ps1   # warm/verify the cache, if not already
powershell -File scripts\build-bundle.ps1 -Version "1.0.0"
```

This produces, in `dist\`:
- `pingo-offline-1.0.0-windows-amd64.zip`
- `pingo-offline-1.0.0-linux-amd64.tar.gz` (ignore for this guide)
- `SHA256SUMS.txt`

**For the upgrade/rollback test in step 9**, build a second version now too,
e.g.:

```powershell
powershell -File scripts\build-bundle.ps1 -Version "1.1.0"
```

(The installed app doesn't need to actually differ — this proves the
upgrade *mechanics* work, which is what matters here.)

## 2. Transfer to the VM

Copy `pingo-offline-1.0.0-windows-amd64.zip` (and `-1.1.0-` for step 9) plus
`SHA256SUMS.txt` to the VM via a shared folder, USB drive, or mounted ISO —
**not** a network download, since that would undercut the point.

On the VM, verify transfer integrity before trusting the file:

```powershell
certutil -hashfile pingo-offline-1.0.0-windows-amd64.zip SHA256
```

Compare the output against the matching line in `SHA256SUMS.txt`.

## 3. Extract and inspect

```powershell
Expand-Archive pingo-offline-1.0.0-windows-amd64.zip -DestinationPath pingo-1.0.0
cd pingo-1.0.0
dir
```

You should see: `pinger-setup.exe`, `README-OFFLINE.md`, `SHA256SUMS`,
`LICENSES\`, and `payload\` (containing `app\`, `pgsql-windows-amd64.zip`,
`prometheus-windows-amd64.zip`, `grafana-windows-amd64.zip`, `winsw.exe`,
`templates\`).

## 4. Install

Now disconnect the network if you're doing the full air-gap test. Then:

```powershell
.\pinger-setup.exe install --payload-dir .\payload --profile full --yes
```

Watch for all 8 steps to complete, ending with:

```
Install complete: full mode: healthz 200, degraded:false
URL: http://127.0.0.1:8080
Admin username: admin
Admin password (generated, save it now): <random>
Data dir: C:\Users\<you>\AppData\Local\Pingo-data
```

**Write down the admin password** — it's shown exactly once.

Expect one of two autostart outcomes, both correct:
- `-> schtasks` (genuine standard non-admin account), or
- `-> hkcu-run-key` (admin-capable-but-non-elevated account — `schtasks
  /create` is denied here by Windows itself, and the installer silently
  falls back to a registry Run-key entry; this is expected behavior, not a
  failure).

Default install root: `%LOCALAPPDATA%\Pingo`. Default data root:
`%LOCALAPPDATA%\Pingo-data`. Override with `--install-dir`/`--data-dir` if
you want to test a non-default path.

## 5. Verify the app itself

Open `http://127.0.0.1:8080` in a browser on the VM, log in with
`admin` / the printed password. Confirm:
- The dashboard loads.
- Grafana panels render (full profile) rather than showing "not configured."
- `pinger-setup status` (from the same install directory) reports:
  ```
  postgres: running
  prometheus: running
  grafana: running
  backend: running (FULL MODE)
  ```

## 6. Reboot survival (the actual Phase 2 acceptance criterion)

Reboot the VM. Log back in as the **same user** who installed (autostart is
per-user). Wait ~30 seconds, then check without running any pinger-setup
command yourself:

```powershell
curl http://127.0.0.1:8080/healthz
```

This must come back `"ok":true` **without** you having run
`pinger-setup start` — that's the whole point of autostart. If it's not up
yet, give it a few more seconds (Postgres init after boot isn't instant).

## 7. Lifecycle commands

```powershell
.\pinger-setup.exe stop
.\pinger-setup.exe status        # everything should show "not running"
.\pinger-setup.exe start
.\pinger-setup.exe status        # back to FULL MODE
.\pinger-setup.exe restart
```

## 8. Diagnose

```powershell
.\pinger-setup.exe diagnose
```

Unzip the resulting `diagnose-<timestamp>.zip` (in the data dir) and check
`config.yaml.redacted` — confirm `jwt_secret`, the DSN password, and
`grafana_key` all show `REDACTED`, not real values. Also skim `status.txt`
and `pg_controldata.txt` for sanity.

## 9. Upgrade + rollback

Extract the **second** bundle (`pingo-offline-1.1.0-windows-amd64.zip`)
somewhere else on the VM, e.g. `pingo-1.1.0\`. Run **that** version's
`pinger-setup.exe` against your existing install:

```powershell
cd ..\pingo-1.1.0
.\pinger-setup.exe upgrade --install-dir "$env:LOCALAPPDATA\Pingo" --payload-dir .\payload --yes
```

Confirm:
- It prints a backup path under `<data-dir>\backups\pre-1.1.0-<timestamp>.dump`.
- `Upgrade complete: 1.0.0 -> 1.1.0, full mode confirmed.`
- Your original admin login still works (proves data survived the binary swap).
- `install.json`'s `version` field now reads `1.1.0`.

Then test rollback using the backup the upgrade just made:

```powershell
.\pinger-setup.exe rollback --install-dir "$env:LOCALAPPDATA\Pingo" --to-backup "<data-dir>\backups\pre-1.1.0-<timestamp>.dump" --to-version 1.0.0 --yes
```

Confirm the same admin login works afterward and `install.json` shows
`1.0.0` again.

**Optional deeper test:** to actually exercise the *auto-revert* path
(rather than just the successful-upgrade path), deliberately corrupt the
second version's `payload\app\bin\pinger.exe` (e.g. overwrite it with a text
file) before running `upgrade` — it should detect the failure and revert to
the working `1.0.0` automatically rather than leaving the system broken.

## 10. Uninstall

```powershell
.\pinger-setup.exe uninstall --yes
```

Confirm the install directory is gone (give it a couple seconds — Windows
can't delete its own running `.exe`, so this finishes via a brief detached
helper) but the data directory is **not**. Then reinstall and test the
destructive form:

```powershell
.\pinger-setup.exe uninstall --purge-data --yes
```

Confirm both the install and data directories are gone.

## 11. Optional: k8s/minikube add-on

This is admin-only and needs Docker Desktop — install it on the VM first
(documented prerequisite, not bundled; needs internet or its own offline
installer, so this step alone isn't air-gapped).

```powershell
Expand-Archive pingo-k8s-addon-0.4.0-windows-amd64.zip -DestinationPath k8s-addon
.\pingo-1.0.0\pinger-setup.exe k8s deploy --addon-dir .\k8s-addon --yes
```

**Known Windows/Mac limitation:** minikube's `docker` driver runs the
cluster node inside Docker Desktop's own VM, so the printed NodePort
30080 URL isn't directly reachable from the VM's own network stack the way
it would be on a real Linux+Docker host. To actually check health, open a
tunnel in a second window and leave it running:

```powershell
.\k8s-addon\minikube.exe service pinger-backend -n pingo --url
```

Use the `http://127.0.0.1:<port>` it prints instead of the NodePort URL
directly. (On a real Linux VM with Docker, `http://<minikube ip>:30080`
works directly — no tunnel needed.)

Test repair by breaking something first:

```powershell
.\k8s-addon\kubectl.exe delete deployment pinger-backend -n pingo
.\pingo-1.0.0\pinger-setup.exe k8s repair --addon-dir .\k8s-addon --yes
.\k8s-addon\kubectl.exe get pods -n pingo   # pinger-backend should be back and Running
```

## Known limitations to expect (not bugs)

- No interactive TUI wizard — every command needs its flags spelled out.
- `schtasks` autostart registration fails on admin-capable/non-elevated
  accounts; the HKCU Run-key fallback is the expected, correct behavior
  there, not an error to chase.
- k8s mode's NodePort isn't directly reachable on Windows/Mac (docker
  driver); use `minikube service --url` there, or test on a real Linux VM
  for the "no tunnel needed" experience the plan's acceptance criterion
  describes.
- `pinger-setup validate-data` (adopting a pre-existing data directory) and
  `pinger-setup prune` (removing old retained versions) are not
  implemented yet.
