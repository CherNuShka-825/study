package proxy

import (
	"syscall"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

type connectCommand struct{ tcpSetup }

func (h *connectCommand) Start(req socks5.Request, early []byte) {
	h.prepare(req, early, false, func(ips [][4]byte) { h.connect(ips[0], req.Port) })
}

func (h *connectCommand) connect(ip [4]byte, port uint16) {
	fd, err := tcpSocket()
	if err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	h.relay.remote.fd = fd
	if err := noDelay(fd); err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	err = unix.Connect(fd, &unix.SockaddrInet4{Addr: ip, Port: int(port)})
	switch err {
	case nil:
		h.connected()
	case unix.EINPROGRESS, unix.EINTR:
		h.session.timeout(connectTimeout, func() { h.fail(socks5.ReplyHostUnreachable) })
		if err := h.session.server.poller.Watch(fd, unix.EPOLLOUT, h.onConnect); err != nil {
			h.fail(socks5.ReplyFailure)
		}
	default:
		h.fail(connectErrorCode(err))
	}
}

func (h *connectCommand) onConnect(events uint32) {
	if events&(unix.EPOLLOUT|terminalEvents) == 0 {
		return
	}
	fd := h.relay.remote.fd
	code, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
	if err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	if code != 0 {
		h.fail(connectErrorCode(syscall.Errno(code)))
		return
	}
	if err := h.session.server.poller.Unwatch(fd); err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	h.connected()
}

func (h *connectCommand) connected() {
	addr, err := socketAddress(h.relay.remote.fd)
	if err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	h.success(addr)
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
