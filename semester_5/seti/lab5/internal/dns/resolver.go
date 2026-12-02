package dns

import (
	"container/heap"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	dnsPort                 = 53
	dnsTimeout              = 5 * time.Second
	sendTimeout             = 5 * time.Second
	sendRetryDelay          = 100 * time.Millisecond
	maxAttempts             = 3
	maxPending              = 1024
	maxDNSIDs               = 1 << 16
	dnsBufferSize           = 65535
	maxDNSResponsesPerEvent = 64
	maxDNSSendsPerEvent     = 64
)

type pendingRequest struct {
	id         uint16
	clientFD   int
	domain     string
	data       []byte
	attempts   int
	deadline   time.Time
	retryAt    time.Time
	awaiting   bool
	timerIndex int
}

type Result struct {
	ClientFD int
	IP       [4]byte
	Err      error
}

type Resolver struct {
	fd       int
	address  unix.SockaddrInet4
	nextID   uint16
	pending  map[uint16]*pendingRequest
	byClient map[int]uint16
	writable map[uint16]struct{}
	buffer   [dnsBufferSize]byte
	timers   requestTimers
}

func NewResolver(dnsAddress string) (*Resolver, error) {
	var address unix.SockaddrInet4

	if dnsAddress == "" {
		ip, err := readDNSServer()
		if err != nil {
			return nil, err
		}

		address.Addr = ip
		address.Port = dnsPort
	} else {
		addr, err := netip.ParseAddrPort(dnsAddress)

		if err != nil || !addr.Addr().Is4() || addr.Port() == 0 {
			return nil, errors.New("invalid DNS resolver address: expected IPv4:port")
		}

		address.Addr = addr.Addr().As4()
		address.Port = int(addr.Port())
	}

	r := &Resolver{
		fd:       -1,
		address:  address,
		pending:  make(map[uint16]*pendingRequest),
		byClient: make(map[int]uint16),
		writable: make(map[uint16]struct{}),
	}

	if err := r.Open(); err != nil {
		return nil, err
	}

	return r, nil
}

func (r *Resolver) Open() error {
	fd, err := unix.Socket(
		unix.AF_INET,
		unix.SOCK_DGRAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC,
		0,
	)
	if err != nil {
		return err
	}

	if err := unix.Connect(fd, &r.address); err != nil {
		unix.Close(fd)
		return err
	}

	r.fd = fd

	return nil
}

