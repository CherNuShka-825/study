package proxy

import (
	"fmt"
	"strconv"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/dns"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/poller"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/timer"
	"golang.org/x/sys/unix"
)

const (
	backlog            = 128
	maxAcceptsPerEvent = 32
	acceptRetryDelay   = 100 * time.Millisecond
)

type Server struct {
	listenFD    int
	poller      *poller.Poller
	timers      timer.Queue
	resolver    *dns.Resolver
	sessions    map[*session]struct{}
	acceptRetry *timer.Task
	err         error
}

func ParsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid port: %s", value)
	}
	return port, nil
}

func Run(port int, dnsAddress string) error {
	s, err := newServer(port, dnsAddress)
	if err != nil {
		return err
	}
	defer s.close()
	return s.eventLoop()
}

func newServer(port int, dnsAddress string) (*Server, error) {
	fd, err := tcpSocket()
	if err != nil {
		return nil, err
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		unix.Close(fd)
		return nil, err
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Port: port}); err != nil {
		unix.Close(fd)
		return nil, err
	}
	if err := unix.Listen(fd, backlog); err != nil {
		unix.Close(fd)
		return nil, err
	}
	p, err := poller.New()
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	s := &Server{listenFD: fd, poller: p, sessions: make(map[*session]struct{})}
	s.resolver, err = dns.NewResolver(dnsAddress, p, &s.timers)
	if err != nil {
		p.Close()
		unix.Close(fd)
		return nil, err
	}
	if err := p.Watch(fd, unix.EPOLLIN, s.acceptClients); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *Server) eventLoop() error {
	for s.err == nil {
		if err := s.poller.Wait(s.timers.TimeoutMillis()); err != nil {
			return err
		}
		s.timers.RunDue()
		s.resolver.Refresh()
	}
	return s.err
}

func (s *Server) acceptClients(events uint32) {
	if events&terminalEvents != 0 {
		s.err = unix.EIO
		return
	}
	for range maxAcceptsPerEvent {
		fd, _, err := unix.Accept4(s.listenFD, unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC)
		if acceptRetryable(err) {
			continue
		}
		switch err {
		case unix.EAGAIN:
			return
		case unix.EMFILE, unix.ENFILE, unix.ENOBUFS, unix.ENOMEM:
			s.pauseAccept()
			return
		}
		if err != nil {
			s.err = err
			return
		}
		if err := noDelay(fd); err != nil {
			unix.Close(fd)
			continue
		}
		c := &session{server: s, fd: fd, input: make([]byte, 0, handshakeSize)}
		if err := s.poller.Watch(fd, readEvents, c.readGreeting); err != nil {
			unix.Close(fd)
			if err == unix.ENOSPC || err == unix.ENOMEM {
				s.pauseAccept()
				return
			}
			continue
		}
		s.sessions[c] = struct{}{}
		c.timeout(handshakeTimeout, c.close)
	}
}

func (s *Server) pauseAccept() {
	if err := s.poller.Unwatch(s.listenFD); err != nil {
		s.err = err
		return
	}
	s.acceptRetry = s.timers.After(acceptRetryDelay, s.resumeAccept)
}

func (s *Server) resumeAccept() {
	if err := s.poller.Watch(s.listenFD, unix.EPOLLIN, s.acceptClients); err != nil {
		s.acceptRetry = s.timers.After(acceptRetryDelay, s.resumeAccept)
		return
	}
	s.acceptRetry = nil
}

func (s *Server) close() {
	s.acceptRetry.Cancel()
	for c := range s.sessions {
		c.close()
	}
	s.resolver.Close()
	s.poller.CloseFD(s.listenFD)
	s.poller.Close()
}
