package protocol

import (
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/limits"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
)

func ConfigToPB(c game.Config) *pb.GameConfig {
	return &pb.GameConfig{Width: new(int32(c.Width)), Height: new(int32(c.Height)), FoodStatic: new(int32(c.Food)), StateDelayMs: new(int32(c.Delay / time.Millisecond))}
}

func ConfigFromPB(p *pb.GameConfig) (game.Config, error) {
	if p == nil {
		return game.Config{}, errors.New("missing config")
	}
	c := game.Config{Width: int(p.GetWidth()), Height: int(p.GetHeight()), Food: int(p.GetFoodStatic()), Delay: time.Duration(p.GetStateDelayMs()) * time.Millisecond}
	return c, c.Validate()
}

func PlayersToPB(s game.State, self int32) *pb.GamePlayers {
	r := &pb.GamePlayers{}
	for _, id := range s.IDs() {
		p := s.Players[id]
		v := &pb.GamePlayer{Name: new(p.Name), Id: new(id), Role: new(pb.NodeRole(p.Role)), Status: new(pb.PlayerStatus(p.Status)), Type: new(pb.PlayerType(p.Kind)), Score: new(p.Score)}
		if id != self {
			v.IpAddress = new(p.Endpoint.Addr().String())
			v.Port = new(int32(p.Endpoint.Port()))
		}
		r.Players = append(r.Players, v)
	}
	return r
}

func PlayersFromPB(p *pb.GamePlayers, src netip.AddrPort) (map[int32]game.Player, int32, error) {
	if p == nil {
		return nil, 0, errors.New("missing players")
	}
	if len(p.Players) < game.MinPlayers || len(p.Players) > game.MaxPlayers {
		return nil, 0, fmt.Errorf("invalid player count: got %d, expected %d..%d", len(p.Players), game.MinPlayers, game.MaxPlayers)
	}
	r := map[int32]game.Player{}
	var sender int32
	for _, v := range p.Players {
		if v == nil {
			return nil, 0, errors.New("nil player")
		}
		id := v.GetId()
		if _, ok := r[id]; ok {
			return nil, 0, errors.New("duplicate player id")
		}
		var ep netip.AddrPort
		if v.IpAddress == nil && v.Port == nil {
			if sender != 0 {
				return nil, 0, errors.New("multiple omitted endpoints")
			}
			sender = id
			ep = src
		} else {
			a, err := netip.ParseAddr(v.GetIpAddress())
			if err != nil || !a.Is4() || a.String() != v.GetIpAddress() {
				return nil, 0, errors.New("invalid IPv4 address")
			}
			if v.GetPort() < limits.MinUDPPort || v.GetPort() > limits.MaxUDPPort {
				return nil, 0, fmt.Errorf("invalid UDP port: got %d, expected %d..%d", v.GetPort(), limits.MinUDPPort, limits.MaxUDPPort)
			}
			ep = netip.AddrPortFrom(a, uint16(v.GetPort()))
		}
		player := game.Player{ID: id, Name: v.GetName(), Endpoint: ep, Role: game.Role(v.GetRole()), Status: game.Status(v.GetStatus()), Kind: game.Kind(v.GetType()), Score: v.GetScore()}
		r[id] = player
	}
	if err := game.ValidatePlayers(r); err != nil {
		return nil, 0, err
	}
	if sender == 0 || r[sender].Role != game.Master {
		return nil, 0, errors.New("missing MASTER sender endpoint")
	}
	return r, sender, nil
}
