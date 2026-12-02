// Package proxy: timer for connections on priority queu
package proxy

import (
	"container/heap"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/socks5"
)

const (
	handshakeTimeout = 30 * time.Second
	connectTimeout   = 30 * time.Second
	replyTimeout     = 10 * time.Second
	acceptRetryDelay = 100 * time.Millisecond
)

type connectionTimers []*Connection

func (q connectionTimers) Len() int {
	return len(q)
}

func (q connectionTimers) Less(i, j int) bool {
	return q[i].deadline.Before(q[j].deadline)
}

func (q connectionTimers) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]

	q[i].timerIndex = i
	q[j].timerIndex = j
}

func (q *connectionTimers) Push(value any) {
	c := value.(*Connection)

	c.timerIndex = len(*q)

	*q = append(*q, c)
}

func (q *connectionTimers) Pop() any {
	old := *q
	n := len(old) - 1

	c := old[n]

	old[n] = nil
	*q = old[:n]

	c.timerIndex = -1

	return c
}

func (s *Server) setState(c *Connection, state State) {
	c.state = state

	var timeout time.Duration

	switch state {
	case StateGreeting, StateRequest:
		timeout = handshakeTimeout

	case StateConnecting:
		timeout = connectTimeout

	case StateGreetingReply, StateConnectReply:
		timeout = replyTimeout
	}

	if timeout == 0 {
		if c.timerIndex >= 0 {
			heap.Remove(&s.timers, c.timerIndex)
		}

		c.deadline = time.Time{}

		return
	}

	c.deadline = time.Now().Add(timeout)

	if c.timerIndex >= 0 {
		heap.Fix(&s.timers, c.timerIndex)
	} else {
		heap.Push(&s.timers, c)
	}
}

func (s *Server) expireConnections() {
	now := time.Now()

	for len(s.timers) > 0 &&
		!now.Before(s.timers[0].deadline) {

		c := heap.Pop(&s.timers).(*Connection)

		if c.state == StateConnecting {
			s.sendConnectError(c, socks5.ReplyHostUnreachable)
		} else {
			s.closeConnection(c)
		}
	}
}

func (s *Server) timeoutMillis() int {
	deadline := s.resolver.Deadline()

	if len(s.timers) > 0 &&
		(deadline.IsZero() || s.timers[0].deadline.Before(deadline)) {

		deadline = s.timers[0].deadline
	}

	if !s.acceptResume.IsZero() &&
		(deadline.IsZero() || s.acceptResume.Before(deadline)) {

		deadline = s.acceptResume
	}

	if !s.dnsResume.IsZero() &&
		(deadline.IsZero() || s.dnsResume.Before(deadline)) {

		deadline = s.dnsResume
	}

	if deadline.IsZero() {
		return -1
	}

	remaining := time.Until(deadline)

	if remaining <= 0 {
		return 0
	}

	return int((remaining + time.Millisecond - 1) / time.Millisecond)
}
