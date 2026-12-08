// Package limits defines shared transport and wire-format limits.
package limits

import (
	"fmt"
	"math"
	"net/netip"
)

const (
	MinDatagram = 1
	MaxDatagram = 1200
	MinUDPPort  = 1
	MaxUDPPort  = math.MaxUint16
)

func ValidateDatagram(size int) error {
	if size < MinDatagram || size > MaxDatagram {
		return fmt.Errorf("invalid UDP datagram size: got %d bytes, expected %d..%d", size, MinDatagram, MaxDatagram)
	}
	return nil
}

func ValidEndpoint(ep netip.AddrPort) bool {
	return ep.IsValid() && ep.Addr().Is4() && ep.Port() >= MinUDPPort
}
