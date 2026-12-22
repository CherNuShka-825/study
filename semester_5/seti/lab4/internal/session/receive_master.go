package session

import (
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) handleJoin(m *pb.GameMessage, ep netip.AddrPort, now time.Time) {
	p, err := s.reliability.Ensure(s.key(ep))
	if err != nil {
		return
	}
	if id := s.currentGame.State.EndpointID(ep); id != 0 {
		if _, err := s.activate(ep, now); err != nil {
			s.notify(err)
			return
		}
		p.LastReceived = now
		s.ack(m, ep, p, s.playerID, id, now)
		s.sendState(id, now)
		return
	}
	if !p.CanReject() {
		return
	}
	j := m.GetJoin()
	id, err := s.currentGame.Add(j.GetPlayerName(), ep, game.Kind(j.GetPlayerType()), game.Status(j.GetRequestedStatus()), game.Normal)
	if err != nil {
		p.LastReceived = now
		s.reject(m, ep, p, err, now)
		return
	}
	p.Active = true
	p.LastReceived = now
	p.LastSent = now
	p.LastSteer = -1
	p.LastStatus = -1
	s.ack(m, ep, p, s.playerID, id, now)
	s.assignDeputy()
	s.publishState(now, true)
	s.notifyRoles(now)
}

func (s *Session) handleMaster(m *pb.GameMessage, ep netip.AddrPort, p *reliability.Peer, id int32, now time.Time) {
	switch {
	case m.GetPing() != nil:
		s.ack(m, ep, p, s.playerID, id, now)
	case m.GetSteer() != nil:
		if m.GetMsgSeq() > p.LastSteer && s.currentGame.ValidSteer(id, game.Direction(m.GetSteer().GetDirection())) {
			p.LastSteer = m.GetMsgSeq()
			s.directions[id] = game.Direction(m.GetSteer().GetDirection())
		}
		s.ack(m, ep, p, s.playerID, id, now)
	case m.GetPlayerStatusChange() != nil:
		if m.GetMsgSeq() <= p.LastStatus {
			s.ack(m, ep, p, s.playerID, id, now)
			s.sendState(id, now)
			return
		}
		if !p.CanReject() {
			return
		}
		p.LastStatus = m.GetMsgSeq()
		changed, err := s.currentGame.SetStatus(id, game.Status(m.GetPlayerStatusChange().GetStatus()))
		if err != nil {
			s.reject(m, ep, p, err, now)
			return
		}
		s.ack(m, ep, p, s.playerID, id, now)
		if changed {
			delete(s.directions, id)
			s.publishState(now, true)
		} else {
			s.sendState(id, now)
		}
	case m.GetLeave() != nil:
		s.ack(m, ep, p, s.playerID, id, now)
		s.remove(id)
		s.assignDeputy()
		s.publishState(now, true)
		s.notifyRoles(now)
	}
}
