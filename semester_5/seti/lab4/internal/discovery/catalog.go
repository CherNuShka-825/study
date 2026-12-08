// Package discovery maintains the catalog of available games.
package discovery

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/limits"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
)

const (
	Interval   = time.Second
	Expiry     = 3 * time.Second
	MaxEntries = 512
)

type Key struct {
	Name     string
	Endpoint netip.AddrPort
}

type Entry struct {
	Key     Key
	Config  game.Config
	Players int
	CanJoin bool
	Updated time.Time
}

type Catalog map[Key]Entry

func (c Catalog) Update(a *pb.GameAnnouncement, src netip.AddrPort, now time.Time) error {
	if !limits.ValidEndpoint(src) {
		return fmt.Errorf("invalid announcement endpoint: %s", src)
	}
	if err := game.ValidateName(a.GetGameName(), "game name", game.MaxGameName); err != nil {
		return err
	}
	cfg, err := protocol.ConfigFromPB(a.GetConfig())
	if err != nil {
		return err
	}
	players, _, err := protocol.PlayersFromPB(a.GetPlayers(), src)
	if err != nil {
		return err
	}
	k := Key{a.GetGameName(), src}
	if _, ok := c[k]; !ok && len(c) >= MaxEntries {
		return fmt.Errorf("catalog capacity reached (maximum %d games)", MaxEntries)
	}
	c[k] = Entry{Key: k, Config: cfg, Players: len(players), CanJoin: a.GetCanJoin(), Updated: now}
	return nil
}

func (c Catalog) Prune(now time.Time) {
	for k, v := range c {
		if now.Sub(v.Updated) >= Expiry {
			delete(c, k)
		}
	}
}

func (c Catalog) List() []Entry {
	r := slices.Collect(maps.Values(c))
	slices.SortFunc(r, func(a, b Entry) int {
		if n := strings.Compare(a.Key.Name, b.Key.Name); n != 0 {
			return n
		}
		return a.Key.Endpoint.Compare(b.Key.Endpoint)
	})
	return r
}
