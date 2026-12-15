package portal

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"strings"
)

func (transport LoginTransport) trustsProxy(ip netip.Addr) bool {
	for _, network := range transport.ProxyCIDRs {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// Walk back only through configured proxies. A private or malformed hop
// is not a reason to keep looking for a public address further upstream.
func (transport LoginTransport) ingestClientAddress(r *http.Request) netip.Addr {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	ip := peer.Addr().Unmap()
	if transport.trustsProxy(ip) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(hops) - 1; i >= 0 && transport.trustsProxy(ip); i-- {
			hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil {
				return netip.Addr{}
			}
			ip = hop.Unmap()
		}
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || transport.trustsProxy(ip) {
		return netip.Addr{}
	}
	for _, network := range nonPublicEventNetworks {
		if network.Contains(ip) {
			return netip.Addr{}
		}
	}
	return ip
}

var nonPublicEventNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("3fff::/20"),
}

func (item *event) applyClientAddress(anonymize bool) {
	ip := item.clientAddress
	if !ip.IsValid() {
		return
	}
	if anonymize {
		bits := 64
		if ip.Is4() {
			bits = 24
		}
		ip = netip.PrefixFrom(ip, bits).Masked().Addr()
	}
	if item.Details == nil {
		item.Details = &eventDetails{}
	}
	if item.Details.User == nil {
		item.Details.User = make(map[string]json.RawMessage)
	}
	item.Details.User["ip_address"], _ = json.Marshal(ip.String())
}
