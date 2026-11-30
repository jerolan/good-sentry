package portal

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
)

func TestSignInTransport(t *testing.T) {
	https := url.URL{Scheme: "https", Host: "portal.example.test"}
	local := url.URL{Scheme: "http", Host: "127.0.0.1:8080"}
	proxyNetworks := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	cases := []struct {
		name, peer string
		publicURL  url.URL
		transport  LoginTransport
		forwarded  bool
		edge       bool
		allowed    bool
	}{
		{name: "public HTTP without a trusted proxy", peer: "192.0.2.1:4321", publicURL: https, forwarded: true},
		{name: "HTTPS through a configured proxy", peer: "192.0.2.1:4321", publicURL: https,
			transport: LoginTransport{ProxyCIDRs: proxyNetworks}, forwarded: true, allowed: true},
		{name: "Railway edge HTTPS", peer: "[fd00::1]:4321", publicURL: https,
			transport: LoginTransport{RailwayEdge: true}, forwarded: true, edge: true, allowed: true},
		{name: "Railway service without edge proof", peer: "[fd00::2]:4321", publicURL: https,
			transport: LoginTransport{RailwayEdge: true}, forwarded: true},
		{name: "loopback HTTP", peer: "127.0.0.1:4321", publicURL: local, allowed: true},
		{name: "HTTP at loopback hostname from another peer", peer: "192.0.2.1:4321", publicURL: local},
		{name: "HTTP at a loopback hostname through a trusted network", peer: "192.0.2.1:4321", publicURL: local,
			transport: LoginTransport{ProxyCIDRs: proxyNetworks}, allowed: true},
	}
	for _, check := range cases {
		t.Run(check.name, func(t *testing.T) {
			p := portal{publicURL: check.publicURL, loginTransport: check.transport}
			request := httptest.NewRequest(http.MethodGet, "http://"+check.publicURL.Host+"/login", nil)
			request.RemoteAddr = check.peer
			if check.forwarded {
				request.Header.Set("X-Forwarded-Proto", "https")
			}
			if check.edge {
				request.Header.Set("X-Railway-Edge", "test")
			}
			if actual := p.loginTransportAllowed(request); actual != check.allowed {
				t.Fatalf("sign-in transport allowed = %t, want %t", actual, check.allowed)
			}
		})
	}
}
