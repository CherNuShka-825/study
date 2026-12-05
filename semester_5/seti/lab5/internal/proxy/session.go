package proxy

import (
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/poller"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/timer"
	"golang.org/x/sys/unix"
)

const (
	handshakeTimeout = 30 * time.Second
	replyTimeout     = 10 * time.Second
	handshakeSize    = 512
)

type session struct {
	server   *Server
	fd       int
	closed   bool
	input    []byte
	command  command
	deadline *timer.Task
}

func (c *session) watch(mask uint32, handler poller.Handler) bool {
	if c.closed {
		return false
	}
	if err := c.server.poller.Watch(c.fd, mask, handler); err != nil {
		c.close()
		return false
	}
	return true
}

func (c *session) timeout(delay time.Duration, action func()) {
	c.clearTimeout()
	c.deadline = c.server.timers.After(delay, action)
}

func (c *session) clearTimeout() { c.deadline.Cancel(); c.deadline = nil }

func (c *session) closeCommand() {
	if c.command != nil {
		c.command.Close()
		c.command = nil
	}
}

func (c *session) close() {
	if c.closed {
		return
	}
	c.closed = true
	c.clearTimeout()
	c.closeCommand()
	c.server.poller.CloseFD(c.fd)
	delete(c.server.sessions, c)
}

func (c *session) fail(code byte) {
	if c.closed {
		return
	}
	c.closeCommand()
	c.input = nil
	c.sendReply(socks5.MakeConnectReply(code, [4]byte{}, 0), c.close)
}

func (c *session) sendReply(data []byte, next func()) {
	if c.closed {
		return
	}
	c.timeout(replyTimeout, c.close)
	c.watch(unix.EPOLLOUT, func(events uint32) {
		if events&terminalEvents != 0 {
			c.close()
			return
		}
		if events&unix.EPOLLOUT == 0 {
			return
		}
		if err := writeBytes(c.fd, &data); err != nil {
			c.close()
			return
		}
		if len(data) == 0 {
			c.clearTimeout()
			next()
		}
	})
}
