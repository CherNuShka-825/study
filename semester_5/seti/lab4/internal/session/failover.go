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

	s.deputy = netip.AddrPort{}
	s.deputyID = 0
	if v, ok := s.peer(old); ok {
		requests := v.Outstanding()
		for _, seq := range slices.Sorted(maps.Keys(requests)) {
			pending := requests[seq]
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
			if p.OutsideWindow(seq) {
				_, sent := v.Pending[seq]
				if sent || !pending.LastSent.IsZero() {
					switch pending.Kind {
					case reliability.Status:
						b, e := protocol.Encode(m)
						if e != nil {
							s.finish(e)
							return
						}
						p.AwaitStatus(seq, b, now)
						continue
					case reliability.Leave:
						s.finish(nil)
						return
					case reliability.Steer:
						s.notify(errors.New("steer request expired during MASTER change"))
						continue
					case reliability.Ping:
						continue
					}
				}
				seq, e = s.reliability.Sequence()
				if e != nil {
					s.finish(e)
					return
				}
				m.MsgSeq = new(seq)
				switch pending.Kind {
				case reliability.Join:
					s.joinSeq = seq
				case reliability.Leave:
					s.leaveSeq = seq
				}
			}
			s.send(m, ep, pending.Kind, now)
			if s.mode == Menu {
				return
			}
		}
		v.Deactivate()
	}
	s.dirty = true
}

func (s *Session) promote(now time.Time, order int32) {
	if !s.haveState || s.currentGame.State.RoleID(game.Deputy) != s.playerID && !s.assignedDeputy {
		return
	}

	var pending map[int64]reliability.Pending
	if p, ok := s.peer(s.master); ok {
		pending = p.Outstanding()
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
	if err := s.applyPending(pending); err != nil {
		s.finish(err)
		return
	}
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
	if s.mode == Leaving {
		s.mode = Playing
		s.leave(now)
		return
	}
	if s.isMaster() {
		s.announce(now, netip.AddrPort{})
	}
}

func (s *Session) applyPending(pending map[int64]reliability.Pending) error {
	for _, seq := range slices.Sorted(maps.Keys(pending)) {
		request := pending[seq]
		if request.Kind != reliability.Steer && request.Kind != reliability.Status {
			continue
		}
		m, err := protocol.Decode(request.Data)
		if err != nil {
			return err
		}
		switch request.Kind {
		case reliability.Steer:
			d := game.Direction(m.GetSteer().GetDirection())
			if s.currentGame.ValidSteer(s.playerID, d) {
				s.directions[s.playerID] = d
			}
		case reliability.Status:
			changed, err := s.currentGame.SetStatus(s.playerID, game.Status(m.GetPlayerStatusChange().GetStatus()))
			if err != nil {
				s.notify(err)
			} else if changed {
				delete(s.directions, s.playerID)
			}
		}
	}
	return nil
}
