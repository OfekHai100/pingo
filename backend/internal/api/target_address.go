package api

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/url"
	"strings"
)

const maxTargetAddressLength = 2048

// normalizeTargetAddress turns a user-entered target into the IP literal the
// current database schema stores. It accepts an IP address, hostname/domain,
// or an absolute URL, resolving hostnames when necessary. URL paths and ports
// are intentionally not retained: probes operate on the resolved host.
func normalizeTargetAddress(raw string) (string, error) {
	return normalizeTargetAddressWithLookup(raw, net.LookupIP)
}

func normalizeTargetAddressWithLookup(raw string, lookupIP func(string) ([]net.IP, error)) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxTargetAddressLength {
		return "", fmt.Errorf("target address is empty or too long")
	}

	if ip := net.ParseIP(raw); ip != nil {
		return ip.String(), nil
	}

	host, err := targetHostname(raw)
	if err != nil {
		return "", err
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}

	ips, err := lookupIP(host)
	if err != nil || len(ips) == 0 {
		// The database currently stores INET values, so an unresolved hostname
		// cannot be retained verbatim. Map it to a deterministic TEST-NET
		// address instead. Probing that reserved address produces DOWN while
		// allowing imports and saves to complete without an error.
		return unresolvedTargetAddress(host), nil
	}
	// Prefer IPv4 because it is supported by every probe backend; retain IPv6
	// support when it is the only DNS result.
	for _, ip := range ips {
		if v4 := ip.To4(); v4 != nil {
			return v4.String(), nil
		}
	}
	return ips[0].String(), nil
}

func unresolvedTargetAddress(host string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(host))))
	// 192.0.2.0/24 is reserved for documentation and is not a real device
	// network. Keep .0 and .255 out of the generated range.
	return fmt.Sprintf("192.0.2.%d", 1+int(sum[0])%254)
}

func targetHostname(raw string) (string, error) {
	if strings.Contains(raw, "://") {
		u, err := url.ParseRequestURI(raw)
		if err != nil || u.Scheme == "" || u.Host == "" || u.Hostname() == "" {
			return "", fmt.Errorf("invalid target URL")
		}
		return u.Hostname(), nil
	}

	// A plain target must be only a hostname/domain. Paths, credentials, and
	// ports need a URL scheme so they cannot be mistaken for a hostname.
	if strings.ContainsAny(raw, "/\\?#@:") {
		return "", fmt.Errorf("invalid target hostname")
	}
	host := strings.TrimSuffix(raw, ".")
	if host == "" {
		return "", fmt.Errorf("invalid target hostname")
	}
	return host, nil
}
