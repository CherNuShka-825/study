package proxy

import (
	"slices"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

type bindCommand struct {
	tcpSetup
	listener   int
	allowedIPs [][4]byte
	anyIP      bool
	port       uint16
}

func (h *bindCommand) Start(req socks5.Request, early []byte) {
	h.port = req.Port
	h.anyIP = req.AddressType == socks5.AtypIPv4 && req.IP == ([4]byte{})
	h.prepare(req, early, true, func(ips [][4]byte) { h.allowedIPs = ips; h.listen() })
}

func (h *bindCommand) listen() {
	c := h.session
	local, err := socketAddress(c.fd)
	if err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	fd, err := tcpSocket()
	if err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	h.listener = fd
	if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: local.Addr}); err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	if err := unix.Listen(fd, backlog); err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	addr, err := socketAddress(fd)
	if err != nil {
		h.fail(socks5.ReplyFailure)
		return
	}
	c.sendReply(socks5.MakeConnectReply(socks5.ReplySuccess, addr.Addr, uint16(addr.Port)), h.wait)
}

func (h *bindCommand) wait() {
	if !h.watchPending(true) {
		return
	}
	h.session.timeout(connectTimeout, func() { h.fail(socks5.ReplyHostUnreachable) })
	if err := h.session.server.poller.Watch(h.listener, unix.EPOLLIN, h.accept); err != nil {
		h.fail(socks5.ReplyFailure)
	}
}

func (h *bindCommand) accept(events uint32) {
	if events&terminalEvents != 0 {
		h.fail(socks5.ReplyFailure)
		return
	}
	if events&unix.EPOLLIN == 0 {
		return
	}
	for range maxAcceptsPerEvent {
		fd, addr, err := unix.Accept4(h.listener, unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC)
		if acceptRetryable(err) {
			continue
		}
		if err == unix.EAGAIN {
			return
		}
		if err != nil {
			h.fail(socks5.ReplyFailure)
			return
		}
		peer, ok := addr.(*unix.SockaddrInet4)
		if !ok || !h.peerAllowed(peer) {
			unix.Close(fd)
			continue
		}
		if err := noDelay(fd); err != nil {
			unix.Close(fd)
			h.fail(socks5.ReplyFailure)
			return
		}
		h.closeListener()
		h.relay.remote.fd = fd
		h.success(peer)
		return
	}
}

func (h *bindCommand) peerAllowed(peer *unix.SockaddrInet4) bool {
	return (h.anyIP || slices.Contains(h.allowedIPs, peer.Addr)) && (h.port == 0 || h.port == uint16(peer.Port))
}

func (h *bindCommand) closeListener() {
	h.session.server.poller.CloseFD(h.listener)
	h.listener = -1
}

func (h *bindCommand) Close() { h.closeListener(); h.tcpSetup.Close() }
