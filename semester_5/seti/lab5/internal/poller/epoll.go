package poller

import "golang.org/x/sys/unix"

type Handler func(events uint32)

type registration struct {
	id      uint32
	mask    uint32
	handler Handler
}

type Poller struct {
	fd            int
	nextID        uint32
	registrations map[int]registration
	events        [128]unix.EpollEvent
}

func New() (*Poller, error) {
	fd, err := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if err != nil {
		return nil, err
	}
	return &Poller{fd: fd, registrations: make(map[int]registration)}, nil
}

func (p *Poller) Watch(fd int, mask uint32, handler Handler) error {
	if mask == 0 {
		return p.Unwatch(fd)
	}
	reg, exists := p.registrations[fd]
	if exists && reg.mask == mask {
		reg.handler = handler
		p.registrations[fd] = reg
		return nil
	}
	op := unix.EPOLL_CTL_MOD
	if !exists {
		p.nextID++
		if p.nextID == 0 {
			p.nextID++
		}
		reg.id = p.nextID
		op = unix.EPOLL_CTL_ADD
	}
	event := unix.EpollEvent{Events: mask, Fd: int32(fd), Pad: int32(reg.id)}
	if err := unix.EpollCtl(p.fd, op, fd, &event); err != nil {
		return err
	}
	reg.mask, reg.handler = mask, handler
	p.registrations[fd] = reg
	return nil
}

func (p *Poller) Unwatch(fd int) error {
	if _, ok := p.registrations[fd]; !ok {
		return nil
	}
	if err := unix.EpollCtl(p.fd, unix.EPOLL_CTL_DEL, fd, nil); err != nil {
		return err
	}
	delete(p.registrations, fd)
	return nil
}

func (p *Poller) CloseFD(fd int) {
	if fd < 0 {
		return
	}
	delete(p.registrations, fd)
	unix.Close(fd)
}

func (p *Poller) Wait(timeout int) error {
	n, err := unix.EpollWait(p.fd, p.events[:], timeout)
	if err == unix.EINTR {
		return nil
	}
	if err != nil {
		return err
	}
	for _, event := range p.events[:n] {
		reg, ok := p.registrations[int(event.Fd)]
		if ok && reg.id == uint32(event.Pad) {
			reg.handler(event.Events)
		}
	}
	return nil
}

func (p *Poller) Close() { unix.Close(p.fd) }
