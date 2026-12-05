package proxy

import "golang.org/x/sys/unix"

const (
	readEvents     = unix.EPOLLIN | unix.EPOLLRDHUP
	terminalEvents = unix.EPOLLERR | unix.EPOLLHUP
	maxIOPerEvent  = 16
)

func tcpSocket() (int, error) {
	return unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, 0)
}

func noDelay(fd int) error { return unix.SetsockoptInt(fd, unix.IPPROTO_TCP, unix.TCP_NODELAY, 1) }

func acceptRetryable(err error) bool {
	switch err {
	case unix.EINTR, unix.ECONNABORTED, unix.EPERM, unix.EPROTO, unix.ENETDOWN, unix.ENOPROTOOPT, unix.EHOSTDOWN, unix.ENONET, unix.EHOSTUNREACH, unix.EOPNOTSUPP, unix.ENETUNREACH:
		return true
	}
	return false
}

func socketAddress(fd int) (*unix.SockaddrInet4, error) {
	addr, err := unix.Getsockname(fd)
	if err != nil {
		return nil, err
	}
	ipv4, ok := addr.(*unix.SockaddrInet4)
	if !ok {
		return nil, unix.EAFNOSUPPORT
	}
	return ipv4, nil
}

func writeBytes(fd int, data *[]byte) error {
	for range maxIOPerEvent {
		if len(*data) == 0 {
			return nil
		}
		n, err := unix.SendmsgN(fd, *data, nil, nil, unix.MSG_NOSIGNAL)
		if n > 0 {
			*data = (*data)[n:]
		}
		switch err {
		case unix.EINTR:
			continue
		case unix.EAGAIN:
			return nil
		case nil:
			if n == 0 {
				return unix.EIO
			}
		default:
			return err
		}
	}
	return nil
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
