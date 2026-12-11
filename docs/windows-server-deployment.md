# Pingo on Windows Server — real Docker Engine, no Docker Desktop, no login required

`docs/offline-installer-admin-bootstrap.md` explicitly left this gap open:

> Windows 10/11 **Enterprise** (or Pro) — a client SKU. Docker Desktop's
> WSL2 backend needs a client OS; **Windows Server needs a different
> (Hyper-V-container) path this bundle does not cover.**

This is that path. Two things make the client-SKU admin-bootstrap bundle
wrong for a server, not just "unsupported":

1. **Docker Desktop's installer refuses to run on Windows Server SKUs at
   all** — an installer-level OS check, not a soft compatibility warning.
2. Even on the client SKUs where it does run, Docker Desktop is a per-user
   tray application. Nothing starts until someone interactively logs in —
   which defeats the point of a server that reboots unattended with no one
   watching.

Instead, this bundle installs **real Docker Engine** (`dockerd` running as
an actual background service under systemd, not Docker Desktop) inside a
real Ubuntu 22.04 WSL2 distro, and runs `pinger-setup k8s deploy` — the
same already-tested Linux command the client-SKU bundle's
`wait-and-deploy.ps1` runs — against that engine. A SYSTEM-context "At
startup" scheduled task (not "At logon") boots the distro on every reboot
with zero login, ever.

## What's in the bundle

```
pingo-server-bootstrap-<ver>-windows-amd64/
  bootstrap-server.ps1          # run this, elevated, once
  README-SERVER-BOOTSTRAP.md    # this file
  payload/
    wsl-rootfs/
      ubuntu-22.04-server-cloudimg-amd64-root.tar.xz
    docker-engine-debs/
      docker-ce_*.deb  docker-ce-cli_*.deb  containerd.io_*.deb
      docker-buildx-plugin_*.deb  docker-compose-plugin_*.deb
      docker-ce-rootless-extras_*.deb  pigz_*.deb
    pinger-setup                 # Linux binary -- runs inside the WSL2 distro
    pingo-k8s-addon-<ver>-linux-amd64.tar
```

## Prerequisites on the server

- **Windows Server 2022** (build 20348) or later — this is where
  Microsoft's WSL2 support actually starts. Server 2019 predates it and
  isn't a supportable target for this bundle.
