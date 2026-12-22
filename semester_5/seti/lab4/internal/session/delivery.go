package session

import (
	"errors"
	"fmt"
	"net/netip"
	"time"
	"unicode/utf8"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) message(receiver int32) *pb.GameMessage {
	seq, err := s.reliability.Sequence()
	if err != nil {
		s.finish(err)
		return nil
	}
	m := &pb.GameMessage{MsgSeq: new(seq), ProtocolVersion: new(protocol.Version)}
	if s.name != "" {
		m.GameName = new(s.name)
	}
	if s.playerID != 0 {
		m.SenderId = new(s.playerID)
	}
	if receiver != 0 {
		m.ReceiverId = new(receiver)
	}
	return m
}

func (s *Session) send(m *pb.GameMessage, ep netip.AddrPort, kind reliability.Kind, now time.Time) bool {
	if m == nil {
		return false
	}
	data, err := protocol.Encode(m)
	if err != nil {
		s.finish(fmt.Errorf("encode outgoing message: %w", err))
		return false
	}
	if protocol.RequiresAck(m) {
		p, err := s.reliability.Ensure(s.key(ep))
		if err != nil {
			s.notify(err)
			return false
		}
		if len(p.Deferred) == 0 {
			err = p.Track(m.GetMsgSeq(), data, kind, now)
			if err == nil {
				s.write(data, ep, now)
				return true
			}
			if !errors.Is(err, reliability.ErrPendingCapacity) {
				s.finish(err)
				return false
			}
		}
		if kind == reliability.Ping {
			return false
		}
		p.Defer(m.GetMsgSeq(), data, kind)
		return true
	}
	return s.write(data, ep, now)
}

func (s *Session) write(data []byte, ep netip.AddrPort, now time.Time) bool {
	if err := s.transport.Send(data, ep); err != nil {
		s.warnNetwork("UDP send", err, now)
		return false
	}
	if p, ok := s.peer(ep); ok {
		p.LastSent = now
	}
	return true
}

func (s *Session) ack(m *pb.GameMessage, ep netip.AddrPort, p *reliability.Peer, sender, receiver int32, now time.Time) {
	a := &pb.GameMessage{MsgSeq: new(m.GetMsgSeq()), ProtocolVersion: new(protocol.Version), GameName: new(s.name), Type: &pb.GameMessage_Ack{Ack: &pb.GameMessage_AckMsg{}}}
	if sender != 0 {
		a.SenderId = new(sender)
	}
	if receiver != 0 {
		a.ReceiverId = new(receiver)
	}
	b, err := protocol.Encode(a)
	if err != nil {
		s.finish(err)
		return
	}
	if p != nil {
		p.Window.Remember(m.GetMsgSeq(), b)
	}
	s.write(b, ep, now)
}

func (s *Session) reject(m *pb.GameMessage, ep netip.AddrPort, p *reliability.Peer, err error, now time.Time) {
	a := s.message(m.GetSenderId())
	if a == nil {
		return
	}
	message := err.Error()
	if len(message) > protocol.MaxError {
		s.log.Warn("operation rejected", "error", err)
		message = message[:protocol.MaxError]
		for !utf8.ValidString(message) {
			_, size := utf8.DecodeLastRuneInString(message)
			message = message[:len(message)-size]
		}
	}
	a.Type = &pb.GameMessage_Error{Error: &pb.GameMessage_ErrorMsg{ErrorMessage: new(message), RequestSeq: new(m.GetMsgSeq())}}
	b, e := protocol.Encode(a)
	if e != nil {
		s.finish(e)
		return
	}
	if p != nil {
		if e = p.Track(a.GetMsgSeq(), b, reliability.Error, now); e != nil {
			s.notify(fmt.Errorf("queue error response: %w", e))
			return
		}
		p.Window.Remember(m.GetMsgSeq(), b)
	}
	s.write(b, ep, now)
}

func matchesCached(m *pb.GameMessage, b []byte) bool {
	r, err := protocol.Decode(b)
	if err != nil {
		return false
	}
	if m.GetJoin() != nil {
		return m.SenderId == nil && (m.ReceiverId == nil || m.GetReceiverId() == r.GetSenderId()) && (r.GetAck() != nil || r.GetError() != nil)
	}
	return r.GetSenderId() == m.GetReceiverId() && r.GetReceiverId() == m.GetSenderId()
}
