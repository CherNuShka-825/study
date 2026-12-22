package reliability

import (
	"maps"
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
	Deferred               map[int64]Pending
	LastReceived, LastSent time.Time
	HighestSent            int64
	LastSteer, LastStatus  int64
	Active                 bool
}

func (p *Peer) OutsideWindow(seq int64) bool {
	return p.HighestSent-seq >= WindowSize
}

func (p *Peer) Track(seq int64, b []byte, kind Kind, now time.Time) error {
	if p.OutsideWindow(seq) {
		return ErrOutsideWindow
	}
	var obsolete []int64
	for n, v := range p.Pending {
		if v.Kind == Join || v.Kind == Status || v.Kind == Leave {
			continue
		}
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

func (p *Peer) AwaitStatus(seq int64, data []byte, now time.Time) {
	queue := p.Pending
	if len(queue) >= MaxPending {
		if p.Deferred == nil {
			p.Deferred = make(map[int64]Pending)
		}
		queue = p.Deferred
	}
	queue[seq] = Pending{Data: data, Kind: Status, LastSent: now}
}

func (p *Peer) Defer(seq int64, data []byte, kind Kind) {
	if p.Deferred == nil {
		p.Deferred = make(map[int64]Pending)
	}
	if kind == Steer || kind == State {
		for n, v := range p.Deferred {
			if v.Kind == kind {
				delete(p.Deferred, n)
			}
		}
	}
	p.Deferred[seq] = Pending{Data: slices.Clone(data), Kind: kind}
}

func (p *Peer) Outstanding() map[int64]Pending {
	requests := maps.Clone(p.Pending)
	maps.Copy(requests, p.Deferred)
	return requests
}

func (p *Peer) HasPending(kind Kind) bool {
	for _, v := range p.Pending {
		if v.Kind == kind {
			return true
		}
	}
	for _, v := range p.Deferred {
		if v.Kind == kind {
			return true
		}
	}
	return false
}

func (p *Peer) CanReject() bool {
	return len(p.Deferred) == 0 && len(p.Pending) < MaxPending-ControlReserve
}

func (p *Peer) Deactivate() {
	p.Active = false
	clear(p.Pending)
	clear(p.Deferred)
}
