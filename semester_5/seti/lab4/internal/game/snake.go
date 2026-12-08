package game

import (
	"errors"
	"fmt"
	"math/rand/v2"
)

type Snake struct {
	ID        int32
	Body      []Point
	Direction Direction
}

func (g *Game) occupied() map[Point]bool {
	m := map[Point]bool{}
	for _, s := range g.State.Snakes {
		for _, p := range s.Body {
			m[p] = true
		}
	}
	return m
}

func (g *Game) spawn(id int32, random bool) (Snake, bool) {
	if len(g.State.Snakes) >= MaxSnakes {
		return Snake{}, false
	}
	c := g.Config
	occupied := g.occupied()
	size := c.Width * c.Height
	start := 0
	if random {
		start = rand.IntN(size)
	}
	for i := range size {
		k := (i + start) % size
		head := Point{k % c.Width, k / c.Width}
		if _, ok := g.State.Food[head]; ok {
			continue
		}
		free := true
		for dy := -SpawnRadius; dy <= SpawnRadius; dy++ {
			for dx := -SpawnRadius; dx <= SpawnRadius; dx++ {
				if occupied[c.Wrap(head.Add(Point{dx, dy}))] {
					free = false
				}
			}
		}
		if !free {
			continue
		}
		first := 0
		if random {
			first = rand.IntN(directionCount)
		}
		for j := range directionCount {
			d := Up + Direction((first+j)%directionCount)
			tail := c.Wrap(head.Add(d.Delta()))
			if _, ok := g.State.Food[tail]; !ok {
				return Snake{id, []Point{head, tail}, d.Opposite()}, true
			}
		}
	}
	return Snake{}, false
}

func (g *Game) ValidSteer(id int32, d Direction) bool {
	s, ok := g.State.Snakes[id]
	return ok && d.Valid() && g.Config.Wrap(s.Body[0].Add(d.Delta())) != s.Body[1]
}

func (g *Game) placeSnake(id int32) error {
	if len(g.State.Snakes) >= MaxSnakes {
		return fmt.Errorf("snake limit reached (maximum %d)", MaxSnakes)
	}
	snake, ok := g.spawn(id, true)
	if !ok {
		return errors.New("no space for snake")
	}
	g.State.Snakes[id] = snake
	return nil
}
