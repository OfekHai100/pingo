//go:build linux

package main

import "os"

// isRoot reports whether this process is running as root. minikube's docker
// driver refuses to run as root without --force (confirmed by reproduction:
// "DRV_AS_ROOT: The docker driver should not be used with root privileges"),
// which matters here because Part H explicitly allows "Docker Engine
// (Linux, root or docker group)" as a valid k8s-mode gating condition --
// root is a supported, expected case, not a misconfiguration to reject.
func isRoot() bool {
	return os.Geteuid() == 0
}
