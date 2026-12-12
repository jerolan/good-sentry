package portal

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	activeHTTPMaxBody       = 2_000_000
	activeHTTPMaxRedirects  = 8
	activeHTTPDefaultWindow = 20 * time.Second

	probeUnknownReason = 0
	probeTimeoutReason = 1
	probeStatusReason  = 2
	probeBodyReason    = 3
	probeTLSReason     = 4
	probeNetworkReason = 5
)

var blockedUptimeNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalUptimeIPv6 = netip.MustParsePrefix("2000::/3")
var errUptimeDestination = errors.New("invalid HTTP uptime destination")

type activeHTTPProbe struct {
	client   *http.Client
	loopback string
}

type activeHTTPOutcome struct {
	up       bool
	reason   *int16
	duration *int32
}

func newActiveHTTPProbe(loopbackOrigin string) (activeHTTPProbe, error) {
	var probe activeHTTPProbe
	if loopbackOrigin != "" {
		origin, err := url.Parse(loopbackOrigin)
		if err != nil || !validHTTPProbeURL(origin) || origin.Scheme != "http" ||
			origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || origin.Port() == "" {
			return activeHTTPProbe{}, errUptimeDestination
		}
		ip, err := netip.ParseAddr(origin.Hostname())
		if err != nil || ip.Zone() != "" || !ip.IsLoopback() {
			return activeHTTPProbe{}, errUptimeDestination
		}
		probe.loopback = net.JoinHostPort(ip.String(), origin.Port())
	}

	transport := &http.Transport{
		DialContext:            probe.dial,
		ForceAttemptHTTP2:      true,
		DisableKeepAlives:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		MaxResponseHeaderBytes: 1 << 20,
	}
	probe.client = &http.Client{
		Transport: transport,
		CheckRedirect: func(request *http.Request, previous []*http.Request) error {
			request.Header.Del("Referer")
			if len(previous) > activeHTTPMaxRedirects || !validHTTPProbeURL(request.URL) {
				return errUptimeDestination
			}
			// The explicit loopback HTTP fixture does not authorize a different
			// destination or a redirect from a monitor that started outside it.
			if activeHTTPAuthority(request.URL) == probe.loopback &&
				(request.URL.Scheme != "http" || previous[0].URL.Scheme != "http" ||
					activeHTTPAuthority(previous[0].URL) != probe.loopback) {
				return errUptimeDestination
			}
			return nil
		},
	}
	return probe, nil
}

func validHTTPProbeURL(target *url.URL) bool {
	if target == nil || target.Hostname() == "" || target.User != nil ||
		(target.Scheme != "http" && target.Scheme != "https") || target.Opaque != "" {
		return false
	}
	if port := target.Port(); port != "" {
		value, err := strconv.ParseUint(port, 10, 16)
		return err == nil && value > 0
	}
	return true
}

func activeHTTPAuthority(target *url.URL) string {
	port := target.Port()
	if port == "" {
		port = "80"
		if target.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(target.Hostname(), port)
}

func publicUptimeIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || (ip.Is6() && !globalUptimeIPv6.Contains(ip)) {
		return false
	}
	for _, blocked := range blockedUptimeNetworks {
		if blocked.Contains(ip) {
			return false
		}
	}
	return true
}

func normalizeTCPPortTarget(target string) (string, error) {
	authority := strings.TrimPrefix(target, "http://")
	uri, err := url.Parse("http://" + authority)
	if err != nil || !validHTTPProbeURL(uri) || uri.Host != authority || uri.Port() == "" ||
		strings.Contains(uri.Hostname(), ":") {
		return "", errUptimeDestination
	}
	return uri.Host, nil
}

func (p *portal) validateUptimeMonitorTarget(ctx context.Context, kind, target string) error {
	var probe activeHTTPProbe
	if p.activeHTTP != nil {
		probe = p.activeHTTP.probe
	}
	if kind == tcpPortMonitorType {
		host, _, err := net.SplitHostPort(target)
		if err != nil {
			return errUptimeDestination
		}
		if target == probe.loopback {
			return nil
		}
		return validatePublicTargetHost(ctx, host)
	}
	return probe.validateMonitorDestination(ctx, target)
}

func (p activeHTTPProbe) validateMonitorDestination(ctx context.Context, target string) error {
	uri, err := url.Parse(target)
	if err != nil || !validHTTPProbeURL(uri) {
		return errors.New("Invalid Url")
	}
	if uri.Scheme == "http" && activeHTTPAuthority(uri) == p.loopback {
		return nil
	}
	return validatePublicTargetHost(ctx, uri.Hostname())
}

