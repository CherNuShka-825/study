package dns

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/poller"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/timer"
	"golang.org/x/sys/unix"
)

const (
	dnsPort                 = 53
	dnsTimeout              = 5 * time.Second
	sendTimeout             = 5 * time.Second
	sendRetryDelay          = 100 * time.Millisecond
	recoveryDelay           = time.Second
	maxAttempts             = 3
	maxPending              = 1024
	maxDNSIDs               = 1 << 16
	dnsBufferSize           = 65535
	maxDNSResponsesPerEvent = 64
	maxDNSSendsPerEvent     = 64
)

type Callback func(ips [][4]byte, err error)

type pendingRequest struct {
	id       uint16
	domain   string
	data     []byte
	attempts int
	awaiting bool
	deadline time.Time
	retryAt  time.Time
	timer    *timer.Task
	callback Callback
}

type Resolver struct {
	eventHandler poller.Handler
	poller       *poller.Poller
	timers       *timer.Queue
	fd           int
	address      unix.SockaddrInet4
	nextID       uint16
	pending      map[uint16]*pendingRequest
	writable     map[uint16]struct{}
	buffer       [dnsBufferSize]byte
	recovery     *timer.Task
	closed       bool
}

func NewResolver(address string, p *poller.Poller, q *timer.Queue) (*Resolver, error) {
	addr, err := resolverAddress(address)
	if err != nil {
		return nil, err
	}
	r := &Resolver{poller: p, timers: q, fd: -1, address: addr, pending: make(map[uint16]*pendingRequest), writable: make(map[uint16]struct{})}
	r.eventHandler = r.onEvent
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func resolverAddress(value string) (unix.SockaddrInet4, error) {
	if value == "" {
		ip, err := readDNSServer()
		return unix.SockaddrInet4{Addr: ip, Port: dnsPort}, err
	}
	addr, err := netip.ParseAddrPort(value)
	if err != nil || !addr.Addr().Is4() || addr.Port() == 0 {
		return unix.SockaddrInet4{}, errors.New("invalid DNS resolver address: expected IPv4:port")
	}
	return unix.SockaddrInet4{Addr: addr.Addr().As4(), Port: int(addr.Port())}, nil
}

func readDNSServer() ([4]byte, error) {
	data, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return [4]byte{}, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		ip, err := netip.ParseAddr(fields[1])
		if err == nil && ip.Is4() {
			return ip.As4(), nil
		}
	}
	return [4]byte{}, errors.New("IPv4 DNS server not found")
}

func (r *Resolver) open() error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	if err := unix.Connect(fd, &r.address); err != nil {
		unix.Close(fd)
		return err
	}
	if err := r.poller.Watch(fd, unix.EPOLLIN, r.eventHandler); err != nil {
		unix.Close(fd)
		return err
	}
	r.fd = fd
	return nil
}

func (r *Resolver) Query(domain string, callback Callback) (func(), error) {
	if r.fd < 0 || r.closed {
		return nil, errors.New("DNS resolver unavailable")
	}
	if len(r.pending) >= maxPending {
		return nil, errors.New("too many DNS requests")
	}
	id := r.nextID
	for range maxDNSIDs {
		if _, ok := r.pending[id]; !ok {
			break
		}
		id++
	}
	if _, ok := r.pending[id]; ok {
		return nil, errors.New("no free DNS ID")
	}
	data, err := BuildQuery(id, domain)
	if err != nil {
		return nil, err
	}
	r.nextID = id + 1
	req := &pendingRequest{id: id, domain: canonicalName(domain), data: data, deadline: time.Now().Add(sendTimeout), callback: callback}
	r.pending[id] = req
	if err := r.send(req, false); err != nil {
		r.remove(req)
		return nil, err
	}
	return func() {
		if r.pending[id] == req {
			r.remove(req)
		}
	}, nil
}

func (r *Resolver) remove(req *pendingRequest) {
	req.timer.Cancel()
	req.timer = nil
	delete(r.pending, req.id)
	delete(r.writable, req.id)
	req.callback = nil
}

func (r *Resolver) complete(req *pendingRequest, ips [][4]byte, err error) {
	callback := req.callback
	r.remove(req)
	callback(ips, err)
}

