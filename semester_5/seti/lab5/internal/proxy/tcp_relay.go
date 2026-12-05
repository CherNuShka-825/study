package proxy

import (
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/buffer"
	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/poller"
	"golang.org/x/sys/unix"
)

const bufferSize = 64 * 1024

type endpoint struct {
	fd          int
	out         *buffer.Buffer
	eof         bool
	writeClosed bool
}

type tcpRelay struct {
	session       *session
	client        endpoint
	remote        endpoint
	clientHandler poller.Handler
	remoteHandler poller.Handler
}

func newTCPRelay(c *session) *tcpRelay {
	r := &tcpRelay{
		session: c,
		client:  endpoint{fd: c.fd, out: buffer.New(bufferSize)},
		remote:  endpoint{fd: -1, out: buffer.New(bufferSize)},
	}
	r.clientHandler = func(events uint32) { r.onEvent(&r.client, &r.remote, events) }
	r.remoteHandler = func(events uint32) { r.onEvent(&r.remote, &r.client, events) }
	return r
}

func (r *tcpRelay) close() {
	r.session.server.poller.CloseFD(r.remote.fd)
	r.remote.fd = -1
}

func (r *tcpRelay) disableWrite(dst, src *endpoint) {
	dst.writeClosed = true
	src.eof = true
	src.out.Consumed(src.out.Len())
}

func (r *tcpRelay) read(src, dst *endpoint, terminal bool) {
	if src.eof || dst.writeClosed {
		return
	}
	for range maxIOPerEvent {
		if src.out.Len() >= bufferSize {
			return
		}
		n, err := unix.Read(src.fd, src.out.Writable())
		if n > 0 {
			src.out.Produced(n)
		}
		switch err {
		case unix.EINTR:
			continue
		case unix.EAGAIN:
			if terminal {
				src.eof = true
			}
			return
		case nil:
			if n == 0 {
				src.eof = true
				return
			}
		default:
			src.eof = true
			r.disableWrite(src, dst)
			return
		}
	}
}

func (r *tcpRelay) write(dst, src *endpoint) {
	if dst.writeClosed {
		return
	}
	for range maxIOPerEvent {
		if src.out.Len() == 0 {
			return
		}
		n, err := unix.SendmsgN(dst.fd, src.out.Readable(), nil, nil, unix.MSG_NOSIGNAL)
		if n > 0 {
			src.out.Consumed(n)
		}
		switch err {
		case unix.EINTR:
			continue
		case unix.EAGAIN:
			return
		case nil:
			if n == 0 {
				r.disableWrite(dst, src)
				return
			}
		default:
			r.disableWrite(dst, src)
			return
		}
	}
}

func (r *tcpRelay) readPending(events uint32) {
	terminal := events&terminalEvents != 0
	if events&(readEvents|terminalEvents) != 0 {
		r.read(&r.client, &r.remote, terminal)
	}
	if terminal {
		r.disableWrite(&r.client, &r.remote)
	}
}

func (r *tcpRelay) pendingMask() uint32 {
	if !r.client.eof && r.client.out.Len() < bufferSize {
		return readEvents
	}
	return 0
}

func (r *tcpRelay) start() {
	r.session.clearTimeout()
	r.finish()
}

func (r *tcpRelay) onEvent(src, dst *endpoint, events uint32) {
	terminal := events&terminalEvents != 0
	if events&(readEvents|terminalEvents) != 0 {
		r.read(src, dst, terminal)
	}
	if events&(unix.EPOLLOUT|terminalEvents) != 0 {
		r.write(src, dst)
	}
	if terminal {
		r.disableWrite(src, dst)
	}
	r.finish()
}

func (r *tcpRelay) halfClose(src, dst *endpoint) {
	if src.eof && src.out.Len() == 0 && !dst.writeClosed {
		if err := shutdownWrite(dst.fd); err != nil {
			r.disableWrite(dst, src)
		} else {
			dst.writeClosed = true
		}
	}
}

func (r *tcpRelay) finish() {
	r.halfClose(&r.client, &r.remote)
	r.halfClose(&r.remote, &r.client)
	if r.client.eof && r.remote.eof && r.client.out.Len() == 0 && r.remote.out.Len() == 0 {
		r.session.close()
		return
	}
	if !r.session.watch(relayMask(&r.client, &r.remote), r.clientHandler) {
		return
	}
	if err := r.session.server.poller.Watch(r.remote.fd, relayMask(&r.remote, &r.client), r.remoteHandler); err != nil {
		r.session.close()
	}
}

func relayMask(src, dst *endpoint) uint32 {
	var mask uint32
	if !src.eof && !dst.writeClosed && src.out.Len() < bufferSize {
		mask |= readEvents
	}
	if !src.writeClosed && dst.out.Len() > 0 {
		mask |= unix.EPOLLOUT
	}
	return mask
}