func (r *Resolver) FailAll(err error) []Result {
	var results []Result

	for id := range r.pending {
		results = append(results, r.complete(id, [4]byte{}, err))
	}

	return results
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

func (r *Resolver) FD() int {
	return r.fd
}

func (r *Resolver) WantsWrite() bool {
	return len(r.writable) > 0
}

func (r *Resolver) Query(clientFD int, domain string) error {
	if r.fd < 0 {
		return errors.New("DNS resolver unavailable")
	}
	if len(r.pending) >= maxPending {
		return errors.New("too many DNS requests")
	}

	if _, exists := r.byClient[clientFD]; exists {
		return errors.New("DNS request already pending")
	}

	id := r.nextID

	for range maxDNSIDs {
		if _, exists := r.pending[id]; !exists {
			break
		}

		id++
	}

	if _, exists := r.pending[id]; exists {
		return errors.New("no free DNS ID")
	}

	data, err := BuildQuery(id, domain)
	if err != nil {
		return err
	}

	r.nextID = id + 1

	request := &pendingRequest{
		id:         id,
		clientFD:   clientFD,
		domain:     canonicalName(domain),
		data:       data,
		deadline:   time.Now().Add(sendTimeout),
		timerIndex: -1,
	}

	r.pending[id] = request
	r.byClient[clientFD] = id

	heap.Push(&r.timers, request)

	if err := r.sendRequest(id, request, false); err != nil {
		r.remove(id)
		return err
	}

	return nil
}

func (r *Resolver) sendRequest(id uint16, request *pendingRequest, fromWritable bool) error {
	defer func() {
		heap.Fix(&r.timers, request.timerIndex)
	}()
	delete(r.writable, id)
	request.retryAt = time.Time{}

	var n int
	var err error

	for {
		n, err = unix.Write(r.fd, request.data)

		if err != unix.EINTR {
			break
		}
	}

	now := time.Now()

	switch err {
	case nil:
		if n != len(request.data) {
			return errors.New("incomplete DNS datagram")
		}

		request.attempts++
		request.awaiting = true
		request.deadline = now.Add(dnsTimeout)

	case unix.EAGAIN:
		if fromWritable {
			request.retryAt = now.Add(sendRetryDelay)
		} else {
			r.writable[id] = struct{}{}
		}

	case unix.ENOBUFS,
		unix.ENOMEM,
		unix.ECONNREFUSED,
		unix.EHOSTUNREACH,
		unix.ENETUNREACH,
		unix.ETIMEDOUT,
		unix.ENETDOWN,
		unix.EHOSTDOWN:

		request.retryAt = now.Add(sendRetryDelay)

	default:
		return fmt.Errorf("DNS send: %w", err)
	}

	return nil
}

func (r *Resolver) remove(id uint16) {
	if request, exists := r.pending[id]; exists {
		if request.timerIndex >= 0 {
			heap.Remove(&r.timers, request.timerIndex)
		}

		delete(r.byClient, request.clientFD)
	}

	delete(r.pending, id)
	delete(r.writable, id)
}

func (r *Resolver) complete(id uint16, ip [4]byte, err error) Result {
	result := Result{
		ClientFD: r.pending[id].clientFD,
		IP:       ip,
		Err:      err,
	}

	r.remove(id)

	return result
}

func (r *Resolver) Flush() []Result {
	var results []Result
	count := 0

	for id := range r.writable {
		if count >= maxDNSSendsPerEvent {
			break
		}

		count++
		request := r.pending[id]

		if !time.Now().Before(request.deadline) {
			results = append(results, r.complete(
				id,
				[4]byte{},
				errors.New("DNS send timed out"),
			))

			continue
		}

		if err := r.sendRequest(id, request, true); err != nil {
			results = append(results, r.complete(id, [4]byte{}, err))
		}
	}

	return results
}

func (r *Resolver) ReadResponses() ([]Result, error) {
	var results []Result

	for range maxDNSResponsesPerEvent {
		n, err := unix.Read(r.fd, r.buffer[:])

		if err == unix.EINTR {
			continue
		}

		if err == unix.EAGAIN {
			return results, nil
		}

		switch err {
		case unix.ECONNREFUSED,
			unix.EHOSTUNREACH,
			unix.ENETUNREACH,
			unix.ETIMEDOUT,
			unix.ENOBUFS,
			unix.ENOMEM,
			unix.ENETDOWN,
			unix.EHOSTDOWN:

			return results, nil
		}

		if err != nil {
			return results, err
		}

		if n < 2 {
			continue
		}

		id := binary.BigEndian.Uint16(r.buffer[:2])

		request, exists := r.pending[id]

		if !exists || request.attempts == 0 {
			continue
		}

		ip, err := ParseResponse(r.buffer[:n], id, request.domain)

		if errors.Is(err, ErrUnmatchedResponse) {
			continue
		}

		results = append(results, r.complete(id, ip, err))
	}

	return results, nil
}

func (r *Resolver) Expire() []Result {
	var results []Result
	now := time.Now()

	for len(r.timers) > 0 {
		request := r.timers[0]

		if now.Before(request.nextDeadline()) {
			break
		}

		id := request.id

		if !now.Before(request.deadline) {
			if !request.awaiting {
				results = append(results, r.complete(
					id,
					[4]byte{},
					errors.New("DNS send timed out"),
				))

				continue
			}

			if request.attempts >= maxAttempts {
				results = append(results, r.complete(
					id,
					[4]byte{},
					errors.New("DNS request timed out"),
				))

				continue
			}

			request.awaiting = false
			request.deadline = now.Add(sendTimeout)

			if err := r.sendRequest(id, request, false); err != nil {
				results = append(results, r.complete(id, [4]byte{}, err))
			}

			continue
		}

		if !request.retryAt.IsZero() && !now.Before(request.retryAt) {
			if err := r.sendRequest(id, request, false); err != nil {
				results = append(results, r.complete(id, [4]byte{}, err))
			}
		}
	}

	return results
}

func (r *Resolver) Deadline() time.Time {
	if len(r.timers) == 0 {
		return time.Time{}
	}

	return r.timers[0].nextDeadline()
}

func (r *Resolver) TimeoutMillis() int {
	deadline := r.Deadline()

	if deadline.IsZero() {
		return -1
	}

	remaining := time.Until(deadline)

	if remaining <= 0 {
		return 0
	}

	return int((remaining + time.Millisecond - 1) / time.Millisecond)
}

func (r *Resolver) Cancel(clientFD int) {
	if id, exists := r.byClient[clientFD]; exists {
		r.remove(id)
	}
}

func (r *Resolver) Close() error {
	if r.fd < 0 {
		return nil
	}

	fd := r.fd
	r.fd = -1

	return unix.Close(fd)
}
