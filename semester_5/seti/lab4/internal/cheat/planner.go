// Package cheat implements optional client-side planning using ordinary game commands.
package cheat

import (
	"slices"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
)

const (
	riskScale   = 1000
	unreachable = game.MaxSize*game.MaxSize + 1
	minimumRoom = 12
)

type danger struct {
	risk    []int
	certain []bool
}

type move struct {
	direction                 game.Direction
	body                      []game.Point
	selfHit                   bool
	foreignRisk               int
	certainForeign            bool
	area, exits, foodDistance int
}

func cell(c game.Config, p game.Point) int { return p.Y*c.Width + p.X }

func point(c game.Config, index int) game.Point {
	return game.Point{X: index % c.Width, Y: index / c.Width}
}

func legalDirections(c game.Config, s game.Snake) []game.Direction {
	directions := make([]game.Direction, 0, 3)
	for d := game.Up; d <= game.Right; d++ {
		if c.Wrap(s.Body[0].Add(d.Delta())) != s.Body[1] {
			directions = append(directions, d)
		}
	}
	return directions
}

func nextBody(c game.Config, food map[game.Point]struct{}, s game.Snake, d game.Direction) []game.Point {
	head := c.Wrap(s.Body[0].Add(d.Delta()))
	length := len(s.Body)
	if _, eats := food[head]; eats && length < game.MaxLength {
		length++
	}
	body := make([]game.Point, length)
	body[0] = head
	copy(body[1:], s.Body)
	return body
}

func enemyDanger(g *game.Game, id int32) danger {
	c := g.Config
	size := c.Width * c.Height
	r := danger{risk: make([]int, size), certain: make([]bool, size)}
	for enemyID, s := range g.State.Snakes {
		if enemyID == id {
			continue
		}
		directions := legalDirections(c, s)
		counts := make(map[int]int)
		for _, d := range directions {
			seen := make(map[int]struct{})
			for _, p := range nextBody(c, g.State.Food, s, d) {
				seen[cell(c, p)] = struct{}{}
			}
			for i := range seen {
				counts[i]++
			}
		}
		for i, n := range counts {
			r.risk[i] += n * riskScale / len(directions)
			r.certain[i] = r.certain[i] || n == len(directions)
		}
	}
	return r
}

func possibleMoves(g *game.Game, id int32) ([]move, danger) {
	s := g.State.Snakes[id]
	danger := enemyDanger(g, id)
	moves := make([]move, 0, 3)
	for _, d := range legalDirections(g.Config, s) {
		body := nextBody(g.Config, g.State.Food, s, d)
		i := cell(g.Config, body[0])
		moves = append(moves, move{direction: d, body: body, selfHit: slices.Contains(body[1:], body[0]), foreignRisk: danger.risk[i], certainForeign: danger.certain[i], foodDistance: unreachable})
	}
	return moves, danger
}

func evaluate(g *game.Game, danger danger, m *move) {
	c := g.Config
	size := c.Width * c.Height
	blocked := make([]bool, size)
	for i, risk := range danger.risk {
		blocked[i] = risk > 0
	}
	for _, p := range m.body[1:] {
		blocked[cell(c, p)] = true
	}
	start := cell(c, m.body[0])
	blocked[start] = true
	queue := make([]int, 0, size)
	queue = append(queue, start)
	distance := make([]int, size)
	if _, ok := g.State.Food[m.body[0]]; ok {
		m.foodDistance = 0
	}
	for i := 0; i < len(queue); i++ {
		p := point(c, queue[i])
		if _, ok := g.State.Food[p]; ok {
			m.foodDistance = min(m.foodDistance, distance[queue[i]])
		}
		for d := game.Up; d <= game.Right; d++ {
			next := cell(c, c.Wrap(p.Add(d.Delta())))
			if blocked[next] {
				continue
			}
			blocked[next] = true
			distance[next] = distance[queue[i]] + 1
			queue = append(queue, next)
			if i == 0 {
				m.exits++
			}
		}
	}
	m.area = len(queue)
}

func certainDeath(m move) bool { return m.selfHit || m.certainForeign }

func allAwardPoints(moves []move) bool {
	if len(moves) == 0 {
		return false
	}
	for _, m := range moves {
		if !m.certainForeign {
			return false
		}
	}
	return true
}

func betterMove(a, b move, current game.Direction) bool {
	if certainDeath(a) != certainDeath(b) {
		return !certainDeath(a)
	}
	if a.foreignRisk != b.foreignRisk {
		return a.foreignRisk < b.foreignRisk
	}
	if a.selfHit != b.selfHit {
		return !a.selfHit
	}
	if (a.exits > 0) != (b.exits > 0) {
		return a.exits > 0
	}
	room := max(minimumRoom, 2*len(a.body), 2*len(b.body))
	if (a.area >= room) != (b.area >= room) {
		return a.area >= room
	}
	if a.area < room || b.area < room {
		if a.area != b.area {
			return a.area > b.area
		}
	}
	if a.exits != b.exits {
		return a.exits > b.exits
	}
	if min(a.area, 2*room) != min(b.area, 2*room) {
		return min(a.area, 2*room) > min(b.area, 2*room)
	}
	if a.foodDistance != b.foodDistance {
		return a.foodDistance < b.foodDistance
	}
	if a.area != b.area {
		return a.area > b.area
	}
	if a.exits != b.exits {
		return a.exits > b.exits
	}
	return a.direction == current && b.direction != current
}

func chooseMove(g *game.Game, id int32, moves []move, danger danger) game.Direction {
	if len(moves) == 0 {
		return 0
	}
	for i := range moves {
		if !certainDeath(moves[i]) {
			evaluate(g, danger, &moves[i])
		}
	}
	best := moves[0]
	for _, m := range moves[1:] {
		if betterMove(m, best, g.State.Snakes[id].Direction) {
			best = m
		}
	}
	return best.direction
}
