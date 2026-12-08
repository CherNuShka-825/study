package session

import (
	"errors"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) handleCommand(c Command, now time.Time) {
	switch c.Kind {
	case ToggleCheat:
		if s.mode == Playing && s.haveState {
			s.cheats.Toggle(c.Cheat)
			s.dirty = true
		}
	case BrowseCatalog:
		if s.mode == Menu {
			s.browsing = true
			s.lastDiscover = time.Time{}
		}
	case HideCatalog:
		s.browsing = false
	case Create, Join, CreateRemote:
		s.begin(c, now)
	case Cancel:
		if s.mode == Connecting || s.mode == Recovering {
			s.finish(nil)
		}
	case Steer:
		if s.mode != Playing || !s.haveState {
			return
		}
		if s.currentGame.State.Players[s.playerID].Status != game.Playing || !s.currentGame.ValidSteer(s.playerID, c.Direction) {
			return
		}
		if s.isMaster() {
			s.directions[s.playerID] = c.Direction
		} else {
			m := s.message(s.masterID)
			if m == nil {
				return
			}
			m.Type = &pb.GameMessage_Steer{Steer: &pb.GameMessage_SteerMsg{Direction: new(pb.Direction(c.Direction))}}
			s.send(m, s.master, reliability.Steer, now)
		}
	case Status:
		if s.mode != Playing || !s.haveState {
			return
		}
		s.lastError = ""
		s.dirty = true
		if s.isMaster() {
			changed, err := s.currentGame.SetStatus(s.playerID, c.Status)
			if err != nil {
				s.notify(err)
				return
			}
			if changed {
				delete(s.directions, s.playerID)
				s.publishState(now, true)
			}
		} else {
			if p, ok := s.peer(s.master); ok && p.HasPending(reliability.Status) {
				s.notify(errors.New("status request is still pending"))
				return
			}
			m := s.message(s.masterID)
			if m == nil {
				return
			}
			m.Type = &pb.GameMessage_PlayerStatusChange{PlayerStatusChange: &pb.GameMessage_PlayerStatusChangeMsg{Status: new(pb.PlayerStatus(c.Status))}}
			s.send(m, s.master, reliability.Status, now)
		}
	case Leave:
		s.leave(now)
	case Invite:
		s.lastError = ""
		s.dirty = true
		if s.isMaster() && s.course.IsValid() {
			s.announce(now, s.course)
		} else {
			s.notify(errors.New("robot invitation requires MASTER and course endpoint"))
		}
	}
}
