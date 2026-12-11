//go:build !windows && !linux

package ping

// On platforms that are neither Windows (icmpprobe_windows.go) nor Linux
// (icmpprobe_linux.go), fall back to TCP probe. handleCap/nativeEnabled are
// native-ICMP-only concerns (handle/socket pool sizing, kill switch) and are
// accepted-but-ignored here to keep the factory signature identical across
// platforms.
func NewICMPProbe(handleCap int, nativeEnabled bool) Prober {
	return &TCPProbe{}
}
