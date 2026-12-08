package session

import (
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/discovery"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/network"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) handlePacket(packet network.Packet, now time.Time) {
	if !packet.Multicast && packet.LocalPort != 0 && packet.LocalPort != s.transport.Local().Port() {
		return
	}
	m, err := protocol.Decode(packet.Data)
	if err != nil {
		s.logError("invalid packet", fmt.Errorf("from %s: %w", packet.From, err), now)
		return
	}
	ep := packet.From
	if packet.Multicast && m.GetAnnouncement() == nil {
		return
	}
	if a := m.GetAnnouncement(); a != nil {
		if !packet.Multicast && ep == s.course {
			s.courseLastReply = now
		}
		for _, v := range a.Games {
			if err := s.catalog.Update(v, ep, now); err != nil {
				s.logError("announcement", fmt.Errorf("from %s: %w", ep, err), now)
			}
		}
		s.dirty = true
		if s.mode == Connecting && ep == s.master && !s.haveConfig {
			if e, ok := s.catalog[discovery.Key{Name: s.name, Endpoint: ep}]; ok {
				s.config = e.Config
				s.haveConfig = true
				s.completeJoin(now)
			}
		}
		return
	}
	if m.GetDiscover() != nil {
		if s.isMaster() {
			s.announce(now, ep)
		}
		return
	}
	if s.mode == Menu || s.mode == Recovering || m.GetGameName() != s.name {
		return
	}
	if !s.isMaster() && ep != s.master && ep != s.deputy {
		return
	}
	if m.GetAck() != nil {
		s.handleAck(m, ep, now)
		return
	}
	p, known := s.peer(ep)
	if known {
		result, b := p.Window.Check(m.GetMsgSeq())
		if result == reliability.TooOld {
			return
		}
		if result == reliability.Duplicate {
			if !matchesCached(m, b) {
				return
			}
			if p.Active {
				p.LastReceived = now
			}
			s.write(b, ep, now)
			return
		}
	}
	if m.GetJoin() != nil {
		if s.isMaster() && s.mode == Playing && m.SenderId == nil && (m.ReceiverId == nil || m.GetReceiverId() == s.playerID) {
			s.handleJoin(m, ep, now)
		}
		return
	}
	if s.isMaster() {
		id := s.currentGame.State.EndpointID(ep)
		if id == 0 || id == s.playerID || m.GetSenderId() != id || m.GetReceiverId() != s.playerID || !known || !p.Active {
			return
		}
		if m.GetPing() == nil && m.GetSteer() == nil && m.GetPlayerStatusChange() == nil && m.GetLeave() == nil {
			return
		}
		if s.mode == Leaving && m.GetPing() == nil {
			return
		}
		p.LastReceived = now
		s.handleMaster(m, ep, p, id, now)
		return
	}

	if ep != s.master {
		if ep != s.deputy || !ep.IsValid() || m.GetSenderId() != s.deputyID || m.GetReceiverId() != s.playerID {
			return
		}
		r := m.GetNodeRoleChange()
		if r == nil || r.SenderRole == nil || r.GetSenderRole() != pb.NodeRole_MASTER || r.ReceiverRole != nil && r.GetReceiverRole() != pb.NodeRole_DEPUTY {
			return
		}
		if s.haveState && r.GetStateOrder() <= s.currentGame.State.Order {
			if p == nil {
				p, err = s.reliability.Ensure(s.key(ep))
				if err != nil {
					return
				}
			}
			s.ack(m, ep, p, s.playerID, m.GetSenderId(), now)
			return
		}
		s.switchMaster(now)
		if s.mode == Menu {
			return
		}
		p, known = s.peer(ep)
	}
	if ep != s.master || !known || p == nil || !p.Active {
		p, err = s.activate(ep, now)
		if err != nil {
			return
		}
	}
	if m.GetSenderId() == 0 || s.masterID != 0 && m.GetSenderId() != s.masterID {
		return
	}
	if s.playerID != 0 && m.GetReceiverId() != s.playerID {
		return
	}
	if s.playerID == 0 {
		if m.GetState() == nil && m.GetPing() == nil && m.GetError() == nil {
			return
		}
		if s.buffered != nil && (m.GetSenderId() != s.buffered.GetSenderId() || (m.ReceiverId != nil && m.GetReceiverId() != s.buffered.GetReceiverId())) {
			return
		}
	}
	s.handleClient(m, ep, p, now)
}

func (s *Session) handleAck(m *pb.GameMessage, ep netip.AddrPort, now time.Time) {
	p, ok := s.peer(ep)
	if !ok {
		return
	}
	v, ok := p.Pending[m.GetMsgSeq()]
	if !ok {
		return
	}
	orig, err := protocol.Decode(v.Data)
	if err != nil {
		return
	}
	if v.Kind == reliability.Join {
		if ep != s.master || s.mode != Connecting || m.GetReceiverId() <= 0 || m.GetSenderId() <= 0 {
			return
		}
		if s.buffered != nil && (s.buffered.GetReceiverId() != m.GetReceiverId() || s.buffered.GetSenderId() != m.GetSenderId()) {
			s.finish(errors.New("inconsistent join ID"))
			return
		}
		s.playerID = m.GetReceiverId()
		s.masterID = m.GetSenderId()
		p.Ack(m.GetMsgSeq())
		p.LastReceived = now
		s.completeJoin(now)
		return
	}
	if orig.GetSenderId() != m.GetReceiverId() || orig.GetReceiverId() != m.GetSenderId() {
		return
	}
	p.Ack(m.GetMsgSeq())
	p.LastReceived = now
	if s.mode == Leaving && m.GetMsgSeq() == s.leaveSeq {
		if s.handoffStage == handoffState {
			s.sendHandoff(now)
		} else {
			s.finish(nil)
		}
	}
}
