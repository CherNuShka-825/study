package proxy

import (
	"bytes"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

const maxUDPPerEvent = 32

func (h *udpCommand) onClient(events uint32) {
	h.readDatagrams(h.relayFD, events, h.fromClient)
}

func (h *udpCommand) onRemote(events uint32) {
	h.readDatagrams(h.remoteFD, events, h.fromRemote)
}

func (h *udpCommand) readDatagrams(
	fd int,
	events uint32,
	handle func([]byte, *unix.SockaddrInet4),
) {
	if events&unix.EPOLLHUP != 0 {
		h.session.close()
		return
	}

	if events&unix.EPOLLERR != 0 {
		if _, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR); err != nil {
			h.session.close()
			return
		}
	}

	if events&unix.EPOLLIN == 0 {
		return
	}

	var buf [socks5.MaxUDPPayload]byte

	for range maxUDPPerEvent {
		n, addr, err := unix.Recvfrom(fd, buf[:], unix.MSG_TRUNC)

		switch err {
		case unix.EINTR:
			continue

		case unix.EAGAIN,
			unix.ECONNREFUSED,
			unix.EHOSTUNREACH,
			unix.ENETUNREACH,
			unix.ENOBUFS,
			unix.ENOMEM,
			unix.ETIMEDOUT,
			unix.ENETDOWN,
			unix.EHOSTDOWN:

			return

		case nil:

		default:
			h.session.close()
			return
		}

		peer, ok := addr.(*unix.SockaddrInet4)

		if !ok || n > len(buf) {
			continue
		}

		handle(buf[:n], peer)

		if h.session.closed {
			return
		}
	}
}

func (h *udpCommand) fromClient(data []byte, peer *unix.SockaddrInet4) {
	if peer.Addr != h.clientIP ||
		peer.Port == 0 ||
		(h.clientPort != 0 && h.clientPort != peer.Port) {
		return
	}

	packet, err := socks5.ParseUDPDatagram(data)
	if err != nil {
		return
	}

	h.clientPort = peer.Port

	if packet.Domain != "" {
		h.resolve(packet)
		return
	}

	h.sendRemote(packet.IP, packet.Port, packet.Data)
}

func (h *udpCommand) resolve(packet socks5.UDPDatagram) {
	if len(h.pending) >= maxPendingUDPDNS {
		return
	}

	payload := bytes.Clone(packet.Data)
	port := packet.Port
	req := &udpDNSRequest{}

	cancel, err := h.session.server.resolver.Query(
		packet.Domain,
		func(ips [][4]byte, err error) {
			delete(h.pending, req)

			if h.session.closed || err != nil || len(ips) == 0 {
				return
			}

			h.sendRemote(ips[0], port, payload)
		},
	)
	if err != nil {
		return
	}

	req.cancel = cancel
	h.pending[req] = struct{}{}
}

func (h *udpCommand) sendRemote(ip [4]byte, port uint16, data []byte) {
	sendDatagram(
		h.remoteFD,
		data,
		&unix.SockaddrInet4{
			Addr: ip,
			Port: int(port),
		},
	)
}

func (h *udpCommand) fromRemote(data []byte, peer *unix.SockaddrInet4) {
	if h.clientPort == 0 {
		return
	}

	packet := socks5.MakeUDPDatagram(
		peer.Addr,
		uint16(peer.Port),
		data,
	)

	if packet == nil {
		return
	}

	sendDatagram(
		h.relayFD,
		packet,
		&unix.SockaddrInet4{
			Addr: h.clientIP,
			Port: h.clientPort,
		},
	)
}

func sendDatagram(fd int, data []byte, peer *unix.SockaddrInet4) {
	for range maxIOPerEvent {
		if err := unix.Sendto(fd, data, unix.MSG_NOSIGNAL, peer); err != unix.EINTR {
			return
		}
	}
}
