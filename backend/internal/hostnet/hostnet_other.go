//go:build !windows

package hostnet

import (
	"errors"
	"net"
)

// ErrUnsupported is returned by DetectGateway/DetectDomainJoin on non-Windows
// builds (the Docker/Kubernetes deployment target) — the OS APIs this
// package relies on are Windows-only. StartMonitor treats this as "feature
// inactive" rather than a fatal error, so those deployment targets still
// build and run with the monitor simply never ticking.
var ErrUnsupported = errors.New("hostnet: unsupported on this OS")

func DetectGateway() (net.IP, error) {
	return nil, ErrUnsupported
}

func DetectDomainJoin() (JoinInfo, error) {
	return JoinInfo{}, ErrUnsupported
}
