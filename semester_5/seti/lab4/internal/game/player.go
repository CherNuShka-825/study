package game

import (
	"errors"
	"fmt"
	"math"
	"net/netip"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/limits"
)

type Role int32

const (
	Normal Role = iota
	Master
	Deputy
)

type Status int32

const (
	Playing Status = iota
	Viewing
)

type Kind int32

const (
	Human Kind = iota
	Robot
)

func (r Role) Valid() bool { return r >= Normal && r <= Deputy }

func (s Status) Valid() bool { return s == Playing || s == Viewing }

func (k Kind) Valid() bool { return k == Human || k == Robot }

type Player struct {
	ID       int32
	Name     string
	Endpoint netip.AddrPort
	Role     Role
	Status   Status
	Kind     Kind
	Score    int32
}

func (p Player) Validate() error {
	if err := ValidateName(p.Name, "player name", MaxPlayerName); err != nil {
		return err
	}
	if !p.Kind.Valid() {
		return errors.New("invalid player type")
	}
	if !p.Status.Valid() {
		return errors.New("invalid player status")
	}
	if !p.Role.Valid() {
		return errors.New("invalid player role")
	}
	if !limits.ValidEndpoint(p.Endpoint) {
		return fmt.Errorf("invalid player endpoint: %s", p.Endpoint)
	}
	if p.ID <= 0 || p.Score < 0 {
		return errors.New("invalid player ID or score")
	}
	return nil
}

func (g *Game) CanJoin() bool {
	if len(g.State.Players) >= MaxPlayers || g.State.NextID == math.MaxInt32 {
		return false
	}
	_, ok := g.spawn(0, false)
	return ok
}

func (g *Game) Add(name string, ep netip.AddrPort, kind Kind, status Status, role Role) (int32, error) {
	player := Player{ID: g.State.NextID, Name: name, Endpoint: ep, Kind: kind, Status: status, Role: role}
	if err := player.Validate(); err != nil {
		return 0, err
	}
	if g.State.EndpointID(ep) != 0 {
		return 0, errors.New("endpoint already registered")
	}
	if len(g.State.Players) >= MaxPlayers {
		return 0, fmt.Errorf("game is full (maximum %d participants)", MaxPlayers)
	}
	if g.State.NextID == math.MaxInt32 {
		return 0, fmt.Errorf("player ID range exhausted (maximum assignable ID %d)", math.MaxInt32-1)
	}
	id := g.State.NextID
	if status == Playing {
		if err := g.placeSnake(id); err != nil {
			return 0, err
		}
	}
	g.State.NextID++
	g.State.Players[id] = player
	g.Refill()
	return id, nil
}

func (g *Game) Remove(id int32) {
	delete(g.State.Players, id)
	delete(g.State.Snakes, id)
	g.Refill()
}

func (g *Game) SetStatus(id int32, status Status) (bool, error) {
	p, ok := g.State.Players[id]
	if !ok {
		return false, errors.New("unknown player")
	}
	if !status.Valid() {
		return false, errors.New("invalid status")
	}
	if p.Status == status {
		return false, nil
	}
	if status == Playing {
		if err := g.placeSnake(id); err != nil {
			return false, err
		}
	} else {
		delete(g.State.Snakes, id)
	}
	p.Status = status
	g.State.Players[id] = p
	g.Refill()
	return true, nil
}

func (g *Game) SetRole(id int32, role Role) {
	p, ok := g.State.Players[id]
	if !ok || !role.Valid() {
		return
	}
	p.Role = role
	g.State.Players[id] = p
}

func ValidatePlayers(players map[int32]Player) error {
	if len(players) < MinPlayers || len(players) > MaxPlayers {
		return fmt.Errorf("invalid player count: got %d, expected %d..%d", len(players), MinPlayers, MaxPlayers)
	}
	endpoints := make(map[netip.AddrPort]struct{}, len(players))
	masters, deputies := 0, 0
	for id, p := range players {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("player %d: %w", id, err)
		}
		if id != p.ID {
			return fmt.Errorf("inconsistent player ID: %d", id)
		}
		if _, ok := endpoints[p.Endpoint]; ok {
			return fmt.Errorf("duplicate player endpoint: %s", p.Endpoint)
		}
		endpoints[p.Endpoint] = struct{}{}
		switch p.Role {
		case Master:
			masters++
		case Deputy:
			deputies++
		}
	}
	if masters != 1 || deputies != min(1, len(players)-1) {
		return errors.New("invalid network topology")
	}
	return nil
}
