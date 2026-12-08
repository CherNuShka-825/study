package cheat

import (
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
)

const (
	antiDeathPause       = 200 * time.Millisecond
	minimumStatusTimeout = 2 * time.Second
	maxReturnAttempts    = 3
)

type Modes uint8

const (
	AntiDeath Modes = 1 << iota
	Autopilot
)

func (m Modes) Has(flag Modes) bool { return m&flag != 0 }

type ActionKind uint8

const (
	NoAction ActionKind = iota
	Steer
	Watch
	Play
)

type Action struct {
	Kind      ActionKind
	Direction game.Direction
}

type cycle struct {
	active, viewed bool
	lastRequest    time.Time
	attempts       int
}

type Controller struct {
	modes      Modes
	cycle      cycle
	observed   bool
	lastStatus game.Status
	planned    bool
	lastOrder  int32
}

func (c *Controller) Modes() Modes { return c.modes }

func (c *Controller) Returning() bool { return c.cycle.active }

func (c *Controller) Toggle(mode Modes) {
	switch mode {
	case AntiDeath, Autopilot:
	default:
		return
	}
	c.modes ^= mode
	c.planned = false
}

func (c *Controller) ManualSteer() {
	c.modes &^= Autopilot
}

func (c *Controller) ManualStatus() {
	c.cycle = cycle{}
}

func (c *Controller) observe(status game.Status) {
	if !c.observed || c.lastStatus != status {
		if status == game.Playing {
			c.planned = false
		}
		c.observed = true
		c.lastStatus = status
	}
}

func (c *Controller) startCycle(now time.Time) Action {
	c.cycle = cycle{active: true, lastRequest: now}
	return Action{Kind: Watch}
}

func (c *Controller) continueCycle(status game.Status, pending bool, delay time.Duration, now time.Time) (Action, bool) {
	if !c.cycle.active {
		return Action{}, false
	}
	v := &c.cycle
	timeout := max(minimumStatusTimeout, 2*delay)
	if status == game.Playing {
		if v.viewed {
			c.cycle = cycle{}
			return Action{}, false
		}
		if !pending && now.Sub(v.lastRequest) >= timeout {
			c.cycle = cycle{}
			return Action{}, false
		}
		return Action{}, true
	}
	v.viewed = true
	pause := antiDeathPause
	if v.attempts > 0 {
		pause = timeout
	}
	if pending || now.Sub(v.lastRequest) < pause {
		return Action{}, true
	}
	if v.attempts >= maxReturnAttempts {
		c.cycle = cycle{}
		return Action{}, false
	}
	v.attempts++
	v.lastRequest = now
	return Action{Kind: Play}, true
}

func (c *Controller) Step(g *game.Game, id int32, pending bool, now time.Time) Action {
	p, ok := g.State.Players[id]
	if !ok {
		return Action{}
	}
	c.observe(p.Status)
	if action, waiting := c.continueCycle(p.Status, pending, g.Config.Delay, now); waiting {
		return action
	}
	if c.modes == 0 || p.Status != game.Playing || pending {
		return Action{}
	}
	s, ok := g.State.Snakes[id]
	if !ok || len(s.Body) < game.MinLength {
		return Action{}
	}
	if c.planned && c.lastOrder == g.State.Order {
		return Action{}
	}
	c.planned = true
	c.lastOrder = g.State.Order
	moves, danger := possibleMoves(g, id)
	if c.modes.Has(AntiDeath) && allAwardPoints(moves) {
		return c.startCycle(now)
	}
	if c.modes.Has(Autopilot) {
		return Action{Kind: Steer, Direction: chooseMove(g, id, moves, danger)}
	}
	return Action{}
}
