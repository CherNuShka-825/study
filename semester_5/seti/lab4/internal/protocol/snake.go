package protocol

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
)

const minSnakePoints = game.MinLength

func coord(p game.Point) *pb.GameState_Coord {
	v := &pb.GameState_Coord{}
	if p.X != 0 {
		v.X = new(int32(p.X))
	}
	if p.Y != 0 {
		v.Y = new(int32(p.Y))
	}
	return v
}

func point(p *pb.GameState_Coord) game.Point { return game.Point{X: int(p.GetX()), Y: int(p.GetY())} }

func EncodeSnake(s game.Snake, c game.Config) (*pb.GameState_Snake, error) {
	if len(s.Body) < game.MinLength || len(s.Body) > game.MaxLength {
		return nil, fmt.Errorf("snake length must be between %d and %d", game.MinLength, game.MaxLength)
	}
	r := &pb.GameState_Snake{PlayerId: new(s.ID), HeadDirection: new(pb.Direction(s.Direction)), Points: []*pb.GameState_Coord{coord(s.Body[0])}}
	var run, previous game.Point
	for i := 1; i < len(s.Body); i++ {
		direction, ok := c.DirectionBetween(s.Body[i-1], s.Body[i])
		if !ok {
			return nil, errors.New("nonadjacent snake cells")
		}
		delta := direction.Delta()
		if i > 1 && delta != previous {
			r.Points = append(r.Points, coord(run))
			run = game.Point{}
		}
		run = run.Add(delta)
		previous = delta
	}
	r.Points = append(r.Points, coord(run))
	return r, nil
}

func DecodeSnake(s *pb.GameState_Snake, c game.Config) (game.Snake, error) {
	if s == nil {
		return game.Snake{}, errors.New("missing snake")
	}
	r := game.Snake{ID: s.GetPlayerId(), Direction: game.Direction(s.GetHeadDirection())}
	if n := len(s.GetPoints()); n < minSnakePoints || n > game.MaxLength {
		return r, fmt.Errorf("invalid snake point count: got %d, expected %d..%d", n, minSnakePoints, game.MaxLength)
	}
	if s.Points[0] == nil || !r.Direction.Valid() {
		return r, errors.New("invalid snake head or direction")
	}
	head := point(s.Points[0])
	if !c.Contains(head) {
		return r, errors.New("invalid head")
	}
	r.Body = append(r.Body, head)
	for _, v := range s.Points[1:] {
		step, n, err := displacement(v)
		if err != nil {
			return r, err
		}
		if len(r.Body)+n > game.MaxLength {
			return r, fmt.Errorf("snake length exceeds %d cells", game.MaxLength)
		}
		for range n {
			head = c.Wrap(head.Add(step))
			r.Body = append(r.Body, head)
		}
	}
	if len(r.Body) < game.MinLength {
		return r, fmt.Errorf("snake length must be at least %d cells", game.MinLength)
	}
	return r, nil
}

func StateToPB(s game.State, c game.Config, self int32) (*pb.GameState, error) {
	r := &pb.GameState{StateOrder: new(s.Order), NextPlayerId: new(s.NextID), Players: PlayersToPB(s, self)}
	for _, id := range s.IDs() {
		if sn, ok := s.Snakes[id]; ok {
			encoded, err := EncodeSnake(sn, c)
			if err != nil {
				return nil, fmt.Errorf("encode snake %d: %w", id, err)
			}
			r.Snakes = append(r.Snakes, encoded)
		}
	}
	for p := range s.Food {
		r.Foods = append(r.Foods, coord(p))
	}
	return r, nil
}

func StateFromPB(s *pb.GameState, c game.Config, src netip.AddrPort) (*game.Game, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if s == nil {
		return nil, errors.New("missing game state")
	}
	ps, _, err := PlayersFromPB(s.GetPlayers(), src)
	if err != nil {
		return nil, err
	}
	g := &game.Game{Config: c, State: game.State{Order: s.GetStateOrder(), NextID: s.GetNextPlayerId(), Players: ps, Snakes: map[int32]game.Snake{}, Food: map[game.Point]struct{}{}}}
	for _, v := range s.GetSnakes() {
		sn, err := DecodeSnake(v, c)
		if err != nil {
			return nil, err
		}
		if _, ok := g.State.Snakes[sn.ID]; ok {
			return nil, errors.New("duplicate snake")
		}
		g.State.Snakes[sn.ID] = sn
	}
	for _, v := range s.GetFoods() {
		if v == nil {
			return nil, errors.New("missing food coordinate")
		}
		p := point(v)
		if _, ok := g.State.Food[p]; ok {
			return nil, errors.New("duplicate food")
		}
		g.State.Food[p] = struct{}{}
	}
	return g, g.Validate()
}

func displacement(v *pb.GameState_Coord) (game.Point, int, error) {
	if v == nil {
		return game.Point{}, 0, errors.New("missing displacement")
	}
	x, y := int64(v.GetX()), int64(v.GetY())
	if (x == 0) == (y == 0) || x == 0 && v.X != nil || y == 0 && v.Y != nil {
		return game.Point{}, 0, errors.New("invalid snake displacement")
	}
	step := game.Point{}
	n := x
	if x != 0 {
		step.X = 1
		if x < 0 {
			step.X = -1
			n = -x
		}
	} else {
		n = y
		step.Y = 1
		if y < 0 {
			step.Y = -1
			n = -y
		}
	}
	if n >= game.MaxLength {
		return game.Point{}, 0, fmt.Errorf("snake displacement exceeds %d cells", game.MaxLength-1)
	}
	return step, int(n), nil
}
