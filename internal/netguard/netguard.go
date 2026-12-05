package netguard

import (
	"context"
	"errors"
	"net"
	"syscall"
)

var ErrNonPublic = errors.New("target resolves to a non-public address")

// Public says whether ip is reachable on the public Internet: never loopback, private, link-local, multicast,
// unspecified, shared address space (100.64.0.0/10), 0.0.0.0/8 or the reserved 240.0.0.0/4.
func Public(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil && (ip4[0] == 100 && ip4[1]&0xc0 == 64 || ip4[0] == 0 || ip4[0] >= 240) {
		return false
	}
	return true
}

// PublicOnly is a net.Dialer Control that refuses any connection to a non-public address, whatever DNS said.
func PublicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if !Public(net.ParseIP(host)) {
		return ErrNonPublic
	}
	return nil
}

// CheckHost resolves host and fails if any of its addresses is not public. It guards requests that leave through an
// outbound proxy, where the dialer only sees the proxy.
func CheckHost(ctx context.Context, host string) error {
	if ip := net.ParseIP(host); ip != nil {
		if !Public(ip) {
			return ErrNonPublic
		}
		return nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return err
	}
	for _, a := range addrs {
		if !Public(a.IP) {
			return ErrNonPublic
		}
	}
	return nil
}
