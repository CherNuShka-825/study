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

func (s *Session) matchesBuffered(m *pb.GameMessage, ep netip.AddrPort) bool {
	return s.buffered != nil && s.bufferedFrom == ep && s.buffered.GetSenderId() == m.GetSenderId() && s.buffered.GetReceiverId() == m.GetReceiverId()
}

func (s *Session) handleClient(m *pb.GameMessage, ep netip.AddrPort, p *reliability.Peer, now time.Time) {
	id := s.playerID
	sender := m.GetSenderId()
	if id == 0 {
		switch {
		case m.GetState() != nil && s.buffered == nil:
			id = m.GetReceiverId()
		case m.GetError() != nil && m.ReceiverId == nil:
			if s.buffered != nil && (s.bufferedFrom != ep || s.buffered.GetSenderId() != sender) {
				return
			}
		case s.matchesBuffered(m, ep):
			id = s.buffered.GetReceiverId()
		default:
			return
		}
	}
	switch {
	case m.GetError() != nil:
		request := m.GetError().GetRequestSeq()
		pending, ok := p.Pending[request]
		if s.playerID == 0 && (!ok || pending.Kind != reliability.Join || request != s.joinSeq) {
			return
		}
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
			if player.Name != s.joinCmd.Player || s.playerID == 0 && !s.transport.OwnsEndpoint(player.Endpoint) {
				return
			}
			for pid, candidate := range ps {
				if pid != id && s.transport.OwnsEndpoint(candidate.Endpoint) {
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
		handoff := r.SenderRole != nil && r.GetSenderRole() == pb.NodeRole_NORMAL && r.GetReceiverRole() == pb.NodeRole_MASTER
		stale := s.staleOrder(r.GetStateOrder())
		if handoff {
			if !s.haveState || !stale && !s.assignedDeputy && s.currentGame.State.RoleID(game.Deputy) != id {
				return
			}
		} else if r.SenderRole != nil && r.GetSenderRole() != pb.NodeRole_MASTER || r.ReceiverRole != nil && r.GetReceiverRole() != pb.NodeRole_DEPUTY {
			return
		}
		p.LastReceived = now
		s.ack(m, ep, p, id, sender, now)
		if !s.haveState || stale {
			return
		}
		s.roleOrder = r.GetStateOrder()
		if r.ReceiverRole != nil && r.GetReceiverRole() == pb.NodeRole_DEPUTY {
			s.assignedDeputy = true
		}
		if handoff {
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

func (s *Session) staleOrder(order int32) bool {
	return s.haveState && order <= s.currentGame.State.Order || order < s.roleOrder
}

func (s *Session) applyState(g *game.Game, ep netip.AddrPort) {
	if s.staleOrder(g.State.Order) {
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
	if p, ok := s.peer(ep); ok {
		for _, queue := range []map[int64]reliability.Pending{p.Pending, p.Deferred} {
			for seq, pending := range queue {
				if pending.Kind != reliability.Status || !p.OutsideWindow(seq) {
					continue
				}
				delete(queue, seq)
				m, err := protocol.Decode(pending.Data)
				if err != nil {
					s.notify(err)
				} else if game.Status(m.GetPlayerStatusChange().GetStatus()) != g.State.Players[s.playerID].Status {
					s.notify(errors.New("player status differs from requested status"))
				}
			}
		}
	}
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
