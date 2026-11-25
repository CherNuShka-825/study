// Package proxy: main events loop (say hwo's ready)
package proxy

import (
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/dns"
	"golang.org/x/sys/unix"
)

const (
	maxEvents          = 128
	maxAcceptsPerEvent = 32
)

func (s *Server) eventLoop() error {
	events := make([]unix.EpollEvent, maxEvents)

	for {
		n, err := unix.EpollWait(
			s.epollFD,
			events,
			s.timeoutMillis(),
		)

		if err != nil && err != unix.EINTR {
			return err
		}

		if err == unix.EINTR {
			n = 0
		}

		for i := range n {
			fd := int(events[i].Fd)
			event := events[i].Events

			reg, exists := s.registrations[fd]

			if !exists || reg.id != uint32(events[i].Pad) {
				continue
			}

			if fd == s.listenFD {
				if err := s.acceptClients(); err != nil {
					return err
				}

				continue
			}

			if fd == s.resolver.FD() {
				if event&(unix.EPOLLIN|unix.EPOLLERR|unix.EPOLLHUP) != 0 {
					results, err := s.resolver.ReadResponses()
					s.handleDNSResults(results)

					if err != nil {
						return err
					}
				}

				if event&unix.EPOLLOUT != 0 {
					s.handleDNSResults(s.resolver.Flush())
				}

				continue
			}

			conn, exists := s.connections[fd]

			if !exists {
				continue
			}

			if fd == conn.clientFD {
				s.handleClientEvent(conn, event)
			} else {
				s.handleRemoteEvent(conn, event)
			}
		}

		s.handleDNSResults(s.resolver.Expire())
		s.expireConnections()

		if !s.acceptResume.IsZero() &&
			!time.Now().Before(s.acceptResume) {

			if err := s.addFD(s.listenFD, unix.EPOLLIN); err != nil {
				return err
			}

			s.acceptResume = time.Time{}
		}

		eventsMask := uint32(unix.EPOLLIN)

		if s.resolver.WantsWrite() {
			eventsMask |= unix.EPOLLOUT
		}

		if err := s.updateFD(s.resolver.FD(), eventsMask); err != nil {
			return err
		}
	}
}

func (s *Server) acceptClients() error {
	for range maxAcceptsPerEvent {
		fd, _, err := unix.Accept4(
			s.listenFD,
			unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC,
		)

		switch err {
		case unix.EINTR,
			unix.ECONNABORTED,
			unix.EPERM,
			unix.EPROTO,
			unix.ENETDOWN,
			unix.ENOPROTOOPT,
			unix.EHOSTDOWN,
			unix.ENONET,
			unix.EHOSTUNREACH,
			unix.EOPNOTSUPP,
			unix.ENETUNREACH:

			continue

		case unix.EAGAIN:
			return nil

		case unix.EMFILE,
			unix.ENFILE,
			unix.ENOBUFS,
			unix.ENOMEM:

			if err := s.removeFD(s.listenFD); err != nil {
				return err
			}

			s.acceptResume = time.Now().Add(acceptRetryDelay)

			return nil
		}

		if err != nil {
			return err
		}

		if err := s.addFD(fd, unix.EPOLLIN); err != nil {
			unix.Close(fd)

			if err == unix.ENOSPC || err == unix.ENOMEM {
				if err := s.removeFD(s.listenFD); err != nil {
					return err
				}

				s.acceptResume = time.Now().Add(acceptRetryDelay)

				return nil
			}

			continue
		}

		c := newConnection(fd)

		s.connections[fd] = c
		s.setState(c, StateGreeting)
	}

	return nil
}

func (s *Server) handleDNSResults(results []dns.Result) {
	for _, result := range results {
		c, exists := s.connections[result.ClientFD]

		if !exists ||
			c.state != StateResolving ||
			c.clientFD != result.ClientFD {
			continue
		}

		s.handleDNSResult(c, result)
	}
}
