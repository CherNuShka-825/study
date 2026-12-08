package reliability

import (
	"slices"
	"time"
)

type Kind uint8

const (
	Control Kind = iota
	Steer
	State
	Ping
	Join
	Leave
	Status
	Role
	Error
)

type Pending struct {
	Data     []byte
	LastSent time.Time
	Kind     Kind
}

type Peer struct {
	Window                 Window
	Pending                map[int64]Pending
	LastReceived, LastSent time.Time
	HighestSent            int64
	LastSteer, LastStatus  int64
	Active                 bool
}

func (p *Peer) Track(seq int64, b []byte, kind Kind, now time.Time) error {
	if p.HighestSent-seq >= WindowSize {
		return ErrOutsideWindow
	}
	var obsolete []int64
	for n, v := range p.Pending {
		if seq-n >= WindowSize || (n <= seq && (kind == Steer || kind == State) && v.Kind == kind) {
			obsolete = append(obsolete, n)
		}
	}
	if len(p.Pending)-len(obsolete) >= MaxPending {
		return ErrPendingCapacity
	}
	for _, n := range obsolete {
		delete(p.Pending, n)
	}
	p.Pending[seq] = Pending{slices.Clone(b), now, kind}
	p.HighestSent = max(p.HighestSent, seq)
	return nil
}

func (p *Peer) Ack(seq int64) { delete(p.Pending, seq) }

func (p *Peer) HasPending(kind Kind) bool {
	for _, v := range p.Pending {
		if v.Kind == kind {
			return true
		}
	}
	return false
}

func (p *Peer) CanReject() bool { return len(p.Pending) < MaxPending-ControlReserve }

func (p *Peer) Deactivate() { p.Active = false; clear(p.Pending) }
