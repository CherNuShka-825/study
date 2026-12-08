// Package network owns the two IPv4 UDP sockets used by the application.
package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/limits"
)

const (
	GroupIP           = "239.192.0.4"
	Port              = 9193
	CourseHost        = "snakes.ippolitov.me"
	MaxPacket         = limits.MaxDatagram
	QueueSize         = 256
	ErrorQueueSize    = 32
	WriteTimeout      = 10 * time.Millisecond
	ReadRetryInterval = 100 * time.Millisecond
	MulticastTTL      = 1
)

var ErrNoMulticast = errors.New("no usable IPv4 multicast interfaces")

type Packet struct {
	Data      []byte
	From      netip.AddrPort
	Multicast bool
	LocalPort uint16
}

type UDP struct {
	ctx             context.Context
	cancel          context.CancelFunc
	mu              sync.Mutex
	game, multicast *net.UDPConn
	packets         chan Packet
	errors          chan error
	interfaces      []net.Interface
	wg              sync.WaitGroup
	closeOnce       sync.Once
	closeErr        error
}

func Open(ctx context.Context) (*UDP, error) {
	ctx, cancel := context.WithCancel(ctx)
	u := &UDP{
		ctx: ctx, cancel: cancel,
		packets: make(chan Packet, QueueSize),
		errors:  make(chan error, ErrorQueueSize),
	}
	if err := u.Reset(); err != nil {
		cancel()
		return nil, err
	}

	u.report(u.openMulticast())
	u.wg.Go(u.readGame)
	u.wg.Go(u.readMulticast)
	return u, nil
}

func (u *UDP) report(err error) {
	if err == nil || u.ctx.Err() != nil {
		return
	}

	select {
	case u.errors <- err:
	default:
	}
}

func (u *UDP) Reset() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if err := u.ctx.Err(); err != nil {
		return err
	}

	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
	if err != nil {
		return fmt.Errorf("open game UDP socket: %w", err)
	}
	old := u.game
	u.game = c
	if old != nil {
		if err := old.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			u.report(fmt.Errorf("close previous game socket: %w", err))
		}
	}
	return nil
}

func multicastInterfaces() ([]net.Interface, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	var result []net.Interface
	var errs error
	for _, iface := range ifs {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagRunning == 0 || iface.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("addresses on %s: %w", iface.Name, err))
			continue
		}
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err != nil {
				continue
			}
			if ip.To4() != nil {
				result = append(result, iface)
				break
			}
		}
	}
	if len(result) == 0 {
		errs = errors.Join(errs, ErrNoMulticast)
	}
	return result, errs
}

func reuseAddress(_, _ string, c syscall.RawConn) error {
	var sockErr error
	err := c.Control(func(fd uintptr) {
		sockErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
	})
	return errors.Join(err, sockErr)
}