- An administrator account to run the bootstrap.
- No internet access needed at any point — everything is in the payload,
  including the WSL2 distro image and the Docker Engine packages
  themselves (this bundle does **not** rely on the target machine reaching
  `download.docker.com` or Ubuntu's apt mirrors).

## One-time admin steps

1. Copy the extracted bundle onto the server.
2. Open an elevated PowerShell (or just run the script — it self-elevates
   and prompts UAC if you don't).
3. Run:

   ```powershell
   .\bootstrap-server.ps1 -PayloadDir .\payload -Yes
   ```

That's the entire admin interaction. From here the script:

1. Enables the `Microsoft-Windows-Subsystem-Linux` and
   `VirtualMachinePlatform` Windows features if not already on. **If that
   required enabling anything, it reboots automatically** (30s warning,
   cancellable with `shutdown /a`) and **resumes itself automatically**
   after restart via a SYSTEM-context scheduled task — same
   resume-across-reboot mechanism as the client-SKU bootstrap script.
2. Imports the Ubuntu 22.04 WSL2 distro (`wsl --import`) from the offline
   rootfs tarball.
3. Enables systemd inside it (`/etc/wsl.conf`, `[boot] systemd=true`) —
   this is what lets `dockerd` (and everything downstream of it) run as a
   real background service instead of dying the moment the WSL session
   that started it ends.
4. Installs real Docker Engine from the vendored `.deb` packages, entirely
   offline (`apt-get install -y ./*.deb` against local files — no repo
   access needed).
5. Runs `pinger-setup k8s deploy` inside that distro, against that real
   Docker Engine: seeds minikube's cache, starts minikube with the `docker`
   driver, loads the four pre-saved images, applies the `k8s/*.yaml`
   manifests, generates secrets, bootstraps the first admin, verifies via
   `/healthz` on NodePort 30080. Exactly the same deploy flow the plain k8s
   add-on and the client-SKU bundle both already use.
6. **Sets minikube's container to `--restart=unless-stopped`.** This step
   exists because of a real, non-obvious gap found by live-testing: minikube
   does **not** set any restart policy on its own container by default. Without
   this step, `dockerd` itself would survive a reboot (systemd handles that)
   but the actual Pingo deployment inside minikube would not — silently
   defeating the entire point of this bundle. Confirmed by direct testing:
   crashing the container under load and watching it come back on its own,
   with this policy set and not without it.
7. Registers a SYSTEM-context Scheduled Task, trigger **"At startup"** (not
   "At logon"), that boots the WSL2 distro on every reboot. Verified by
   both the cmdlet call succeeding *and* reading the task back afterward —
   a real bug was found and fixed here too: `Register-ScheduledTask`'s own
   errors don't reliably stop the script even under
   `$ErrorActionPreference = "Stop"`, so a silent permission failure would
   otherwise have reported success while registering nothing.

## Ongoing operation (no login, ever)

Once bootstrapped, the server needs nothing further:

- On every reboot, the scheduled task boots the WSL2 distro non-interactively.
- `wsl.conf`'s `systemd=true` brings `dockerd` up on its own.
- Docker's own restart policy (step 6 above) brings minikube's container —
  and everything running inside it — back once `dockerd` is up.
- No one ever needs to log into the server for any of this.

To check on it, or make changes, an admin can at any time run:

```powershell
wsl -d PingoServer -- ./pinger-setup/k8s-addon-relative-path...
```

or more simply, drop into the distro directly:

```powershell
wsl -d PingoServer
cd /root/pingo-server
./pinger-setup k8s repair --addon-dir k8s-addon --yes   # recover from a deleted pod/deployment
./k8s-addon/kubectl get pods -n pingo
```

**Known limitation, carried over from the plain k8s add-on**: minikube's
`docker` driver runs the cluster node inside a container, so NodePort 30080
isn't necessarily reachable from outside the WSL2 distro's own network by
default. Use `./k8s-addon/minikube service pinger-backend -n pingo --url`
inside the distro to get a reachable tunnel, or configure Windows port
forwarding from the host's own network interface to the distro's IP —
see `docs/offline-installer-vm-verification.md` §11 for the same caveat
in more detail (that doc covers the client-SKU/Docker-Desktop case, but the
underlying NodePort-reachability issue is identical here).

## Building this bundle (connected machine)

```powershell
powershell -File scripts\fetch-third-party.ps1
powershell -File scripts\build-k8s-addon.ps1 -Version "0.4.0"
powershell -File scripts\build-server-bootstrap.ps1 -Version "0.4.0"
```

Produces both `dist\pingo-server-bootstrap-0.4.0-windows-amd64.tar` and
`dist\pingo-server-bootstrap-0.4.0-windows-amd64.zip` (identical contents,
both uncompressed/store -- the payload is already almost entirely
compressed data, so there's nothing to gain from DEFLATE-ing it again),
plus a `SHA256SUMS-server-bootstrap.txt` covering both.

Neither is built with PowerShell's own `Compress-Archive`: it fails
outright with `"Stream was too long"` on this payload, a real, documented
limitation of the .NET `ZipArchive` implementation it's built on, triggered
by the k8s add-on tar's single ~2.4 GB entry. The `.tar` is built with
Windows' own built-in `tar.exe` (bsdtar) instead -- same fix already used
for the Linux offline bundle in `scripts/build-bundle.ps1`.

The `.zip` is **not** built with `tar.exe` either, despite bsdtar being
able to write zip format: confirmed by reproduction (using the exact
`Shell.Application` COM `NameSpace` API Windows Explorer itself uses
internally to browse a zip, not just eyeballing it) that a bsdtar-written
zip of this payload is byte-valid -- .NET's own `ZipArchive` and Python's
`zipfile` both read it back correctly -- but Explorer's own built-in
"Compressed (zipped) Folder" double-click view shows it as completely
empty regardless. Instead, the `.zip` is built with `buildtools/dirzip`, a
small from-scratch Go tool using the standard library's `archive/zip`
directly (no shelling out to anything). Re-verified the same way after
switching: the `Shell.Application` COM view now correctly lists all
top-level entries and browses into `payload/` too, and a full
`Expand-Archive` extraction byte-matches the source tree. Both the `.tar`
and the `.zip` are safe to extract however's convenient, including
double-clicking the `.zip` in Explorer.

The WSL2 rootfs and Docker Engine `.deb` packages are pinned in
`third_party/manifest.json` under `windowsServer`, with real
upstream-published checksums (Canonical's SHA256SUMS for the rootfs,
Docker's/Ubuntu's own signed apt `Packages` index SHA256 fields for every
`.deb` — not TOFU, verified against the actual signed repo metadata at pin
time). The exact `.deb` set was harvested by actually running
`apt-get install --download-only` inside the real target rootfs image
(not a generic `ubuntu:22.04` Docker Hub image, which pulls in ~40
irrelevant base-system packages already present in the real WSL rootfs and
absent from it) — see the `windowsServer` section's own comments in the
manifest for the full reasoning.

## What has and hasn't been tested

**Live-tested for real** on a Windows 11 Pro dev machine (client SKU — no
Windows Server box was available; the one Server-specific check,
`ProductType`, was verified by direct code inspection and mirrors the
already-proven symmetric check in `bootstrap-admin-vm.ps1`, but not
exercised against a real Server installation):

- Real Docker Engine (not Docker Desktop) installed and ran correctly
  inside an imported WSL2 distro with systemd enabled — confirmed via
  `docker version` (`Server: Docker Engine - Community`, `Context: default`,
  as opposed to Docker Desktop's `desktop-linux` context).
- `pinger-setup k8s deploy` succeeded end-to-end against that real engine —
  independently confirmed via a direct `/healthz` request (200,
  `database.ok: true`), not just the tool's own printed summary.
- The full `bootstrap-server.ps1` script itself was run end-to-end (with
  only the OS-SKU guard and the two elevation-only steps bypassed for
  testing purposes, since no admin token or real Server box was available
  in that environment) and completed every step through a real deploy.
- **Two real bugs were found this way, not by code review, and are fixed**:
  `Test-Path` on a `Get-ChildItem`-returned `FileInfo` object silently
  fails (resolves via `.ToString()`, which for `FileInfo` is just the file
  Name, not its path) — fixed by using `.FullName` explicitly.
  `Register-ScheduledTask`'s own errors don't reliably stop the script
  under `$ErrorActionPreference = "Stop"` — fixed with an explicit
  `-ErrorAction Stop` plus a `Get-ScheduledTask` readback that throws if
  the task wasn't actually created.
- The restart-policy fix (step 6 above) was verified twice by directly
  observing the minikube container crash under load and come back on its
  own with zero manual intervention.
- A full `wsl --shutdown` (the closest available proxy to what a real
  Windows reboot does to WSL state) followed by running just the single
  command the boot-time scheduled task executes was confirmed to bring
  `dockerd` back on its own via systemd, with zero manual intervention.

**Not cleanly measured**: the exact wall-clock time for the *full* stack
(all four app containers, not just `dockerd` itself) to stabilize after a
cold restart. The test machine was running Docker Desktop's own complete
stack *simultaneously* alongside this second, independent Docker Engine
stack plus a nested minikube cluster — genuine resource contention from two
full container environments competing on one machine, which a real
dedicated Windows Server target (no competing Docker Desktop at all) would
not experience. The individual recovery mechanisms (systemd → dockerd,
container restart policy) are each independently confirmed working; only
the combined timing under that specific dual-stack contention is unproven.

**Not tested at all**: the Windows-features-enable → reboot → resume
chain (Step 1) on an actual bare Windows Server VM with neither WSL2 nor
Hyper-V features present yet — this dev machine already had WSL2 enabled
(Docker Desktop's own prerequisite). Do a real bare-VM run before relying
on this for a genuinely from-scratch server provisioning, the same
caution `docs/offline-installer-admin-bootstrap.md` already gives for its
own equivalent untested chain.
