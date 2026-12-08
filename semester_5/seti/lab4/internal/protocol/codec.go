// Package protocol converts domain objects to the course's protobuf v2 wire format.
package protocol

import (
	"errors"
	"fmt"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/limits"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
)

const (
	Version  uint32 = 2
	MaxError        = 128
)

func Encode(m *pb.GameMessage) ([]byte, error) {
	if err := Validate(m); err != nil {
		return nil, err
	}
	b, err := proto.Marshal(m)
	if err != nil {
		return nil, err
	}
	if err := limits.ValidateDatagram(len(b)); err != nil {
		return nil, err
	}
	return b, nil
}

func Decode(b []byte) (*pb.GameMessage, error) {
	if err := limits.ValidateDatagram(len(b)); err != nil {
		return nil, err
	}
	m := new(pb.GameMessage)
	if err := (proto.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, m); err != nil {
		return nil, err
	}
	return m, Validate(m)
}

func Validate(m *pb.GameMessage) error {
	if m == nil || m.MsgSeq == nil || m.GetMsgSeq() < 0 || m.Type == nil {
		return errors.New("invalid envelope")
	}
	if m.ProtocolVersion == nil || m.GetProtocolVersion() != Version {
		return fmt.Errorf("invalid protocol version: got %d, expected %d", m.GetProtocolVersion(), Version)
	}
	if err := proto.CheckInitialized(m); err != nil {
		return err
	}
	if m.SenderId != nil && m.GetSenderId() <= 0 || m.ReceiverId != nil && m.GetReceiverId() <= 0 {
		return errors.New("invalid id")
	}
	if m.GetDiscover() == nil && m.GetAnnouncement() == nil {
		if err := game.ValidateName(m.GetGameName(), "game name", game.MaxGameName); err != nil {
			return err
		}
	}
	switch {
	case m.GetPing() != nil, m.GetAck() != nil, m.GetDiscover() != nil, m.GetAnnouncement() != nil, m.GetLeave() != nil:
	case m.GetJoin() != nil:
		j := m.GetJoin()
		if j.GetGameName() != m.GetGameName() || !game.Status(j.GetRequestedStatus()).Valid() || !game.Kind(j.GetPlayerType()).Valid() {
			return errors.New("invalid join")
		}
		if err := game.ValidateName(j.GetPlayerName(), "player name", game.MaxPlayerName); err != nil {
			return err
		}
	case m.GetSteer() != nil:
		if !game.Direction(m.GetSteer().GetDirection()).Valid() {
			return errors.New("invalid direction")
		}
	case m.GetPlayerStatusChange() != nil:
		if !game.Status(m.GetPlayerStatusChange().GetStatus()).Valid() {
			return errors.New("invalid status")
		}
	case m.GetError() != nil:
		e := m.GetError()
		if e.GetRequestSeq() < 0 || !utf8.ValidString(e.GetErrorMessage()) {
			return errors.New("invalid error")
		}
		if len(e.GetErrorMessage()) > MaxError {
			return fmt.Errorf("error message exceeds %d UTF-8 bytes (got %d)", MaxError, len(e.GetErrorMessage()))
		}
	case m.GetNodeRoleChange() != nil:
		r := m.GetNodeRoleChange()
		if r.GetStateOrder() < 0 || r.SenderRole == nil && r.ReceiverRole == nil || r.SenderRole != nil && !game.Role(r.GetSenderRole()).Valid() || r.ReceiverRole != nil && !game.Role(r.GetReceiverRole()).Valid() {
			return errors.New("invalid role change")
		}
	case m.GetState() != nil:
		s := m.GetState().GetState()
		if s.GetStateOrder() < 0 || s.GetNextPlayerId() <= 0 {
			return errors.New("invalid state counters")
		}
		if len(s.GetSnakes()) > game.MaxSnakes {
			return fmt.Errorf("too many snakes: %d (maximum %d)", len(s.GetSnakes()), game.MaxSnakes)
		}
		if len(s.GetFoods()) > game.MaxFood+game.MaxSnakes {
			return fmt.Errorf("too much food: %d (maximum %d)", len(s.GetFoods()), game.MaxFood+game.MaxSnakes)
		}
		if err := validateStateShape(s); err != nil {
			return err
		}
	default:
		return errors.New("missing or unknown message type")
	}
	return nil
}

func RequiresAck(m *pb.GameMessage) bool {
	return m.GetAck() == nil && m.GetDiscover() == nil && m.GetAnnouncement() == nil
}
