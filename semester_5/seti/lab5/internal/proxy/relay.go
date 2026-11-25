// Package proxy: work after success SOCKS5 conection
package proxy

import "golang.org/x/sys/unix"

const maxIOPerEvent = 16

func (s *Server) disableWrite(c *Connection, toClient bool) {
	if toClient {
		c.clientWriteClosed = true
		c.remoteEOF = true

		c.toClient.Consumed(c.toClient.Len())
	} else {
		c.remoteWriteClosed = true
		c.clientEOF = true

		c.toRemote.Consumed(c.toRemote.Len())
	}
}

func (s *Server) readRelay(c *Connection, fromClient bool, terminal bool) {
	fd := c.remoteFD
	buf := c.toClient
	eof := &c.remoteEOF

	if fromClient {
		fd = c.clientFD
		buf = c.toRemote
		eof = &c.clientEOF
	}

	if *eof {
		return
	}

	for range maxIOPerEvent {
		if buf.Len() >= bufferSize {
			return
		}

		n, err := unix.Read(fd, buf.Writable())

		if n > 0 {
			buf.Produced(n)
		}

		if err == unix.EINTR {
			continue
		}

		if err == unix.EAGAIN {
			if terminal {
				*eof = true
			}

			return
		}

		if err != nil {
			*eof = true
			s.disableWrite(c, fromClient)

			return
		}

		if n == 0 {
			*eof = true

			return
		}
	}
}

func (s *Server) writeRelay(c *Connection, toClient bool) {
	fd := c.remoteFD
	buf := c.toRemote
	closed := c.remoteWriteClosed

	if toClient {
		fd = c.clientFD
		buf = c.toClient
		closed = c.clientWriteClosed
	}

	if closed {
		return
	}

	for range maxIOPerEvent {
		if buf.Len() == 0 {
			return
		}

		n, err := unix.SendmsgN(
			fd,
			buf.Readable(),
			nil,
			nil,
			unix.MSG_NOSIGNAL,
		)

		if n > 0 {
			buf.Consumed(n)
		}

		if err == unix.EINTR {
			continue
		}

		if err == unix.EAGAIN {
			return
		}

		if err != nil || n == 0 {
			s.disableWrite(c, toClient)
			return
		}
	}
}

func (s *Server) finishRelay(c *Connection) bool {
	if c.clientEOF &&
		c.toRemote.Len() == 0 &&
		!c.remoteWriteClosed {

		if err := shutdownWrite(c.remoteFD); err != nil {
			s.disableWrite(c, false)
		} else {
			c.remoteWriteClosed = true
		}
	}

	if c.remoteEOF &&
		c.toClient.Len() == 0 &&
		!c.clientWriteClosed {

		if err := shutdownWrite(c.clientFD); err != nil {
			s.disableWrite(c, true)
		} else {
			c.clientWriteClosed = true
		}
	}

	if c.clientEOF &&
		c.remoteEOF &&
		c.toRemote.Len() == 0 &&
		c.toClient.Len() == 0 {

		s.closeConnection(c)

		return false
	}

	return true
}

func shutdownWrite(fd int) error {
	for range maxIOPerEvent {
		err := unix.Shutdown(fd, unix.SHUT_WR)

		if err != unix.EINTR {
			return err
		}
	}

	return unix.EINTR
}

func (s *Server) closeConnection(c *Connection) {
	if c.state == StateClosed {
		return
	}

	s.setState(c, StateClosed)

	s.resolver.Cancel(c.clientFD)
	s.closeFD(c.clientFD)

	if c.remoteFD >= 0 {
		s.closeFD(c.remoteFD)
		c.remoteFD = -1
	}
}
