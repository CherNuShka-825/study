// Package reliability stores bounded per-endpoint UDP delivery state.
package reliability

import (
	"fmt"
	"net/netip"
	"time"
)

const (
	WindowSize     int64 = 1024
	MaxPending           = 64
	MaxPeers             = 128
	ControlReserve       = 4
	RetryInterval        = 100 * time.Millisecond
	PingInterval         = 100 * time.Millisecond
	Timeout              = time.Second
)

var (
	ErrOutsideWindow   = fmt.Errorf("message outside send window (%d sequence numbers)", WindowSize)
	ErrPendingCapacity = fmt.Errorf("pending capacity reached (maximum %d messages per endpoint)", MaxPending)
)

type Key struct {
	Game     string
	Endpoint netip.AddrPort
}
