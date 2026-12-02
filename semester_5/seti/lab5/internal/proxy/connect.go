// Package proxy: connect between proxy and remote server
package proxy

import (
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/dns"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

func (s *Server) handleDNSResult(c *Connection, result dns.Result) {
	if result.Err != nil {
		s.sendConnectError(c, socks5.ReplyHostUnreachable)
		return
	}

	c.targetIP = result.IP

	s.connectRemote(c)
	s.watchClient(c)
	s.watchRemote(c)
}

func (s *Server) connectRemote(c *Connection) {
	fd, err := unix.Socket(
		unix.AF_INET,
		unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC,
		0,
	)
	if err != nil {
		s.sendConnectError(c, socks5.ReplyFailure)
		return
	}

	if err := unix.SetsockoptInt( // 10 правка
		fd,
		unix.IPPROTO_TCP,
		unix.TCP_NODELAY,
		1,
	); err != nil {
		unix.Close(fd)
		s.sendConnectError(c, socks5.ReplyFailure)
		return
	}

	address := &unix.SockaddrInet4{
		Addr: c.targetIP,
		Port: int(c.targetPort),
	}

	err = unix.Connect(fd, address)

	if err != nil &&
		err != unix.EINPROGRESS &&
		err != unix.EINTR {

		unix.Close(fd)
		s.sendConnectError(c, connectErrorCode(err))

		return
	}

	c.remoteFD = fd
	s.connections[fd] = c

	if err == nil {
		s.connectSuccess(c)
		return
	}

	s.setState(c, StateConnecting)

	if err := s.addFD(fd, unix.EPOLLOUT); err != nil {
		s.sendConnectError(c, socks5.ReplyFailure)
	}
}

func (s *Server) connectSuccess(c *Connection) {
	if c.clientWriteClosed {
		s.startRelay(c)
		return
	}

	addr, err := unix.Getsockname(c.remoteFD)
	if err != nil {
		s.sendConnectError(c, socks5.ReplyFailure)
		return
	}

	ipv4, ok := addr.(*unix.SockaddrInet4)

	if !ok {
		s.sendConnectError(c, socks5.ReplyFailure)
		return
	}

	c.reply = socks5.MakeConnectReply(
		socks5.ReplySuccess,
		ipv4.Addr,
		uint16(ipv4.Port),
	)

	s.setState(c, StateConnectReply)
}

func (s *Server) sendConnectError(c *Connection, code byte) {
	if c.state == StateClosed {
		return
	}

	s.resolver.Cancel(c.clientFD)

	if c.remoteFD >= 0 {
		s.closeFD(c.remoteFD)
		c.remoteFD = -1
	}

	if c.clientWriteClosed {
		s.closeConnection(c)
		return
	}

	c.reply = socks5.MakeConnectReply(code, [4]byte{}, 0)
	c.closeAfterReply = true

	s.setState(c, StateConnectReply)
	s.watchClient(c)
}

func connectErrorCode(err error) byte {
	switch err {
	case unix.ECONNREFUSED:
		return socks5.ReplyConnectionRefused

	case unix.ENETUNREACH:
		return socks5.ReplyNetworkUnreachable

	case unix.EHOSTUNREACH, unix.ETIMEDOUT:
		return socks5.ReplyHostUnreachable

	default:
		return socks5.ReplyFailure
	}
}