func (r *Resolver) send(req *pendingRequest, fromWritable bool) error {
	delete(r.writable, req.id)
	req.retryAt = time.Time{}
	var n int
	var err error
	for range maxDNSSendsPerEvent {
		n, err = unix.Write(r.fd, req.data)
		if err != unix.EINTR {
			break
		}
	}
	now := time.Now()
	switch err {
	case nil:
		if n != len(req.data) {
			return errors.New("incomplete DNS datagram")
		}
		req.attempts++
		req.awaiting = true
		req.deadline = now.Add(dnsTimeout)
	case unix.EAGAIN:
		if fromWritable {
			req.retryAt = now.Add(sendRetryDelay)
		} else {
			r.writable[req.id] = struct{}{}
		}
	case unix.EINTR, unix.ENOBUFS, unix.ENOMEM, unix.ECONNREFUSED, unix.EHOSTUNREACH, unix.ENETUNREACH, unix.ETIMEDOUT, unix.ENETDOWN, unix.EHOSTDOWN:
		req.retryAt = now.Add(sendRetryDelay)
	default:
		return fmt.Errorf("DNS send: %w", err)
	}
	r.arm(req)
	return nil
}

func (r *Resolver) arm(req *pendingRequest) {
	req.timer.Cancel()
	deadline := req.deadline
	if !req.retryAt.IsZero() && req.retryAt.Before(deadline) {
		deadline = req.retryAt
	}
	req.timer = r.timers.At(deadline, func() { r.expire(req) })
}

func (r *Resolver) expire(req *pendingRequest) {
	now := time.Now()
	if !now.Before(req.deadline) {
		if !req.awaiting {
			r.complete(req, nil, errors.New("DNS send timed out"))
			return
		}
		if req.attempts >= maxAttempts {
			r.complete(req, nil, errors.New("DNS request timed out"))
			return
		}
		req.awaiting = false
		req.deadline = now.Add(sendTimeout)
	}
	if err := r.send(req, false); err != nil {
		r.complete(req, nil, err)
	}
}

func (r *Resolver) flush() {
	count := 0
	for id := range r.writable {
		if count >= maxDNSSendsPerEvent {
			return
		}
		count++
		req := r.pending[id]
		if !time.Now().Before(req.deadline) {
			r.complete(req, nil, errors.New("DNS send timed out"))
			continue
		}
		if err := r.send(req, true); err != nil {
			r.complete(req, nil, err)
		}
	}
}

func (r *Resolver) readResponses() error {
	for range maxDNSResponsesPerEvent {
		n, err := unix.Read(r.fd, r.buffer[:])
		switch err {
		case unix.EINTR:
			continue
		case unix.EAGAIN, unix.ECONNREFUSED, unix.EHOSTUNREACH, unix.ENETUNREACH, unix.ETIMEDOUT, unix.ENOBUFS, unix.ENOMEM, unix.ENETDOWN, unix.EHOSTDOWN:
			return nil
		}
		if err != nil {
			return err
		}
		if n < 2 {
			continue
		}
		id := binary.BigEndian.Uint16(r.buffer[:2])
		req := r.pending[id]
		if req == nil || req.attempts == 0 {
			continue
		}
		ips, err := ParseResponse(r.buffer[:n], id, req.domain)
		if errors.Is(err, ErrUnmatchedResponse) {
			continue
		}
		r.complete(req, ips, err)
	}
	return nil
}

func (r *Resolver) onEvent(events uint32) {
	if events&(unix.EPOLLIN|unix.EPOLLERR|unix.EPOLLHUP) != 0 {
		if err := r.readResponses(); err != nil {
			r.reset(err)
			return
		}
		if events&unix.EPOLLHUP != 0 {
			r.reset(unix.EIO)
			return
		}
	}
	if events&unix.EPOLLOUT != 0 {
		r.flush()
	}
}

func (r *Resolver) Refresh() {
	if r.fd < 0 {
		return
	}
	mask := uint32(unix.EPOLLIN)
	if len(r.writable) > 0 {
		mask |= unix.EPOLLOUT
	}
	if err := r.poller.Watch(r.fd, mask, r.eventHandler); err != nil {
		r.reset(err)
	}
}

func (r *Resolver) reset(err error) {
	r.poller.CloseFD(r.fd)
	r.fd = -1
	for _, req := range r.pending {
		r.complete(req, nil, err)
	}
	r.recovery.Cancel()
	r.recovery = r.timers.After(recoveryDelay, r.reopen)
}

func (r *Resolver) reopen() {
	if r.closed {
		return
	}
	if err := r.open(); err != nil {
		r.recovery = r.timers.After(recoveryDelay, r.reopen)
	} else {
		r.recovery = nil
	}
}

func (r *Resolver) Close() {
	r.closed = true
	r.recovery.Cancel()
	r.poller.CloseFD(r.fd)
	r.fd = -1
	for _, req := range r.pending {
		r.remove(req)
	}
}
