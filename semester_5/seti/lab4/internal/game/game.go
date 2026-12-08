// Package game implements the rules of one game, independently of UDP.
package game

type Game struct {
	Config Config
	State  State
}

func New(c Config) (*Game, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &Game{Config: c, State: State{
		NextID:  1,
		Players: make(map[int32]Player),
		Snakes:  make(map[int32]Snake),
		Food:    make(map[Point]struct{}),
	}}, nil
}
