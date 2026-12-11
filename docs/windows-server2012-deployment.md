# Pingo on Windows Server 2012 / 2012 R2 — Hyper-V + real Docker Engine

`docs/windows-server-deployment.md` (the WSL2-based bundle) needs Windows
Server 2022, because WSL2's systemd support is what makes it work — and WSL2
itself doesn't exist at all before Server 2019. `docs/offline-installer-admin-bootstrap.md`
(Docker Desktop) needs a **client** SKU; Docker Desktop's installer refuses
to run on any Server edition, full stop. Neither can run on Server 2012 or
2012 R2.

This bundle is for that case specifically. What 2012/2012 R2 **does** have,
since Server 2008: **Hyper-V**. Instead of WSL2, this provisions a real
Ubuntu Linux **Generation 1** virtual machine, seeded via
[cloud-init](https://cloudinit.readthedocs.io/)'s offline **NoCloud**
mechanism to install real Docker Engine and deploy Pingo via minikube fully
unattended at first boot — no network access, no login, ever.

## Why Generation 1, specifically

Generation 2 Hyper-V VMs weren't introduced until **Server 2012 R2** — plain
Server 2012 only ever supports Generation 1. Since this bundle is meant for
"any version of 2012," Generation 1 is the only choice that works on both.
It's also simpler: no UEFI Secure Boot template/trust questions to answer,
just legacy BIOS + GRUB2, which is exactly how Ubuntu's own cloud image is
actually built (confirmed by inspection: its GPT partition table includes a
dedicated GRUB2 BIOS-boot partition).

## What ships

```
pingo-server2012-bootstrap-<ver>-windows-amd64.zip  (and an identical .tar)
  bootstrap-server2012.ps1        # run this, elevated, once
  README-SERVER2012-BOOTSTRAP.md  # this file
  payload/
    ubuntu-22.04-hyperv.vhd       # Ubuntu 22.04 cloud image, converted + resized to 20GB
    seed.iso                      # cloud-init NoCloud disc: user-data, meta-data,
                                   # AND the full offline payload (Docker Engine .debs,
                                   # pinger-setup, the k8s add-on) all on one disc
```

Only one seed/data disc, not a separate data VHD: the payload's largest
single file (the ~2.4 GB k8s add-on tar) fits comfortably under ISO9660's
practical per-file ceiling, so there was no need for the extra moving part
of formatting and mounting a second virtual disk.

## Prerequisites

- Windows Server **2012 or 2012 R2** (Standard or Datacenter — Hyper-V
  availability doesn't depend on edition, only on the Hyper-V-capable role
  being installable, which both support). Newer Server versions work too;
  this bundle just doesn't assume anything newer than 2012 is available.
- An administrator account to run the bootstrap.
- No internet access needed at any point, on the host or inside the guest
  VM — everything, including the guest's Docker Engine packages, is on the
  seed disc.

## One-time admin steps

1. Copy the extracted bundle onto the server.
2. Open an elevated PowerShell (or just run the script — it self-elevates
   and prompts UAC if you don't).
3. Run:

   ```powershell
   .\bootstrap-server2012.ps1 -PayloadDir .\payload -Yes
   ```

From here the script:

1. Installs the Hyper-V role if it isn't already (`Get-WindowsFeature`/
   `Install-WindowsFeature` — Server's `ServerManager` module, not client
   Windows's DISM-based feature cmdlets the other two bundles use). **If
   this requires a reboot, it reboots automatically** (30s warning,
   cancellable with `shutdown /a`) and **resumes itself automatically**
   after restart via a SYSTEM-context scheduled task — same
   resume-across-reboot mechanism the other two bootstrap scripts use.
2. Ensures a Hyper-V virtual switch exists — reuses one if present,
   otherwise creates an External switch on a connected physical NIC, or
   falls back to an Internal switch (host-only reachability) if no NIC is
   available.
3. Copies the base VHD into Hyper-V's own VM storage (`C:\Hyper-V\<vmname>\`,
   never boots directly out of the payload folder), resizes it to 20 GB
   (`-DiskGB` to change), creates the Generation 1 VM, and attaches
   `seed.iso` to its DVD drive.
4. Sets `-AutomaticStartAction Start` — Hyper-V's own **native** "start
   this VM when the host boots" feature. This is simpler than the WSL2
   bundle's autostart (which needed a scheduled-task workaround because WSL
   has no equivalent concept) — Hyper-V has had this built in since its
   first version.
