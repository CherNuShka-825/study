package reliability

import (
	"fmt"
	"math"
)

type Store struct {
	next  int64
	Peers map[Key]*Peer
}

func NewStore() *Store { return &Store{Peers: map[Key]*Peer{}} }

func (s *Store) Sequence() (int64, error) {
	if s.next == math.MaxInt64 {
		return 0, fmt.Errorf("msg_seq exhausted (maximum counter %d)", math.MaxInt64)
	}
	n := s.next
	s.next++
	return n, nil
}

func (s *Store) Get(k Key) (*Peer, bool) { p, ok := s.Peers[k]; return p, ok }

func (s *Store) Ensure(k Key) (*Peer, error) {
	if p, ok := s.Get(k); ok {
		return p, nil
	}
	if len(s.Peers) >= MaxPeers {
		return nil, fmt.Errorf("peer cache capacity reached (maximum %d endpoints)", MaxPeers)
	}
	p := &Peer{Pending: map[int64]Pending{}, LastSteer: -1, LastStatus: -1}
	s.Peers[k] = p
	return p, nil
}
