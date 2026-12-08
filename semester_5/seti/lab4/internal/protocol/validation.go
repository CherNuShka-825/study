package protocol

import (
	"errors"
	"fmt"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
)

func validateStateShape(s *pb.GameState) error {
	players := s.GetPlayers().GetPlayers()
	if len(players) < game.MinPlayers || len(players) > game.MaxPlayers {
		return fmt.Errorf("invalid player count: got %d, expected %d..%d", len(players), game.MinPlayers, game.MaxPlayers)
	}
	ids := make(map[int32]pb.PlayerStatus, len(players))
	for _, p := range players {
		id := p.GetId()
		if id <= 0 || id >= s.GetNextPlayerId() || !game.Status(p.GetStatus()).Valid() {
			return errors.New("invalid player in state")
		}
		if _, ok := ids[id]; ok {
			return errors.New("duplicate player ID")
		}
		ids[id] = p.GetStatus()
	}
	snakes := make(map[int32]bool, len(s.GetSnakes()))
	for _, sn := range s.GetSnakes() {
		id := sn.GetPlayerId()
		status, ok := ids[id]
		if !ok || status != pb.PlayerStatus_PLAYING || snakes[id] || !game.Direction(sn.GetHeadDirection()).Valid() {
			return errors.New("invalid snake owner or direction")
		}
		snakes[id] = true
		points := sn.GetPoints()
		if n := len(points); n < minSnakePoints || n > game.MaxLength {
			return fmt.Errorf("invalid snake point count: got %d, expected %d..%d", n, minSnakePoints, game.MaxLength)
		}
		if !absolutePoint(points[0]) {
			return errors.New("invalid snake head coordinates")
		}
		length := 1
		for _, v := range points[1:] {
			_, n, err := displacement(v)
			if err != nil {
				return err
			}
			length += n
			if length > game.MaxLength {
				return fmt.Errorf("snake length exceeds %d cells", game.MaxLength)
			}
		}
		if length < game.MinLength {
			return fmt.Errorf("snake length must be at least %d cells", game.MinLength)
		}
	}
	for id, status := range ids {
		if snakes[id] != (status == pb.PlayerStatus_PLAYING) {
			return errors.New("player/snake mismatch")
		}
	}
	foods := map[game.Point]bool{}
	for _, p := range s.GetFoods() {
		if !absolutePoint(p) {
			return errors.New("invalid food coordinates")
		}
		v := point(p)
		if foods[v] {
			return errors.New("duplicate food")
		}
		foods[v] = true
	}
	return nil
}

func absolutePoint(p *pb.GameState_Coord) bool {
	return p != nil && p.GetX() >= 0 && p.GetX() < game.MaxSize && p.GetY() >= 0 && p.GetY() < game.MaxSize
}
