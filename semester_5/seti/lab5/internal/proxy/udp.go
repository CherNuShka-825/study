package proxy

import (
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

const maxPendingUDPDNS = 8

type udpDNSRequest struct {
	cancel func()
}

type udpCommand struct {
	session    *session
	relayFD    int
	remoteFD   int
	clientIP   [4]byte
	clientPort int
	pending    map[*udpDNSRequest]struct{}
}

func udpSocket(ip [4]byte) (int, error) {
	fd, err := unix.Socket(
		unix.AF_INET,
		unix.SOCK_DGRAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC,
		0,
	)
	if err != nil {
		return -1, err
	}

	if err := unix.Bind(fd, &unix.SockaddrInet4{Addr: ip}); err != nil {
		unix.Close(fd)
		return -1, err
	}

	return fd, nil
}

func (h *udpCommand) Start(req socks5.Request, early []byte) {
	c := h.session

	if len(early) != 0 {
		c.fail(socks5.ReplyFailure)
		return
	}

	addr, err := unix.Getpeername(c.fd)
	peer, ok := addr.(*unix.SockaddrInet4)

	if err != nil || !ok {
		c.fail(socks5.ReplyFailure)
		return
	}

	h.clientIP = peer.Addr
	h.clientPort = int(req.Port)

	local, err := socketAddress(c.fd)
	if err != nil {
		c.fail(socks5.ReplyFailure)
		return
	}

	h.relayFD, err = udpSocket(local.Addr)
	if err != nil {
		c.fail(socks5.ReplyFailure)
		return
	}

	h.remoteFD, err = udpSocket([4]byte{})
	if err != nil {
		c.fail(socks5.ReplyFailure)
		return
	}

	bound, err := socketAddress(h.relayFD)
	if err != nil {
		c.fail(socks5.ReplyFailure)
		return
	}

	h.pending = make(map[*udpDNSRequest]struct{})

	c.sendReply(
		socks5.MakeConnectReply(
			socks5.ReplySuccess,
			bound.Addr,
			uint16(bound.Port),
		),
		h.activate,
	)
}

func (h *udpCommand) activate() {
	c := h.session

	if !c.watch(readEvents, h.onControl) {
		return
	}

	p := c.server.poller

	if err := p.Watch(h.relayFD, unix.EPOLLIN, h.onClient); err != nil {
		c.close()
		return
	}

	if err := p.Watch(h.remoteFD, unix.EPOLLIN, h.onRemote); err != nil {
		c.close()
	}
}

func (h *udpCommand) onControl(events uint32) {
	if events&(readEvents|terminalEvents) != 0 {
		h.session.close()
	}
}

func (h *udpCommand) Close() {
	for req := range h.pending {
		req.cancel()
	}

	h.pending = nil

	p := h.session.server.poller

	p.CloseFD(h.relayFD)
	p.CloseFD(h.remoteFD)

	h.relayFD = -1
	h.remoteFD = -1
}