5. Starts the VM, waits for it to report an IP address via Hyper-V's KVP
   Data Exchange integration service, then polls `/healthz` until Pingo
   reports ready (first-boot provisioning — installing Docker Engine,
   loading the k8s images, rolling out the deployment — can take several
   minutes; the script waits up to 20).

## What happens inside the VM (fully unattended)

`deploy/cloud-init/user-data.yaml` runs, **once**, at first boot only —
cloud-init tracks this per the VM's (fixed, static) instance-id and never
re-runs it on later boots, which is deliberate: recovery on subsequent
reboots comes from Docker Engine's own systemd service (installed enabled)
and minikube's container restart policy (set explicitly in the last step
below), not from this script firing again.

1. Mounts the cidata seed disc (by filesystem label, since cloud-init
   itself only reads `user-data`/`meta-data` from it and doesn't leave it
   mounted for later use).
2. Installs real Docker Engine from the offline `.deb` packages on that
   same disc (`apt-get install -y ./*.deb` — no repository access needed or
   attempted).
3. Extracts the k8s add-on and runs `pinger-setup k8s deploy` — the exact
   same already-tested Linux command every other bundle in this project
   uses.
4. Sets minikube's own container to `--restart=unless-stopped`. This step
   exists because of a real, non-obvious gap found by live-testing on the
   WSL2-based bundle: minikube sets **no** restart policy on its container
   by default. Without this, Docker Engine itself would survive a reboot
   (systemd handles that) but the actual Pingo deployment inside minikube
   would not.

Provisioning is logged to `/var/log/pingo-bootstrap.log` inside the guest —
connect via Hyper-V Manager's console (or `vmconnect`) to check it if
something goes wrong.

## Ongoing operation (no login, ever)

