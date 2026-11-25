// Package proxy: info about 1 connection
package proxy

import (
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab5/internal/buffer"
)

const (
	bufferSize    = 64 * 1024
	handshakeSize = 512
)

type State uint8

const (
	StateGreeting State = iota
	StateGreetingReply
	StateRequest
	StateResolving
	StateConnecting
	StateConnectReply
	StateRelay
	StateClosed
)

type Connection struct {
	clientFD int
	remoteFD int
	state    State

	handshake []byte
	reply     []byte

	toRemote *buffer.Buffer
	toClient *buffer.Buffer

	targetIP   [4]byte
	targetPort uint16

	clientEOF bool
	remoteEOF bool

	clientWriteClosed bool
	remoteWriteClosed bool

	closeAfterReply bool

	deadline   time.Time
	timerIndex int
}

func newConnection(clientFD int) *Connection {
	return &Connection{
		clientFD:   clientFD,
		remoteFD:   -1,
		state:      StateGreeting,
		handshake:  make([]byte, 0, handshakeSize),
		toRemote:   buffer.New(bufferSize),
		toClient:   buffer.New(bufferSize),
		timerIndex: -1,
	}
}
