package session

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) assignDeputy() {
	if s.currentGame == nil || s.currentGame.State.RoleID(game.Deputy) != 0 {
		return
	}
	for _, id := range s.currentGame.State.IDs() {
		if id != s.playerID {
			s.currentGame.SetRole(id, game.Deputy)
			return
		}
	}
}

func (s *Session) notifyRoles(now time.Time) {
	if !s.isMaster() {
		return
	}
	id := s.currentGame.State.RoleID(game.Deputy)
	if id == 0 {
		return
	}
	if s.deputyID == id {
		return
	}
	s.deputyID = id
	s.deputy = s.currentGame.State.Players[id].Endpoint
	m := s.message(id)
	if m == nil {
		return
	}
	m.Type = &pb.GameMessage_NodeRoleChange{NodeRoleChange: &pb.GameMessage_NodeRoleChangeMsg{ReceiverRole: new(pb.NodeRole_DEPUTY), StateOrder: new(s.currentGame.State.Order)}}
	s.send(m, s.deputy, reliability.Role, now)
}

func (s *Session) remove(id int32) {
	if s.currentGame == nil {
		return
	}
	p := s.currentGame.State.Players[id]
	if v, ok := s.peer(p.Endpoint); ok {
		v.Deactivate()
	}
	if id == s.deputyID {
		s.deputyID = 0
		s.deputy = netip.AddrPort{}
	}
	s.currentGame.Remove(id)
	delete(s.directions, id)
}

func (s *Session) publishState(now time.Time, bump bool) {
	if !s.isMaster() {
		return
	}
	if err := s.currentGame.Validate(); err != nil {
		s.finish(fmt.Errorf("invalid local state: %w", err))
		return
	}
	if bump {
		if err := s.currentGame.State.Bump(); err != nil {
			s.finish(err)
			return
		}
	}
	for _, id := range s.currentGame.State.IDs() {
		if id != s.playerID {
			s.sendState(id, now)
			if s.mode == Menu {
				return
			}
		}
	}
	s.dirty = true
}

func (s *Session) sendState(id int32, now time.Time) int64 {
	if !s.isMaster() {
		return -1
	}
	p, ok := s.currentGame.State.Players[id]
	if !ok {
		return -1
	}
	m := s.message(id)
	if m == nil {
		return -1
	}
	state, err := protocol.StateToPB(s.currentGame.State, s.config, s.playerID)
	if err != nil {
		s.finish(fmt.Errorf("encode game state: %w", err))
		return -1
	}
	m.Type = &pb.GameMessage_State{State: &pb.GameMessage_StateMsg{State: state}}
	if !s.send(m, p.Endpoint, reliability.State, now) {
		return -1
	}
	return m.GetMsgSeq()
}

func (s *Session) announce(now time.Time, to netip.AddrPort) {
	if !s.isMaster() {
		return
	}
	m := s.message(0)
	if m == nil {
		return
	}
	m.GameName = nil
	m.SenderId = nil
	m.Type = &pb.GameMessage_Announcement{Announcement: &pb.GameMessage_AnnouncementMsg{Games: []*pb.GameAnnouncement{{Players: protocol.PlayersToPB(s.currentGame.State, s.playerID), Config: protocol.ConfigToPB(s.config), CanJoin: new(s.currentGame.CanJoin()), GameName: new(s.name)}}}}
	if to.IsValid() {
		s.send(m, to, reliability.Control, now)
		return
	}
	b, err := protocol.Encode(m)
	if err != nil {
		s.finish(err)
		return
	}
	if err = s.transport.Announce(b); err != nil {
		s.warnNetwork("multicast announce", err, now)
	}
	s.lastAnnounce = now
}

func (s *Session) discover(to netip.AddrPort, now time.Time) {
	if !to.IsValid() {
		return
	}
	m := s.message(0)
	if m == nil {
		return
	}
	m.GameName = nil
	m.SenderId = nil
	m.Type = &pb.GameMessage_Discover{Discover: &pb.GameMessage_DiscoverMsg{}}
	s.send(m, to, reliability.Control, now)
}

func (s *Session) leave(now time.Time) {
	if s.mode == Connecting || s.mode == Recovering {
		s.finish(nil)
		return
	}
	if s.mode != Playing {
		return
	}
	s.mode = Leaving
	s.leaveStarted = now
	s.dirty = true
	if s.isMaster() {
		id := s.currentGame.State.RoleID(game.Deputy)
		if id == 0 {
			s.finish(nil)
			return
		}
		s.handoffStage = handoffState
		s.deputyID = id
		s.deputy = s.currentGame.State.Players[id].Endpoint
		s.leaveSeq = s.sendState(id, now)
		if s.leaveSeq < 0 && s.mode != Menu {
			s.finish(errors.New("could not transfer state"))
		}
		return
	}
	m := s.message(s.masterID)
	if m == nil {
		return
	}
	m.Type = &pb.GameMessage_Leave{Leave: &pb.GameMessage_LeaveMsg{}}
	s.leaveSeq = m.GetMsgSeq()
	if !s.send(m, s.master, reliability.Leave, now) && s.mode != Menu {
		s.finish(errors.New("could not queue leave request"))
	}
}

func (s *Session) sendHandoff(now time.Time) {
	if !s.isMaster() || s.currentGame.State.Order == math.MaxInt32 {
		s.finish(nil)
		return
	}
	m := s.message(s.deputyID)
	if m == nil {
		return
	}
	m.Type = &pb.GameMessage_NodeRoleChange{NodeRoleChange: &pb.GameMessage_NodeRoleChangeMsg{SenderRole: new(pb.NodeRole_NORMAL), ReceiverRole: new(pb.NodeRole_MASTER), StateOrder: new(s.currentGame.State.Order + 1)}}
	s.handoffStage = handoffRole
	s.leaveSeq = m.GetMsgSeq()
	s.send(m, s.deputy, reliability.Role, now)
}
