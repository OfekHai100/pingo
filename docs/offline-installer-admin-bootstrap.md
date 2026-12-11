# Pingo Admin Bootstrap — bare Windows VM, one-time admin

This is the piece `docs/offline-installer-plan.md` deliberately left out: that
plan's k8s add-on (Part H) assumes Docker is *already installed* ("air-gapped
machine with Docker preinstalled" is Phase 4's acceptance criterion). This
bundle removes that assumption. It takes a Windows Enterprise VM with
**nothing preinstalled** — no Docker, no WSL2, no Hyper-V features, no
internet — to a running Pingo deployment (backend + Postgres + Prometheus +
Grafana, all in minikube), using administrator rights **exactly once**.
Everything after that first admin pass runs as a regular standard user.

## What's in the bundle

```
pingo-admin-bootstrap-<ver>-windows-amd64/
  bootstrap-admin-vm.ps1        # run this, elevated, once
  README-ADMIN-BOOTSTRAP.md     # this file
  payload/
    Docker Desktop Installer.exe
    wsl_update_x64.msi
    pinger-setup.exe
    wait-and-deploy.ps1
    k8s-addon/
      minikube.exe  kubectl.exe  minikube-cache/  images/  manifests/
```

## Prerequisites on the VM

- Windows 10/11 **Enterprise** (or Pro) — a client SKU. Docker Desktop's
  WSL2 backend needs a client OS; Windows Server needs a different
  (Hyper-V-container) path this bundle does not cover.
- A **standard (non-administrator) local user account already created** —
  this is who runs Pingo day to day. The bootstrap script does not create
  accounts (password/policy choices belong to whoever provisions the VM).
  It's fine if that account has never logged in yet.
- An administrator account to run the bootstrap itself.
- No internet access needed at any point — everything is in the payload.

## One-time admin steps

1. Copy the extracted bundle onto the VM (USB/shared folder/ISO — not a
   network download, if you're testing the air-gap property for real).
2. Open **an elevated PowerShell** (or just run the script — it self-elevates
   and prompts UAC if you don't) as the administrator account.
3. Run:

   ```powershell
   .\bootstrap-admin-vm.ps1 -PayloadDir .\payload -TargetUser <standard-username> -Yes
   ```

That's the entire admin interaction. From here the script:

1. Enables the `Microsoft-Windows-Subsystem-Linux` and
   `VirtualMachinePlatform` Windows features if not already on.
2. **If that required enabling anything, it reboots automatically** (30s
   warning, cancellable with `shutdown /a`) and **resumes itself
   automatically** after restart via a SYSTEM-context scheduled task — no
   need to log back in as admin and re-run anything.
3. Installs the WSL2 kernel update package and sets WSL's default version
   to 2.
4. Installs Docker Desktop silently (`--quiet --accept-license
   --backend=wsl-2`). If Docker's own installer demands a second reboot
   (exit code 3010), the same auto-resume mechanism handles it.
5. Adds `<standard-username>` to the local `docker-users` group — this is
   the actual mechanism that lets a non-admin run Docker/minikube/kubectl
   afterward; nothing else in this flow needs elevation.
6. Registers a one-time logon trigger for `<standard-username>` (a
   scheduled task, or a Startup-folder shortcut if scheduled-task
   registration is blocked by policy) that runs `payload\wait-and-deploy.ps1`.

Every step is idempotent (checked before acting), so re-running the script
manually is always safe if something needs retrying.

## What happens next (no admin needed)

Log in as `<standard-username>`. At that logon:

- Docker Desktop starts automatically (machine-wide autostart entry).
- `wait-and-deploy.ps1` fires, waits for `docker info` to succeed (Docker
  Desktop takes 1–3 minutes to finish starting, longer on its very first
  start), then runs:

  ```
  pinger-setup.exe k8s deploy --addon-dir payload\k8s-addon --yes
  ```

  which is the same offline, zero-registry-access deploy flow as the plain
  k8s add-on (Part H): seeds minikube's cache, starts minikube with the
  `docker` driver, loads the four pre-saved images, applies the `k8s/*.yaml`
  manifests, generates secrets, bootstraps the first admin, and verifies via
  `/healthz` on NodePort 30080.
- A message box reports success (with a pointer to the log) or, on
  failure/timeout, reports that it will retry automatically at the next
  logon — it does **not** remove its own trigger until a deploy actually
  succeeds.
- Progress and the final admin URL/credentials are logged to
  `%LOCALAPPDATA%\Pingo\k8s-auto-deploy.log` under that user's profile.

**Known Windows limitation carried over from the plain k8s add-on:**
minikube's `docker` driver runs the cluster node inside Docker Desktop's own
VM, so NodePort 30080 isn't directly reachable from the VM's own network
stack. Use `payload\k8s-addon\minikube.exe service pinger-backend -n pingo
--url` to get a reachable `http://127.0.0.1:<port>` tunnel — see
`docs/offline-installer-vm-verification.md` §11 for the same caveat in more
detail.

## Ongoing operation (still no admin needed)

`<standard-username>` can run, at any time, with no elevation:

```powershell
payload\pinger-setup.exe k8s repair --addon-dir payload\k8s-addon --yes
```

to recover from a deleted pod/deployment, or any `kubectl`/`minikube`
command directly using the binaries in `payload\k8s-addon\`.

## Building this bundle (connected machine)

```powershell
powershell -File scripts\fetch-third-party.ps1
powershell -File scripts\build-k8s-addon.ps1 -Version "0.4.0"
powershell -File scripts\build-admin-bootstrap.ps1 -Version "0.4.0"
```

Produces `dist\pingo-admin-bootstrap-0.4.0-windows-amd64.zip` plus a
`SHA256SUMS-admin-bootstrap.txt` for transfer-integrity verification.

## What has and hasn't been tested

Built and verified on the dev machine: the bundle assembles correctly, both
new scripts parse cleanly, and `k8s deploy`/`k8s repair` themselves are
already live-tested (see project memory: recovered a fully-deleted
Deployment end to end). **The admin-bootstrap script's Windows-feature-enable
→ reboot → resume → Docker install → docker-users → logon-trigger chain has
not yet been run start-to-finish on an actual bare VM** — do that before
relying on it for a real one-time provisioning run, the same way
`docs/offline-installer-vm-verification.md` was used to validate the base
installer. Watch in particular for: the `schtasks /np` cross-account
registration (falls back to a Startup-folder shortcut if blocked by policy,
but confirm which path your VM takes); and Docker Desktop's exact silent-install
exit codes on the actual target Windows build (this script trusts the
documented `0`/`3010` convention).
