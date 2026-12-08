package game

import "math/rand/v2"

func (g *Game) Refill() {
	need := g.Config.Food + len(g.State.Snakes) - len(g.State.Food)
	if need <= 0 {
		return
	}
	occ := g.occupied()
	free := make([]Point, 0)
	for y := range g.Config.Height {
		for x := range g.Config.Width {
			p := Point{x, y}
			if _, ok := g.State.Food[p]; !ok && !occ[p] {
				free = append(free, p)
			}
		}
	}
	for need > 0 && len(free) > 0 {
		i := rand.IntN(len(free))
		g.State.Food[free[i]] = struct{}{}
		free[i] = free[len(free)-1]
		free = free[:len(free)-1]
		need--
	}
}