func validatePublicTargetHost(ctx context.Context, host string) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicUptimeIP(ip) {
			return errors.New("URLs targeting private/internal IPs are not allowed")
		}
		return nil
	}

	lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addresses, err := net.DefaultResolver.LookupNetIP(lookup, "ip", host)
	if err != nil {
		// A temporarily unresolvable site can still be configured. The
		// worker validates the actual connect address on every request.
		return nil
	}
	for _, address := range addresses {
		if !publicUptimeIP(address) {
			return errors.New("URLs targeting private/internal IPs are not allowed")
		}
	}
	return nil
}

func (p activeHTTPProbe) dial(ctx context.Context, network, address string) (net.Conn, error) {
	if address == p.loopback {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}
	return dialPublicHTTPDestination(ctx, network, address)
}

func dialPublicHTTPDestination(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, errUptimeDestination
	}
	dialer := &net.Dialer{}

	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	var connectionError error = errUptimeDestination
	for _, ip := range ips {
		if !publicUptimeIP(ip) {
			continue
		}
		// Dial the validated address so a second lookup cannot change the peer.
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		connectionError = err
	}
	return nil, connectionError
}

func (p activeHTTPProbe) fetch(ctx context.Context, monitor activeHTTPMonitor) activeHTTPOutcome {
	budget := activeHTTPDefaultWindow
	if monitor.timeout != nil {
		budget = time.Duration(*monitor.timeout) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	if monitor.kind == tcpPortMonitorType {
		return p.checkTCPPort(ctx, monitor.target)
	}

	method := http.MethodGet
	switch monitor.kind {
	case "Ping":
		method = http.MethodHead
	case "POST":
		method = http.MethodPost
	}
	request, err := http.NewRequestWithContext(ctx, method, monitor.target, nil)
	if err != nil || !validHTTPProbeURL(request.URL) ||
		(activeHTTPAuthority(request.URL) == p.loopback && request.URL.Scheme != "http") {
		return failedActiveHTTPProbe(errUptimeDestination)
	}

	start := time.Now()
	response, err := p.client.Do(request)
	if err != nil {
		return failedActiveHTTPProbe(err)
	}
	defer response.Body.Close()

	// Ping establishes HTTP reachability even when the peer sends an error status.
	outcome := activeHTTPOutcome{
		up: monitor.kind == "Ping" || (monitor.expectedStatus != nil && response.StatusCode == int(*monitor.expectedStatus)),
	}
	var reason int16
	if !outcome.up {
		reason = probeStatusReason
	} else if monitor.kind != "Ping" && monitor.expectedBody != "" {
		body, err := io.ReadAll(io.LimitReader(response.Body, activeHTTPMaxBody))
		if err != nil {
			return failedActiveHTTPProbe(err)
		}
		outcome.up = bytes.Contains(body, []byte(monitor.expectedBody))
		if !outcome.up {
			reason = probeBodyReason
		}
	}
	if !outcome.up {
		outcome.reason = &reason
	}
	duration := int32(time.Since(start).Milliseconds())
	outcome.duration = &duration
	return outcome
}

func (p activeHTTPProbe) checkTCPPort(ctx context.Context, target string) activeHTTPOutcome {
	authority, err := normalizeTCPPortTarget(target)
	if err != nil {
		return failedActiveHTTPProbe(err)
	}
	start := time.Now()
	conn, err := p.dial(ctx, "tcp", authority)
	if err != nil {
		outcome := failedActiveHTTPProbe(err)
		if *outcome.reason == probeNetworkReason && !errors.Is(err, errUptimeDestination) {
			reason := int16(probeUnknownReason)
			outcome.reason = &reason
		}
		return outcome
	}
	_ = conn.Close()
	duration := int32(time.Since(start).Milliseconds())
	return activeHTTPOutcome{up: true, duration: &duration}
}

func failedActiveHTTPProbe(err error) activeHTTPOutcome {
	reason := int16(probeNetworkReason)
	var networkError net.Error
	var certificateError *tls.CertificateVerificationError
	var protocolError tls.RecordHeaderError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError) && networkError.Timeout():
		reason = probeTimeoutReason
	case errors.As(err, &certificateError), errors.As(err, &protocolError):
		reason = probeTLSReason
	}
	return activeHTTPOutcome{reason: &reason}
}