func (u *UDP) openMulticast() error {
	interfaces, errs := multicastInterfaces()
	u.interfaces = interfaces
	lc := net.ListenConfig{Control: reuseAddress}
	pc, err := lc.ListenPacket(u.ctx, "udp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(Port)))
	if err != nil {
		return errors.Join(errs, fmt.Errorf("open multicast socket: %w", err))
	}
	u.multicast = pc.(*net.UDPConn)
	p := ipv4.NewPacketConn(pc)
	group := &net.UDPAddr{IP: net.ParseIP(GroupIP)}
	for _, iface := range u.interfaces {
		if err := p.JoinGroup(&iface, group); err != nil {
			errs = errors.Join(errs, fmt.Errorf("join multicast on %s: %w", iface.Name, err))
		}
	}
	return errs
}

func (u *UDP) Packets() <-chan Packet { return u.packets }

func (u *UDP) Errors() <-chan error { return u.errors }

func (u *UDP) Local() netip.AddrPort {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.game == nil {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(u.game.LocalAddr().(*net.UDPAddr).Port))
}

func write(c *net.UDPConn, b []byte, to netip.AddrPort) error {
	if c == nil {
		return net.ErrClosed
	}
	if err := c.SetWriteDeadline(time.Now().Add(WriteTimeout)); err != nil {
		return fmt.Errorf("set UDP write deadline: %w", err)
	}
	n, err := c.WriteToUDPAddrPort(b, to)
	if err != nil {
		return err
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return nil
}

func (u *UDP) Send(b []byte, to netip.AddrPort) error {
	if err := limits.ValidateDatagram(len(b)); err != nil {
		return err
	}
	if !limits.ValidEndpoint(to) {
		return fmt.Errorf("invalid IPv4 endpoint: %s (port must be %d..%d)", to, limits.MinUDPPort, limits.MaxUDPPort)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if err := write(u.game, b, to); err != nil {
		return fmt.Errorf("send UDP to %s: %w", to, err)
	}
	return nil
}

func (u *UDP) Announce(b []byte) error {
	if err := limits.ValidateDatagram(len(b)); err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.game == nil {
		return net.ErrClosed
	}
	if len(u.interfaces) == 0 {
		return ErrNoMulticast
	}
	p := ipv4.NewPacketConn(u.game)
	if err := p.SetMulticastLoopback(true); err != nil {
		return fmt.Errorf("enable multicast loopback: %w", err)
	}
	if err := p.SetMulticastTTL(MulticastTTL); err != nil {
		return fmt.Errorf("set multicast TTL: %w", err)
	}
	var errs error
	for _, iface := range u.interfaces {
		if err := p.SetMulticastInterface(&iface); err != nil {
			errs = errors.Join(errs, fmt.Errorf("select multicast interface %s: %w", iface.Name, err))
			continue
		}
		if err := write(u.game, b, netip.AddrPortFrom(netip.MustParseAddr(GroupIP), Port)); err != nil {
			errs = errors.Join(errs, fmt.Errorf("announce on %s: %w", iface.Name, err))
		}
	}
	return errs
}

func (u *UDP) read(c *net.UDPConn, multi bool) error {
	var b [MaxPacket + 1]byte
	for {
		n, src, err := c.ReadFromUDPAddrPort(b[:])
		if err != nil {
			return err
		}
		if n < limits.MinDatagram || n > MaxPacket {
			continue
		}
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		pkt := Packet{Data: slices.Clone(b[:n]), From: src, Multicast: multi}
		if !multi {
			pkt.LocalPort = uint16(c.LocalAddr().(*net.UDPAddr).Port)
		}
		select {
		case <-u.ctx.Done():
			return u.ctx.Err()
		case u.packets <- pkt:
		default:
		}
	}
}

func (u *UDP) waitRetry() bool {
	t := time.NewTimer(ReadRetryInterval)
	defer t.Stop()
	select {
	case <-u.ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (u *UDP) readGame() {
	for u.ctx.Err() == nil {
		u.mu.Lock()
		c := u.game
		u.mu.Unlock()
		if c == nil {
			return
		}
		err := u.read(c, false)
		if u.ctx.Err() != nil {
			return
		}
		u.mu.Lock()
		same := c == u.game
		u.mu.Unlock()
		if !same {
			continue
		}
		u.report(fmt.Errorf("read game UDP socket: %w", err))

		if !u.waitRetry() {
			return
		}
	}
}

func (u *UDP) readMulticast() {
	if u.multicast == nil {
		return
	}
	for u.ctx.Err() == nil {
		err := u.read(u.multicast, true)
		if u.ctx.Err() != nil {
			return
		}
		u.report(fmt.Errorf("read multicast socket: %w", err))
		if errors.Is(err, net.ErrClosed) || !u.waitRetry() {
			return
		}
	}
}

func (u *UDP) Close() error {
	u.closeOnce.Do(func() {
		u.cancel()
		u.mu.Lock()
		if u.game != nil {
			u.closeErr = errors.Join(u.closeErr, u.game.Close())
		}
		if u.multicast != nil {
			u.closeErr = errors.Join(u.closeErr, u.multicast.Close())
		}
		u.mu.Unlock()
		u.wg.Wait()
		close(u.packets)
		close(u.errors)
	})
	return u.closeErr
}

func Resolve(ctx context.Context) (netip.AddrPort, error) {
	resolver := net.Resolver{PreferGo: true}
	ips, err := resolver.LookupNetIP(ctx, "ip4", CourseHost)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("resolve %s: %w", CourseHost, err)
	}
	for _, ip := range ips {
		if ip.Is4() {
			return netip.AddrPortFrom(ip, Port), nil
		}
	}
	return netip.AddrPort{}, fmt.Errorf("no IPv4 address for %s", CourseHost)
}

func (u *UDP) OwnsEndpoint(ep netip.AddrPort) bool {
	if !ep.IsValid() || ep.Port() != u.Local().Port() {
		return false
	}
	if ep.Addr().IsLoopback() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		u.report(fmt.Errorf("list local addresses: %w", err))
		return false
	}
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err == nil && p.Addr().Unmap() == ep.Addr() {
			return true
		}
	}
	return false
}
