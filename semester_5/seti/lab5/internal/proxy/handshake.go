// Package proxy: messeges before send data
package proxy

import (
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

func (s *Server) readHandshake(c *Connection) bool {
	if len(c.handshake) >= handshakeSize {
		s.closeConnection(c)
		return false
	}

	var data [handshakeSize]byte

	n, err := unix.Read(
		c.clientFD,
		data[:handshakeSize-len(c.handshake)],
	)

	if err == unix.EAGAIN || err == unix.EINTR {
		return true
	}

	if err != nil || n == 0 {
		s.closeConnection(c)
		return false
	}

	c.handshake = append(c.handshake, data[:n]...)

	return s.parseHandshake(c)
}

func (s *Server) parseHandshake(c *Connection) bool {
	switch c.state {
	case StateGreeting:
		used, allowed, err := socks5.ParseGreeting(c.handshake)
		if err != nil {
			s.closeConnection(c)
			return false
		}

		if used == 0 {
			return true
		}

		c.handshake = c.handshake[used:]

		s.setState(c, StateGreetingReply)

		if allowed {
			c.reply = socks5.MakeMethodReply(socks5.MethodNoAuth)
		} else {
			c.reply = socks5.MakeMethodReply(socks5.MethodUnsupported)
			c.closeAfterReply = true
		}

	case StateRequest:
		request, used, err := socks5.ParseRequest(c.handshake)

		if err == socks5.ErrUnsupportedAddressType {
			s.sendConnectError(c, socks5.ReplyAtypUnsupported)
			return c.state != StateClosed
		}

		if err != nil {
			s.sendConnectError(c, socks5.ReplyFailure)
			return c.state != StateClosed
		}

		if used == 0 {
			return true
		}

		if request.Command != socks5.CmdConnect {
			s.sendConnectError(c, socks5.ReplyCmdUnsupported)
			return c.state != StateClosed
		}

		c.handshake = c.handshake[used:]
		c.targetPort = request.Port

		n := copy(c.toRemote.Writable(), c.handshake)

		if n != len(c.handshake) {
			s.closeConnection(c)
			return false
		}

		c.toRemote.Produced(n)
		c.handshake = nil

		if request.AddressType == socks5.AtypIPv4 {
			c.targetIP = request.IP
			s.connectRemote(c)
		} else {
			s.setState(c, StateResolving)

			if err := s.resolver.Query(
				c.clientFD,
				request.Domain,
			); err != nil {
				s.sendConnectError(c, socks5.ReplyHostUnreachable)
			}
		}
	}

	return c.state != StateClosed
}

func (s *Server) writeReply(c *Connection) bool {
	for range maxIOPerEvent {
		if len(c.reply) == 0 {
			break
		}

		n, err := unix.SendmsgN(
			c.clientFD,
			c.reply,
			nil,
			nil,
			unix.MSG_NOSIGNAL,
		)

		if n > 0 {
			c.reply = c.reply[n:]
		}

		if err == unix.EINTR {
			continue
		}

		if err == unix.EAGAIN {
			return true
		}

		if err != nil || n == 0 {
			if c.state == StateConnectReply &&
				!c.closeAfterReply &&
				c.remoteFD >= 0 {

				s.disableWrite(c, true)

				return s.startRelay(c)
			}

			s.closeConnection(c)

			return false
		}
	}

	if len(c.reply) > 0 {
		return true
	}

	if c.closeAfterReply {
		s.closeConnection(c)
		return false
	}

	if c.state == StateGreetingReply {
		s.setState(c, StateRequest)
		return s.parseHandshake(c)
	}

	return s.startRelay(c)
}

func (s *Server) startRelay(c *Connection) bool {
	c.reply = nil
	c.handshake = nil

	s.setState(c, StateRelay)

	return s.finishRelay(c)
}
