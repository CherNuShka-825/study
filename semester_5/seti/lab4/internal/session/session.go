// Package session owns all mutable application state and runs one event loop.
package session

import (
	"log/slog"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/cheat"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/discovery"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/network"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

const (
	PollInterval           = 10 * time.Millisecond
	JoinTimeout            = 5 * time.Second
	ConfigInterval         = 500 * time.Millisecond
	DNSInterval            = 30 * time.Second
	DNSTimeout             = 3 * time.Second
	CommandCapacity        = 32
	SnapshotCapacity       = 1
	NetworkWarningInterval = 5 * time.Second
)

type handoffStage uint8

const (
	handoffNone handoffStage = iota
	handoffState
	handoffRole
)

type Mode uint8

const (
	Menu Mode = iota
	Connecting
	Playing
	Leaving
	Recovering
)

type CommandKind uint8

const (
	Create CommandKind = iota
	Join
	CreateRemote
	Steer
	Status
	Leave
	Invite
	Cancel
	BrowseCatalog
	HideCatalog
	ToggleCheat
)

type Command struct {
	Kind         CommandKind
	Name, Player string
	Config       game.Config
	Key          discovery.Key
	Status       game.Status
	Direction    game.Direction
	Cheat        cheat.Modes
}

type Snapshot struct {
	Mode             Mode
	Name             string
	ID               int32
	Config           game.Config
	State            game.State
	HasState         bool
	Games            []discovery.Entry
	Course           netip.AddrPort
	CourseResponding bool
	Error            string
	Warning          string
	Cheats           cheat.Modes
	CheatReturning   bool
}

type Transport interface {
	Send([]byte, netip.AddrPort) error
	Announce([]byte) error
	Packets() <-chan network.Packet
	Errors() <-chan error
	Reset() error
	Local() netip.AddrPort
	OwnsEndpoint(netip.AddrPort) bool
}

type dnsResult struct {
	Endpoint netip.AddrPort
	Err      error
}

type Session struct {
	transport       Transport
	log             *slog.Logger
	commands        chan Command
	snapshots       chan Snapshot
	dnsResults      chan dnsResult
	catalog         discovery.Catalog
	course          netip.AddrPort
	courseLastReply time.Time
	browsing        bool
	lastDiscover    time.Time
	lastError       string
	networkWarning  string
	warningAt       time.Time
	lastNetworkLog  map[string]time.Time
	dirty           bool
	gameSession
}

type gameSession struct {
	cheats                                           cheat.Controller
	reliability                                      *reliability.Store
	mode                                             Mode
	name                                             string
	playerID                                         int32
	master                                           netip.AddrPort
	masterID                                         int32
	deputy                                           netip.AddrPort
	deputyID                                         int32
	currentGame                                      *game.Game
	config                                           game.Config
	haveConfig, haveState                            bool
	directions                                       map[int32]game.Direction
	joinCmd                                          Command
	failedJoins                                      map[netip.AddrPort]time.Time
	joinStart, lastConfig, recoveryStart, readySince time.Time
	buffered                                         *pb.GameMessage
	bufferedFrom                                     netip.AddrPort
	joinSeq                                          int64
	nextTick, lastAnnounce                           time.Time
	leaveStarted                                     time.Time
	leaveSeq                                         int64
	handoffStage                                     handoffStage
	roleOrder                                        int32
	assignedDeputy                                   bool
}

func newGameSession() gameSession {
	return gameSession{reliability: reliability.NewStore(), directions: make(map[int32]game.Direction)}
}

func New(t Transport, logger *slog.Logger) *Session {
	if logger == nil {
		logger = slog.Default()
	}
	return &Session{
		transport:      t,
		log:            logger,
		commands:       make(chan Command, CommandCapacity),
		snapshots:      make(chan Snapshot, SnapshotCapacity),
		dnsResults:     make(chan dnsResult, 1),
		catalog:        make(discovery.Catalog),
		lastNetworkLog: make(map[string]time.Time),
		dirty:          true,
		gameSession:    newGameSession(),
	}
}

func (s *Session) Commands() chan<- Command { return s.commands }

func (s *Session) Snapshots() <-chan Snapshot { return s.snapshots }
