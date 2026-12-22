package session

import (
	"errors"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/discovery"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/limits"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) clearGame() {
	s.gameSession = newGameSession()
	s.browsing = false
	s.lastError = ""
	s.dirty = true
}

func (s *Session) finish(err error) {
	s.clearGame()
	s.notify(err)
}

func (s *Session) begin(c Command, now time.Time) {
	if s.mode != Menu {
		return
	}
	s.lastError = ""
	s.dirty = true
	validationErr := game.ValidateName(c.Player, "player name", game.MaxPlayerName)
	switch c.Kind {
	case Create:
		validationErr = errors.Join(validationErr, game.ValidateName(c.Name, "game name", game.MaxGameName), c.Config.Validate())
	case CreateRemote:
		validationErr = errors.Join(validationErr, game.ValidateName(c.Name, "game name", game.MaxGameName))
		if !s.course.IsValid() {
			validationErr = errors.Join(validationErr, errors.New("course server IPv4 address is unavailable"))
		}
	case Join:
		if !limits.ValidEndpoint(c.Key.Endpoint) {
			validationErr = errors.Join(validationErr, errors.New("invalid game endpoint"))
		}
		validationErr = errors.Join(validationErr, game.ValidateName(c.Key.Name, "game name", game.MaxGameName))
		if !c.Status.Valid() {
			validationErr = errors.Join(validationErr, errors.New("invalid requested status"))
		}
	}
	if validationErr != nil {
		s.notify(validationErr)
		return
	}
	if err := s.transport.Reset(); err != nil {
		s.notify(err)
		return
	}
	s.clearGame()
	if c.Kind == Create {
		g, err := game.New(c.Config)
		if err != nil {
			s.notify(err)
			return
		}
		id, err := g.Add(c.Player, s.transport.Local(), game.Human, game.Playing, game.Master)
		if err != nil {
			s.notify(err)
			return
		}
		s.currentGame = g
		s.config = g.Config
		s.haveConfig = true
		s.haveState = true
		s.playerID = id
		s.masterID = id
		s.master = s.transport.Local()
		s.name = c.Name
		s.mode = Playing
		s.nextTick = now.Add(s.config.Delay)
		s.publishState(now, true)
		s.announce(now, netip.AddrPort{})
		return
	}
	if c.Kind == CreateRemote {
		c.Key = discovery.Key{Name: c.Name, Endpoint: s.course}
		c.Status = game.Playing
	}
	s.joinCmd = c
	s.startJoin(c.Key, now, false)
}

func (s *Session) startJoin(k discovery.Key, now time.Time, preserve bool) {
	if preserve {
		if s.failedJoins == nil {
			s.failedJoins = make(map[netip.AddrPort]time.Time)
		}
		s.failedJoins[s.master] = now
		if p, ok := s.peer(s.master); ok {
			p.Deactivate()
		}
	}
	s.name = k.Name
	s.master = k.Endpoint
	s.playerID = 0
	s.masterID = 0
	s.currentGame = nil
	s.haveState = false
	s.buffered = nil
	s.haveConfig = false
	s.mode = Connecting
	s.joinStart = now
	s.readySince = time.Time{}
	s.lastConfig = time.Time{}
	if e, ok := s.catalog[k]; ok && (preserve || s.joinCmd.Kind != CreateRemote) {
		s.config = e.Config
		s.haveConfig = true
	}
	p, err := s.activate(k.Endpoint, now)
	if err != nil {
		s.finish(err)
		return
	}
	s.sendJoin(now, preserve && !p.OutsideWindow(s.joinSeq))
}

func (s *Session) sendJoin(now time.Time, preserve bool) {
	var m *pb.GameMessage
	if preserve {
		m = &pb.GameMessage{MsgSeq: new(s.joinSeq), ProtocolVersion: new(protocol.Version), GameName: new(s.name)}
	} else {
		m = s.message(0)
	}
	if m == nil {
		return
	}
	m.Type = &pb.GameMessage_Join{Join: &pb.GameMessage_JoinMsg{PlayerName: new(s.joinCmd.Player), GameName: new(s.name), PlayerType: new(pb.PlayerType_HUMAN), RequestedStatus: new(pb.PlayerStatus(s.joinCmd.Status))}}
	s.joinSeq = m.GetMsgSeq()
	s.send(m, s.master, reliability.Join, now)
	s.dirty = true
}
