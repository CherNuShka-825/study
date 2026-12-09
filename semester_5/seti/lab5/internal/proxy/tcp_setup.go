package proxy

import (
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/poller"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

const connectTimeout = 30 * time.Second

type tcpSetup struct {
	session        *session
	relay          *tcpRelay
	cancelDNS      func()
	pendingHandler poller.Handler
	requireReply   bool
}

func newTCPSetup(c *session) tcpSetup { return tcpSetup{session: c, relay: newTCPRelay(c)} }

func (t *tcpSetup) prepare(req socks5.Request, early []byte, requireReply bool, resolved func([][4]byte)) {
	t.relay.client.out.Produced(copy(t.relay.client.out.Writable(), early))
	if !t.watchPending(requireReply) {
		return
	}
	if req.AddressType == socks5.AtypIPv4 {
		resolved([][4]byte{req.IP})
		return
	}
	cancel, err := t.session.server.resolver.Query(req.Domain, func(ips [][4]byte, err error) {
		t.cancelDNS = nil
		if t.session.closed {
			return
		}
		if err != nil || len(ips) == 0 {
			t.fail(socks5.ReplyHostUnreachable)
			return
		}
		resolved(ips)
	})
	if err != nil {
		t.fail(socks5.ReplyHostUnreachable)
		return
	}
	t.cancelDNS = cancel
}

func (t *tcpSetup) watchPending(requireReply bool) bool {
	t.requireReply = requireReply
	if t.pendingHandler == nil {
		t.pendingHandler = t.onPending
	}
	return t.session.watch(t.relay.pendingMask(), t.pendingHandler)
}

func (t *tcpSetup) onPending(events uint32) {
	t.relay.readPending(events)
	if t.relay.client.writeClosed && (t.requireReply || (t.relay.client.eof && t.relay.client.out.Len() == 0)) {
		t.session.close()
		return
	}
	t.watchPending(t.requireReply)
}

func (t *tcpSetup) fail(code byte) {
	if t.relay.client.writeClosed {
		t.session.close()
		return
	}
	t.session.fail(code)
}

func (t *tcpSetup) success(addr *unix.SockaddrInet4) {
	c := t.session
	if c.closed {
		return
	}
	if t.relay.client.writeClosed {
		t.relay.start()
		return
	}
	data := socks5.MakeConnectReply(socks5.ReplySuccess, addr.Addr, uint16(addr.Port))
	c.timeout(replyTimeout, c.close)
	var onEvent func(uint32)
	onEvent = func(events uint32) {
		t.relay.readPending(events)
		if !t.relay.client.writeClosed && events&(unix.EPOLLOUT|terminalEvents) != 0 {
			if err := writeBytes(c.fd, &data); err != nil {
				t.relay.disableWrite(&t.relay.client, &t.relay.remote)
			}
		}
		if t.relay.client.writeClosed || len(data) == 0 {
			t.relay.start()
			return
		}
		c.watch(t.relay.pendingMask()|unix.EPOLLOUT, onEvent)
	}
	c.watch(t.relay.pendingMask()|unix.EPOLLOUT, onEvent)
}

func (t *tcpSetup) Close() {
	if t.cancelDNS != nil {
		t.cancelDNS()
		t.cancelDNS = nil
	}
	t.relay.close()
}
