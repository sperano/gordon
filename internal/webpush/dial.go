package webpush

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// ErrNotPublic is a push endpoint whose name resolved to an address that
// is not on the public internet: Validate refuses IP literals, but a name
// can still point at the cluster or the host.
var ErrNotPublic = errors.New("web push: the endpoint's address is not public")

// sharedAddressSpace is RFC 6598's carrier-grade NAT range, which
// netip.Addr.IsPrivate does not count; clusters use it too.
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// NewClient is the push services' HTTP client: requests bounded by
// timeout, connections made only to public addresses, and no proxy (the
// worker reaches the push services directly).
func NewClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout, Control: publicOnly}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dialer.DialContext
	return &http.Client{Timeout: timeout, Transport: transport}
}

// publicOnly is a net.Dialer's Control: it refuses a connection to an
// address that is not public, after the name was resolved.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrNotPublic
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !public(ip) {
		return ErrNotPublic
	}
	return nil
}

// public reports an address on the public internet: global unicast (no
// loopback, link-local, multicast or unspecified address) and neither
// private nor shared.
func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedAddressSpace.Contains(ip)
}
