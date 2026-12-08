package session

import (
	"errors"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) handleClient(m *pb.GameMessage, ep netip.AddrPort, p *reliability.Peer, now time.Time) {
	id := s.playerID
	sender := m.GetSenderId()
	if id == 0 {
		id = m.GetReceiverId()
	}
	switch {
	case m.GetError() != nil:
		request := m.GetError().GetRequestSeq()
		pending, ok := p.Pending[request]
		if !ok {
			p.LastReceived = now
			s.ack(m, ep, p, id, sender, now)
			return
		}
		if pending.Kind != reliability.Join && pending.Kind != reliability.Status {
			return
		}
		p.LastReceived = now
		s.ack(m, ep, p, id, sender, now)
		p.Ack(request)
		if pending.Kind == reliability.Join {
			s.finish(errors.New(m.GetError().GetErrorMessage()))
		} else {
			s.notify(errors.New(m.GetError().GetErrorMessage()))
		}
	case m.GetPing() != nil:
		if id == 0 {
			return
		}
		p.LastReceived = now
		s.ack(m, ep, p, id, sender, now)
	case m.GetState() != nil:
		state := m.GetState().GetState()
		ps, srcID, err := protocol.PlayersFromPB(state.GetPlayers(), ep)
		if err != nil {
			s.logError("invalid state players", err, now)
			return
		}
		if srcID != sender {
			return
		}
		player, ok := ps[id]
		if !ok {
			return
		}
		if s.mode == Connecting {
			if player.Name != s.joinCmd.Player {
				return
			}
			for pid, candidate := range ps {
				if s.transport.OwnsEndpoint(candidate.Endpoint) && pid != id {
					return
				}
			}
		}
		if s.haveConfig {
			g, err := protocol.StateFromPB(state, s.config, ep)
			if err != nil {
				s.logError("invalid state", err, now)
				return
			}
			p.LastReceived = now
			s.ack(m, ep, p, id, sender, now)
			if s.mode == Connecting && s.playerID == 0 {
				s.bufferState(m, ep)
				return
			}
			s.applyState(g, ep)
		} else {
			p.LastReceived = now
			s.ack(m, ep, p, id, sender, now)
			s.bufferState(m, ep)
		}
	case m.GetNodeRoleChange() != nil:
		if id == 0 {
			return
		}
		r := m.GetNodeRoleChange()
		if r.ReceiverRole != nil && r.GetReceiverRole() != pb.NodeRole_DEPUTY && r.GetReceiverRole() != pb.NodeRole_MASTER {
			return
		}
		if r.SenderRole != nil && r.GetSenderRole() != pb.NodeRole_MASTER && r.GetSenderRole() != pb.NodeRole_NORMAL {
			return
		}
		p.LastReceived = now
		s.ack(m, ep, p, id, sender, now)
		if !s.haveState || r.GetStateOrder() <= s.currentGame.State.Order || r.GetStateOrder() < s.roleOrder {
			return
		}
		s.roleOrder = r.GetStateOrder()
		if r.ReceiverRole != nil && r.GetReceiverRole() == pb.NodeRole_DEPUTY {
			s.assignedDeputy = true
		}
		if r.GetReceiverRole() == pb.NodeRole_MASTER && r.ReceiverRole != nil && r.SenderRole != nil && r.GetSenderRole() == pb.NodeRole_NORMAL && (s.currentGame.State.RoleID(game.Deputy) == s.playerID || s.assignedDeputy) {
			s.promote(now, r.GetStateOrder())
		}
	}
}

func (s *Session) bufferState(m *pb.GameMessage, ep netip.AddrPort) {
	if s.buffered == nil || m.GetState().GetState().GetStateOrder() > s.buffered.GetState().GetState().GetStateOrder() {
		s.buffered = m
		s.bufferedFrom = ep
	}
}

func (s *Session) completeJoin(now time.Time) {
	if s.mode != Connecting || s.playerID == 0 || !s.haveConfig {
		return
	}
	if s.readySince.IsZero() {
		s.readySince = now
	}
	if s.buffered != nil {
		g, err := protocol.StateFromPB(s.buffered.GetState().GetState(), s.config, s.bufferedFrom)
		if err == nil && s.buffered.GetReceiverId() == s.playerID && s.buffered.GetSenderId() == s.masterID {
			s.applyState(g, s.bufferedFrom)
		}
		s.buffered = nil
	}
	if s.haveState {
		s.mode = Playing
	}
	s.dirty = true
}

func (s *Session) applyState(g *game.Game, ep netip.AddrPort) {
	if s.haveState && g.State.Order <= s.currentGame.State.Order {
		return
	}
	if g.State.Order < s.roleOrder {
		return
	}
	if _, ok := g.State.Players[s.playerID]; !ok {
		return
	}
	s.currentGame = g
	s.assignedDeputy = g.State.RoleID(game.Deputy) == s.playerID
	s.haveState = true
	s.master = ep
	s.masterID = g.State.RoleID(game.Master)
	s.deputyID = g.State.RoleID(game.Deputy)
	s.deputy = netip.AddrPort{}
	if s.deputyID != 0 {
		s.deputy = g.State.Players[s.deputyID].Endpoint
	}
	if s.mode == Connecting && s.playerID != 0 && s.haveConfig {
		s.mode = Playing
	}
	s.dirty = true
}