Once bootstrapped: every host reboot brings the VM back automatically
(Hyper-V's `AutomaticStartAction`), Docker Engine comes back via its own
systemd service, and the deployment comes back via its restart policy — no
one ever needs to log into the Windows host or the Linux guest for any of
this.

To check on it or make changes, connect to the VM (`vmconnect`, or via its
IP once known) and use `pinger-setup k8s repair`/`kubectl` directly, same
as the other bundles.

## Building this bundle (connected machine)

```powershell
powershell -File scripts\fetch-third-party.ps1
powershell -File scripts\build-k8s-addon.ps1 -Version "0.4.0"
powershell -File scripts\build-server2012-bootstrap.ps1 -Version "0.4.0"
```

Produces `dist\pingo-server2012-bootstrap-0.4.0-windows-amd64.zip` and
`.tar` (identical contents) plus `SHA256SUMS-server2012-bootstrap.txt`.
Needs Docker running on the *build* machine (used to convert the Ubuntu
cloud image from qcow2 to VHD and resize it — the target Server 2012/2012 R2
box itself never needs Docker Desktop or WSL2 for anything, only the
already-offline `.deb`-based Docker Engine that ships inside the seed disc).

The Ubuntu cloud image and Docker Engine `.deb` packages are pinned in
`third_party/manifest.json` under `windowsServer2012`/`windowsServer`, with
real upstream-published checksums (Canonical's SHA256SUMS for the cloud
image, Docker's/Ubuntu's own signed apt `Packages` index for the `.deb`s —
the same packages the WSL2 bundle already pins, reused as-is since it's the
same Ubuntu 22.04/jammy target either way).

**A real, non-obvious build detail worth knowing**: the ISO9660 writer used
to build `seed.iso` (`buildtools/mkcidata`, via `github.com/kdomanski/iso9660`)
sanitizes filenames for strict format compliance — dots become underscores,
long names get truncated. Confirmed by reproduction:
`pingo-k8s-addon-0.4.0-linux-amd64.tar` lands on the disc as something like
`pingo-k8s-addon-0_4_0-li.tar`. `.deb` package installs are unaffected
(the provisioning script matches them with a wildcard glob), but anything
referenced by an *exact* filename gets staged onto the disc under a short,
dot-free name first (`k8s-addon.tar`) rather than relying on any particular
mangling of the original.

## What has and hasn't been tested

**Live-tested for real**, end-to-end, using the actual provisioning logic
(not just code review):

- The Ubuntu **generic** cloud image was downloaded, mounted, and its real
  `/etc/cloud/cloud.cfg.d/90_dpkg.cfg` inspected directly: `NoCloud` is
  first in `datasource_list` by default. (The **Azure**-specific cloud
  image variant was checked too and found hard-locked to
  `datasource_list: [ Azure ]` only — it would silently ignore an offline
  seed disc entirely, which is exactly why the generic image is the one
  this bundle uses, not the Azure one.)
- The qcow2 → VHD conversion + resize-to-20GB pipeline: converted for real,
  then independently re-verified afterward by converting back to raw and
  mounting the root filesystem — partition table intact, cloud-init config
  unchanged, `growpart` confirmed enabled (expands the filesystem into the
  new space at first boot).
- `buildtools/mkcidata`'s ISO9660 output: built a real disc, mounted it
  with the actual Linux kernel's own `iso9660` driver (`mount -t iso9660`,
  not just a userspace library reading its own output), confirmed the
  `cidata` volume label and every file's exact contents.
- **The full cloud-init `user-data` provisioning script itself**, run
  standalone against the real Docker Engine `.deb` packages and the real
  k8s add-on tar, inside a fresh Ubuntu 22.04 environment with systemd as
  PID 1 (a temporary WSL2 distro was used purely as a stand-in for "a real
  Linux environment with a real kernel," since Hyper-V VM creation itself
  isn't available in the environment this was built in — see below; the
  script logic itself doesn't know or care whether it's running under
  WSL2, Hyper-V, or anything else). Confirmed working end to end: Docker
  Engine installed and became active, `pinger-setup k8s deploy` completed
  all 9 of its own steps, `/healthz` independently curled and confirmed
  200 with `database.ok: true`, and the container restart policy confirmed
  set afterward. **A real bug was found this way and fixed**: the ISO9660
  filename-mangling issue described above, which broke the `tar xf` step
  on the very first attempt.

**Not tested, and cannot be tested in the environment this was built in**:
actually creating a Hyper-V VM and watching `bootstrap-server2012.ps1`
provision and boot it. The Hyper-V PowerShell management module isn't
installed in that environment and enabling it needs real elevation that
wasn't available — the same class of constraint that also limited testing
of the WSL2-based bundle's Windows-features-enable chain. Specifically
unverified: `Install-WindowsFeature -Name Hyper-V` end-to-end including its
reboot/resume cycle, `New-VM -Generation 1` + `Add-VMDvdDrive` +
`Resize-VHD` on a plain `.vhd` (not `.vhdx`) file, KVP-based IP discovery
actually populating, and — most importantly — cloud-init's NoCloud
datasource actually detecting and reading the seed disc when it's attached
as a genuine Hyper-V synthetic DVD drive rather than a loop-mounted file
(the mechanism itself, filesystem-label-based detection, is standard and
well-documented, but this exact scenario wasn't run start-to-finish). Do a
real run on an actual Server 2012/2012 R2 box before relying on this for
production provisioning — the same caution
`docs/offline-installer-admin-bootstrap.md` already gives for its own
equivalent untested chain.
