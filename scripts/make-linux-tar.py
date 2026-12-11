#!/usr/bin/env python3
"""Build the Linux k8s-addon tar with correct Unix executable permissions.

build-k8s-addon.ps1 assembles the Linux add-on tree on a Windows build
machine (Copy-Item from an NTFS filesystem), which has no concept of a Unix
executable bit at all -- Windows' own bsdtar (tar.exe) then has no permission
information to preserve and writes every entry with a plain, non-executable
mode. That silently produces an unusable Linux bundle: `minikube`/`kubectl`
land as mode 644, and `fork/exec ... permission denied` on first run (found
by actually deploying this bundle end-to-end, not by inspection).

Usage: make-linux-tar.py <source-dir> <output-tar>
"""
import os
import sys
import tarfile

EXECUTABLE_NAMES = {"minikube", "kubectl"}


def set_mode(tarinfo: tarfile.TarInfo) -> tarfile.TarInfo:
    if tarinfo.isdir():
        tarinfo.mode = 0o755
    elif os.path.basename(tarinfo.name) in EXECUTABLE_NAMES:
        tarinfo.mode = 0o755
    else:
        tarinfo.mode = 0o644
    return tarinfo


def main() -> None:
    src_dir, out_tar = sys.argv[1], sys.argv[2]
    with tarfile.open(out_tar, "w") as tar:
        for name in sorted(os.listdir(src_dir)):
            tar.add(os.path.join(src_dir, name), arcname=name, filter=set_mode)


if __name__ == "__main__":
    main()
