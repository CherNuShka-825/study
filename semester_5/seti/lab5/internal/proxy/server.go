// Package proxy: main server struct and work with it
package proxy

import (
	"fmt"
	"strconv"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/dns"
	"golang.org/x/sys/unix"
)

const backlog = 128

type registration struct {
	id     uint32
	events uint32
}

type Server struct {
	listenFD int
	epollFD  int

	resolver    *dns.Resolver
	connections map[int]*Connection

	registrations    map[int]registration
	nextRegistration uint32

	timers       connectionTimers
	acceptResume time.Time
	dnsResume    time.Time
}

func ParsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)

	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid port: %s", value)
	}

	return port, nil
}

func Run(port int, dnsAddress string) error {
	server, err := newServer(port, dnsAddress)
	if err != nil {
		return err
	}

	defer server.close()

	return server.eventLoop()
}

func newServer(port int, dnsAddress string) (*Server, error) {
	listenFD, err := unix.Socket(
		unix.AF_INET,
		unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC,
		0,
	)
	if err != nil {
		return nil, err
	}

	if err := unix.SetsockoptInt(
		listenFD,
		unix.SOL_SOCKET,
		unix.SO_REUSEADDR,
		1,
	); err != nil {
		unix.Close(listenFD)
		return nil, err
	}

	address := &unix.SockaddrInet4{
		Port: port,
		Addr: [4]byte{0, 0, 0, 0},
	}

	if err := unix.Bind(listenFD, address); err != nil {
		unix.Close(listenFD)
		return nil, err
	}

	if err := unix.Listen(listenFD, backlog); err != nil {
		unix.Close(listenFD)
		return nil, err
	}

	epollFD, err := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
	if err != nil {
		unix.Close(listenFD)
		return nil, err
	}

	resolver, err := dns.NewResolver(dnsAddress)
	if err != nil {
		unix.Close(epollFD)
		unix.Close(listenFD)
		return nil, err
	}

	s := &Server{
		listenFD:      listenFD,
		epollFD:       epollFD,
		resolver:      resolver,
		connections:   make(map[int]*Connection),
		registrations: make(map[int]registration),
	}

	if err := s.addFD(listenFD, unix.EPOLLIN); err != nil {
		s.close()
		return nil, err
	}

	if err := s.addFD(resolver.FD(), unix.EPOLLIN); err != nil {
		s.close()
		return nil, err
	}

	return s, nil
}

func (s *Server) addFD(fd int, events uint32) error {
	s.nextRegistration++

	if s.nextRegistration == 0 {
		s.nextRegistration++
	}

	event := &unix.EpollEvent{
		Events: events,
		Fd:     int32(fd),
		Pad:    int32(s.nextRegistration),
	}

	if err := unix.EpollCtl(
		s.epollFD,
		unix.EPOLL_CTL_ADD,
		fd,
		event,
	); err != nil {
		return err
	}

	s.registrations[fd] = registration{
		id:     s.nextRegistration,
		events: events,
	}

	return nil
}

func (s *Server) updateFD(fd int, events uint32) error {
	if events == 0 {
		return s.removeFD(fd)
	}

	reg, exists := s.registrations[fd]

	if !exists {
		return s.addFD(fd, events)
	}

	if reg.events == events {
		return nil
	}

	event := &unix.EpollEvent{
		Events: events,
		Fd:     int32(fd),
		Pad:    int32(reg.id),
	}

	if err := unix.EpollCtl(
		s.epollFD,
		unix.EPOLL_CTL_MOD,
		fd,
		event,
	); err != nil {
		return err
	}

	reg.events = events
	s.registrations[fd] = reg

	return nil
}

func (s *Server) removeFD(fd int) error {
	if _, exists := s.registrations[fd]; !exists {
		return nil
	}

	if err := unix.EpollCtl(
		s.epollFD,
		unix.EPOLL_CTL_DEL,
		fd,
		nil,
	); err != nil {
		return err
	}

	delete(s.registrations, fd)

	return nil
}

func (s *Server) closeFD(fd int) {
	delete(s.registrations, fd)
	delete(s.connections, fd)

	unix.Close(fd)
}

func (s *Server) close() {
	for fd := range s.connections {
		unix.Close(fd)
	}

	s.resolver.Close()

	unix.Close(s.listenFD)
	unix.Close(s.epollFD)
}
