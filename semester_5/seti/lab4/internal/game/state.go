package game

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
)

type State struct {
	Order, NextID int32
	Players       map[int32]Player
	Snakes        map[int32]Snake
	Food          map[Point]struct{}
}

func (s State) Clone() State {
	r := s
	r.Players = maps.Clone(s.Players)
	r.Snakes = maps.Clone(s.Snakes)
	r.Food = maps.Clone(s.Food)
	for id, snake := range r.Snakes {
		snake.Body = slices.Clone(snake.Body)
		r.Snakes[id] = snake
	}
	return r
}

func (s State) IDs() []int32 { return slices.Sorted(maps.Keys(s.Players)) }

func (s State) RoleID(role Role) int32 {
	for id, p := range s.Players {
		if p.Role == role {
			return id
		}
	}
	return 0
}

func (s State) EndpointID(ep netip.AddrPort) int32 {
	for id, p := range s.Players {
		if p.Endpoint == ep {
			return id
		}
	}
	return 0
}

func (s *State) Bump() error {
	if s.Order == math.MaxInt32 {
		return fmt.Errorf("state_order exhausted (maximum %d)", math.MaxInt32)
	}
	s.Order++
	return nil
}

func (g *Game) Validate() error {
	if err := g.Config.Validate(); err != nil {
		return err
	}
	s := g.State
	if s.Order < 0 || s.NextID <= 0 {
		return errors.New("invalid state counters")
	}
	if err := ValidatePlayers(s.Players); err != nil {
		return err
	}
	if len(s.Snakes) > MaxSnakes {
		return fmt.Errorf("too many snakes: %d (maximum %d)", len(s.Snakes), MaxSnakes)
	}
	if len(s.Food) > g.Config.Food+MaxSnakes {
		return fmt.Errorf("too much food: %d (maximum %d)", len(s.Food), g.Config.Food+MaxSnakes)
	}
	occupied := map[Point]bool{}
	for id, p := range s.Players {
		if id >= s.NextID {
			return fmt.Errorf("player %d exceeds next ID bound %d", id, s.NextID)
		}
		sn, ok := s.Snakes[id]
		if ok != (p.Status == Playing) {
			return errors.New("player/snake mismatch")
		}
		if !ok {
			continue
		}
		if len(sn.Body) < MinLength || len(sn.Body) > MaxLength {
			return fmt.Errorf("player %d snake length: got %d, expected %d..%d", id, len(sn.Body), MinLength, MaxLength)
		}
		if sn.ID != id || !sn.Direction.Valid() || g.Config.Wrap(sn.Body[0].Add(sn.Direction.Opposite().Delta())) != sn.Body[1] {
			return errors.New("invalid snake")
		}
		for i, point := range sn.Body {
			if !g.Config.Contains(point) || occupied[point] {
				return errors.New("overlapping or invalid snake cell")
			}
			occupied[point] = true
			if i > 0 {
				if _, adjacent := g.Config.DirectionBetween(sn.Body[i-1], point); !adjacent {
					return errors.New("nonadjacent body")
				}
			}
		}
	}
	for id := range s.Snakes {
		if _, ok := s.Players[id]; !ok {
			return errors.New("orphan snake")
		}
	}
	for p := range s.Food {
		if !g.Config.Contains(p) || occupied[p] {
			return errors.New("invalid food")
		}
	}
	available := g.Config.Width*g.Config.Height - len(occupied)
	if required := min(g.Config.Food+len(s.Snakes), available); len(s.Food) < required {
		return fmt.Errorf("insufficient food in state: got %d, expected at least %d", len(s.Food), required)
	}
	return nil
}
