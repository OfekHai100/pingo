//go:build windows

package hostnet

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// DetectDomainJoin queries the local machine's domain/workgroup membership.
// Both NetGetJoinInformation and NetApiBufferFree are already vendored as
// real Go functions in golang.org/x/sys/windows (not hand-rolled DLL calls,
// unlike gateway_windows.go's GetBestRoute).
func DetectDomainJoin() (JoinInfo, error) {
	var namePtr *uint16
	var bufType uint32
	if err := windows.NetGetJoinInformation(nil, &namePtr, &bufType); err != nil {
		return JoinInfo{}, err
	}
	// The API allocates *namePtr; it is our responsibility to free it,
	// regardless of bufType.
	defer windows.NetApiBufferFree((*byte)(unsafe.Pointer(namePtr)))

	if bufType != windows.NetSetupDomainName {
		return JoinInfo{Joined: false}, nil
	}
	return JoinInfo{Joined: true, DomainName: windows.UTF16PtrToString(namePtr)}, nil
}
