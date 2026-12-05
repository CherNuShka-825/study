package proxy

import (
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"golang.org/x/sys/unix"
)

func (c *session) readHandshake(events uint32, parse func()) {
	if events&(readEvents|terminalEvents) == 0 {
		return
	}
	if len(c.input) >= handshakeSize {
		c.close()
		return
	}
	var buf [handshakeSize]byte
	n, err := unix.Read(c.fd, buf[:handshakeSize-len(c.input)])
	if err == unix.EAGAIN || err == unix.EINTR {
		if events&terminalEvents != 0 {
			c.close()
		}
		return
	}
	if err != nil || n == 0 {
		c.close()
		return
	}
	c.input = append(c.input, buf[:n]...)
	parse()
}

func (c *session) readGreeting(events uint32) { c.readHandshake(events, c.parseGreeting) }
func (c *session) readRequest(events uint32)  { c.readHandshake(events, c.parseRequest) }

func (c *session) parseGreeting() {
	used, allowed, err := socks5.ParseGreeting(c.input)
	if err != nil {
		c.close()
		return
	}
	if used == 0 {
		return
	}
	c.input = c.input[used:]
	if !allowed {
		c.sendReply(socks5.MakeMethodReply(socks5.MethodUnsupported), c.close)
		return
	}
	c.sendReply(socks5.MakeMethodReply(socks5.MethodNoAuth), c.startRequest)
}

func (c *session) startRequest() {
	c.timeout(handshakeTimeout, c.close)
	if c.watch(readEvents, c.readRequest) {
		c.parseRequest()
	}
}

func (c *session) parseRequest() {
	req, used, err := socks5.ParseRequest(c.input)
	if err == socks5.ErrUnsupportedAddressType {
		c.fail(socks5.ReplyAtypUnsupported)
		return
	}
	if err != nil {
		c.fail(socks5.ReplyFailure)
		return
	}
	if used == 0 {
		return
	}
	handler := newCommand(c, req.Command)
	if handler == nil {
		c.fail(socks5.ReplyCmdUnsupported)
		return
	}
	early := c.input[used:]
	c.input = nil
	c.clearTimeout()
	c.command = handler
	handler.Start(req, early)
}
