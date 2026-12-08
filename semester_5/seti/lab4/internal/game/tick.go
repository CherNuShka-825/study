package game

import (
	"math"
	"slices"
)

func (g *Game) addScore(id int32) {
	p := g.State.Players[id]
	if p.Score < math.MaxInt32 {
		p.Score++
	}
	g.State.Players[id] = p
}

func (g *Game) Tick(directions map[int32]Direction) {
	eaten := map[Point]bool{}
	for id, s := range g.State.Snakes {
		if d, ok := directions[id]; ok && g.ValidSteer(id, d) {
			s.Direction = d
		}
		head := g.Config.Wrap(s.Body[0].Add(s.Direction.Delta()))
		_, food := g.State.Food[head]
		length := len(s.Body)
		if food {
			g.addScore(id)
			eaten[head] = true
			if length < MaxLength {
				length++
			}
		}
		body := make([]Point, length)
		body[0] = head
		copy(body[1:], s.Body)
		s.Body = body
		g.State.Snakes[id] = s
	}
	for p := range eaten {
		delete(g.State.Food, p)
	}
	dead := map[int32]bool{}
	for id, s := range g.State.Snakes {
		head := s.Body[0]
		for other, t := range g.State.Snakes {
			start := 0
			if id == other {
				start = 1
			}
			if slices.Contains(t.Body[start:], head) {
				dead[id] = true
				if id != other {
					g.addScore(other)
				}
			}
		}
	}
	for id := range dead {
		delete(g.State.Snakes, id)
		p := g.State.Players[id]
		p.Status = Viewing
		g.State.Players[id] = p
	}
	g.Refill()
}
