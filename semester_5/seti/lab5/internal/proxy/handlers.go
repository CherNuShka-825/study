// Package proxy: events handlers
package proxy

import (
	"syscall"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

const (
	readEvents     = unix.EPOLLIN | unix.EPOLLRDHUP
	terminalEvents = unix.EPOLLHUP | unix.EPOLLERR
)

func (s *Server) handleClientEvent(c *Connection, event uint32) {
	terminal := event&terminalEvents != 0

	switch c.state {
	case StateGreeting, StateRequest:
		if event&(readEvents|terminalEvents) != 0 {
			if !s.readHandshake(c) {
				return
			}
		}

		if terminal && (c.state == StateGreeting || c.state == StateRequest) {
			s.closeConnection(c)
			return
		}

	case StateGreetingReply:
		if terminal {
			s.closeConnection(c)
			return
		}

		if event&unix.EPOLLOUT != 0 {
			if !s.writeReply(c) {
				return
			}
		}

	case StateResolving, StateConnecting:
		s.readPendingClient(c, event)

	case StateConnectReply:
		if c.closeAfterReply {
			if terminal {
				s.closeConnection(c)
				return
			}

			if event&unix.EPOLLOUT != 0 {
				if !s.writeReply(c) {
					return
				}
			}
		} else {
			s.readPendingClient(c, event)

			if c.state == StateClosed {
				return
			}

			if c.clientWriteClosed {
				s.startRelay(c)
			} else if event&unix.EPOLLOUT != 0 {
				if !s.writeReply(c) {
					return
				}
			}
		}

	case StateRelay:
		s.handleRelayEvent(c, event, true)
	}

	s.watchClient(c)
	s.watchRemote(c)
}

func (s *Server) readPendingClient(c *Connection, event uint32) {
	terminal := event&terminalEvents != 0

	if event&(readEvents|terminalEvents) != 0 {
		s.readRelay(c, true, terminal)
	}

	if terminal {
		s.disableWrite(c, true)
	}

	if c.clientWriteClosed &&
		c.clientEOF &&
		c.toRemote.Len() == 0 {

		s.closeConnection(c)
	}
}

func (s *Server) handleRemoteEvent(c *Connection, event uint32) {
	if c.state == StateConnecting {
		code, err := unix.GetsockoptInt(
			c.remoteFD,
			unix.SOL_SOCKET,
			unix.SO_ERROR,
		)
		if err != nil {
			s.sendConnectError(c, socks5.ReplyFailure)
			return
		}

		if code != 0 {
			s.sendConnectError(c, connectErrorCode(syscall.Errno(code)))
			return
		}

		if err := s.removeFD(c.remoteFD); err != nil {
			s.sendConnectError(c, socks5.ReplyFailure)
			return
		}

		s.connectSuccess(c)
		s.watchClient(c)
		s.watchRemote(c)

		return
	}

	if c.state != StateRelay {
		return
	}

	s.handleRelayEvent(c, event, false)

	s.watchClient(c)
	s.watchRemote(c)
}

func (s *Server) handleRelayEvent(c *Connection, event uint32, client bool) {
	terminal := event&terminalEvents != 0

	if event&(readEvents|terminalEvents) != 0 {
		s.readRelay(c, client, terminal)
	}

	if event&(unix.EPOLLOUT|terminalEvents) != 0 {
		s.writeRelay(c, client)
	}

	if terminal {
		s.disableWrite(c, client)
	}

	s.finishRelay(c)
}

func (s *Server) watchClient(c *Connection) {
	if c.state == StateClosed {
		return
	}

	var events uint32

	switch c.state {
	case StateGreeting, StateRequest:
		events = unix.EPOLLIN

	case StateGreetingReply:
		if len(c.reply) > 0 {
			events = unix.EPOLLOUT
		}

	case StateResolving, StateConnecting:
		if !c.clientEOF && c.toRemote.Len() < bufferSize {
			events = readEvents
		}

	case StateConnectReply:
		if len(c.reply) > 0 && !c.clientWriteClosed {
			events |= unix.EPOLLOUT
		}

		if !c.closeAfterReply &&
			!c.clientEOF &&
			c.toRemote.Len() < bufferSize {

			events |= readEvents
		}

	case StateRelay:
		if !c.clientEOF &&
			!c.remoteWriteClosed &&
			c.toRemote.Len() < bufferSize {

			events |= readEvents
		}

		if !c.clientWriteClosed && c.toClient.Len() > 0 {
			events |= unix.EPOLLOUT
		}
	}

	if err := s.updateFD(c.clientFD, events); err != nil {
		s.closeConnection(c)
	}
}

func (s *Server) watchRemote(c *Connection) {
	if c.state != StateRelay {
		return
	}

	var events uint32

	if !c.remoteEOF &&
		!c.clientWriteClosed &&
		c.toClient.Len() < bufferSize {

		events |= readEvents
	}

	if !c.remoteWriteClosed && c.toRemote.Len() > 0 {
		events |= unix.EPOLLOUT
	}

	if err := s.updateFD(c.remoteFD, events); err != nil {
		s.closeConnection(c)
	}
}
