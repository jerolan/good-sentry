package portal

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestIngestClientAddress(t *testing.T) {
	proxy := LoginTransport{ProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.147.110.0/24")}}
	for _, tc := range []struct{ peer, forwarded, want string }{
		{"93.184.216.34:1234", "", "93.184.216.34"},
		{"[2606:2800:220:1:248:1893:25c8:1946]:1234", "", "2606:2800:220:1:248:1893:25c8:1946"},
		{"10.147.110.1:1234", "93.184.216.34", "93.184.216.34"},
		{"10.147.110.1:1234", "93.184.216.34, 10.147.110.3", "93.184.216.34"},
		{"10.147.110.1:1234", "192.168.1.5", ""},
		{"10.147.110.1:1234", "2001:db8::42", ""},
		{"10.147.110.1:1234", "unknown", ""},
		{"127.0.0.1:1234", "93.184.216.34", ""},
		{"[::1]:1234", "", ""},
		{"100.64.1.1:1234", "", ""},
	} {
		r := httptest.NewRequest("POST", "/api/1/envelope/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Forwarded-For", tc.forwarded)
		ip := proxy.ingestClientAddress(r)
		if tc.want == "" && !ip.IsValid() {
			continue
		}
		if ip.String() != tc.want {
			t.Errorf("peer %s forwarded %q: got %s, want %s", tc.peer, tc.forwarded, ip, tc.want)
		}
	}
}
