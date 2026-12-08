package session

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) switchMaster(now time.Time) {
	if !s.deputy.IsValid() || s.deputyID == 0 {
		s.finish(errors.New("MASTER unavailable, no DEPUTY"))
		return
	}
	old := s.master
	ep, id := s.deputy, s.deputyID
	p, err := s.activate(ep, now)
	if err != nil {
		s.finish(err)
		return
	}
	s.master = ep
	s.masterID = id
	s.assignedDeputy = false

	s.roleOrder = 0
	s.deputy = netip.AddrPort{}
	s.deputyID = 0
	if v, ok := s.peer(old); ok {
		for _, seq := range slices.Sorted(maps.Keys(v.Pending)) {
			pending := v.Pending[seq]
			if pending.Kind != reliability.Steer && pending.Kind != reliability.Status && pending.Kind != reliability.Leave && pending.Kind != reliability.Join && pending.Kind != reliability.Ping {
				continue
			}
			m, e := protocol.Decode(pending.Data)
			if e != nil {
				s.finish(e)
				return
			}
			if pending.Kind != reliability.Join {
				m.ReceiverId = new(id)
			}
			b, e := protocol.Encode(m)
			if e != nil {
				s.finish(e)
				return
			}
			if e = p.Track(seq, b, pending.Kind, now); e != nil {
				if errors.Is(e, reliability.ErrOutsideWindow) {
					continue
				}
				s.finish(e)
				return
			}
			s.write(b, ep, now)
		}
		v.Deactivate()
	}
	s.dirty = true
}

func (s *Session) promote(now time.Time, order int32) {
	if !s.haveState || s.currentGame.State.RoleID(game.Deputy) != s.playerID && !s.assignedDeputy {
		return
	}

	old := s.currentGame.State.RoleID(game.Master)
	if old != 0 && old != s.playerID {
		s.remove(old)
	}
	if s.masterID != old && s.masterID != s.playerID {
		if _, ok := s.currentGame.State.Players[s.masterID]; ok {
			s.remove(s.masterID)
		}
	}
	for _, id := range s.currentGame.State.IDs() {
		s.currentGame.SetRole(id, game.Normal)
	}
	s.currentGame.SetRole(s.playerID, game.Master)
	s.assignedDeputy = false

	s.master = s.transport.Local()
	s.masterID = s.playerID
	s.deputy = netip.AddrPort{}
	s.deputyID = 0
	if order == 0 {
		s.currentGame.State.Order = max(s.currentGame.State.Order, s.roleOrder)
	} else {
		s.currentGame.State.Order = max(s.currentGame.State.Order, order-1)
	}
	s.assignDeputy()
	for _, id := range s.currentGame.State.IDs() {
		if id == s.playerID {
			continue
		}
		if _, err := s.activate(s.currentGame.State.Players[id].Endpoint, now); err != nil {
			s.finish(err)
			return
		}
	}
	s.nextTick = now.Add(s.config.Delay)
	if err := s.currentGame.State.Bump(); err != nil {
		s.finish(err)
		return
	}
	for _, id := range s.currentGame.State.IDs() {
		if id == s.playerID {
			continue
		}
		m := s.message(id)
		if m == nil {
			return
		}
		r := &pb.GameMessage_NodeRoleChangeMsg{SenderRole: new(pb.NodeRole_MASTER), StateOrder: new(s.currentGame.State.Order)}
		if s.currentGame.State.Players[id].Role == game.Deputy {
			r.ReceiverRole = new(pb.NodeRole_DEPUTY)
		}
		m.Type = &pb.GameMessage_NodeRoleChange{NodeRoleChange: r}
		s.send(m, s.currentGame.State.Players[id].Endpoint, reliability.Role, now)
		if !s.isMaster() {
			return
		}
	}
	s.deputyID = s.currentGame.State.RoleID(game.Deputy)
	if s.deputyID != 0 {
		s.deputy = s.currentGame.State.Players[s.deputyID].Endpoint
	}
	s.publishState(now, false)
	if s.isMaster() {
		s.announce(now, netip.AddrPort{})
	}
}
