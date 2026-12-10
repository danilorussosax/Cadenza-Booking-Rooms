package checkin

import (
	"net/netip"
	"strings"
)

// NormalizeIP è normalizeIP di lib/network.js: un IPv4 mappato in IPv6
// (::ffff:1.2.3.4) torna IPv4, un IPv6 va in forma compatta; un valore non
// interpretabile resta com'è; "" resta "" (null nella 1.x).
func NormalizeIP(ip string) string {
	if ip == "" {
		return ""
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	return a.Unmap().String()
}

// IPInCIDRList è isIpInCidrList: vero se ip cade in almeno uno dei CIDR. Un
// IPv4 mappato in IPv6 si confronta come IPv4; i CIDR malformati e quelli di
// un'altra famiglia sono saltati; lista vuota o IP non valido → falso.
func IPInCIDRList(ip string, cidrs []string) bool {
	if ip == "" || len(cidrs) == 0 {
		return false
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap().WithZone("")
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(strings.TrimSpace(c))
		if err != nil {
			continue
		}
		if p.Addr().Is4() != a.Is4() {
			continue
		}
		if p.Contains(a) {
			return true
		}
	}
	return false
}
