package hostnet

import (
	"fmt"
	"net"
	"strings"
)

// ResolveDomainController resolves the AD "any domain controller" SRV record
// for domain and returns one live DC's IP address. The SRV name is
// "dc._msdcs.<domain>" (service=ldap, proto=tcp), NOT "_msdcs.<domain>" —
// the latter omits the "dc." label and would resolve to a different,
// unrelated record.
//
// This only resolves an address to monitor — it does not itself decide
// reachability. The resolved IP is fed through the exact same Prober +
// TargetState pipeline every other monitored device uses (see
// Monitor.probeSynthetic), not a one-off dial here, so DC reachability gets
// the same sliding-window hysteresis and hard-DOWN detection as any device.
func ResolveDomainController(domainName string) (net.IP, error) {
	if domainName == "" {
		return nil, fmt.Errorf("hostnet: empty domain name")
	}
	_, srvs, err := net.LookupSRV("ldap", "tcp", "dc._msdcs."+domainName)
	if err != nil || len(srvs) == 0 {
		return nil, fmt.Errorf("hostnet: no DC SRV records for domain %q: %w", domainName, err)
	}

	host := strings.TrimSuffix(srvs[0].Target, ".")
	ips, err := net.LookupHost(host)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("hostnet: could not resolve DC host %q: %w", host, err)
	}
	ip := net.ParseIP(ips[0])
	if ip == nil {
		return nil, fmt.Errorf("hostnet: DC host %q resolved to invalid address %q", host, ips[0])
	}
	return ip, nil
}
