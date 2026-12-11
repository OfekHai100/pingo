//go:build windows

package hostnet

import (
	"encoding/binary"
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modIphlpapiRoute = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetBestRoute = modIphlpapiRoute.NewProc("GetBestRoute")
)

// mibIPForwardRow mirrors the Win32 MIB_IPFORWARDROW struct (iprtrmib.h) — 14
// consecutive DWORD (uint32) fields in this documented order. Every field is
// 4 bytes, so there is no 32/64-bit alignment or padding ambiguity between
// this Go struct and the real C layout (unlike, say, MIB_IPFORWARD_ROW2,
// which mixes in pointer-sized/union members and would carry real
// mismarshaling risk). We only ever read ForwardNextHop; the rest exist
// purely so the buffer GetBestRoute writes into is the documented full size.
type mibIPForwardRow struct {
	ForwardDest      uint32
	ForwardMask      uint32
	ForwardPolicy    uint32
	ForwardNextHop   uint32
	ForwardIfIndex   uint32
	ForwardType      uint32
	ForwardProto     uint32
	ForwardAge       uint32
	ForwardNextHopAS uint32
	ForwardMetric1   uint32
	ForwardMetric2   uint32
	ForwardMetric3   uint32
	ForwardMetric4   uint32
	ForwardMetric5   uint32
}

// DetectGateway asks the OS routing table for the current default route's
// next hop — the same row `route print`'s "0.0.0.0 0.0.0.0" line reports.
// dwDestAddr=0 (0.0.0.0) is the documented way to ask GetBestRoute for the
// default route rather than the best route to a specific destination.
func DetectGateway() (net.IP, error) {
	var row mibIPForwardRow
	// unsafe.Pointer → uintptr conversion happens inline in the Call(...)
	// argument expression — see icmpnative_windows.go's icmpSendEchoRaw for
	// why this must not be hoisted into a local uintptr variable.
	r1, _, callErr := procGetBestRoute.Call(
		0, // dwDestAddr = 0.0.0.0 → default route
		0, // dwSourceAddr = unspecified
		uintptr(unsafe.Pointer(&row)),
	)
	if r1 != 0 { // NO_ERROR == 0; any other value is a Win32 error code
		return nil, fmt.Errorf("GetBestRoute failed: code %d (%v)", r1, callErr)
	}
	if row.ForwardNextHop == 0 {
		return nil, fmt.Errorf("GetBestRoute returned no default route")
	}

	ip := make(net.IP, 4)
	binary.LittleEndian.PutUint32(ip, row.ForwardNextHop)
	return ip, nil
}
