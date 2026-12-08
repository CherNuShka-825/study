package session

import (
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/cheat"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) handleUserCommand(c Command, now time.Time) {
	if s.mode == Playing && s.haveState {
		switch c.Kind {
		case Steer:
			if s.currentGame.ValidSteer(s.playerID, c.Direction) {
				s.cheats.ManualSteer()
				s.dirty = true
			}
		case Status:
			s.cheats.ManualStatus()
			s.dirty = true
		}
	}
	s.handleCommand(c, now)
}

func (s *Session) runCheats(now time.Time) {
	if s.mode != Playing || !s.haveState || s.currentGame == nil {
		return
	}
	pending := false
	if !s.isMaster() {
		if p, ok := s.peer(s.master); ok {
			pending = p.HasPending(reliability.Status)
		}
	}
	returning := s.cheats.Returning()
	action := s.cheats.Step(s.currentGame, s.playerID, pending, now)
	if returning != s.cheats.Returning() {
		s.dirty = true
	}
	switch action.Kind {
	case cheat.Steer:
		if action.Direction.Valid() {
			s.handleCommand(Command{Kind: Steer, Direction: action.Direction}, now)
		}
	case cheat.Watch:
		s.handleCommand(Command{Kind: Status, Status: game.Viewing}, now)
	case cheat.Play:
		s.handleCommand(Command{Kind: Status, Status: game.Playing}, now)
	}
}
