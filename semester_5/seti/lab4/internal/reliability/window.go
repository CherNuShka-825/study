package reliability

import (
	"slices"
)

type Result uint8

const (
	New Result = iota
	Duplicate
	TooOld
)

type Window struct {
	highest     int64
	responses   map[int64][]byte
	initialized bool
}

func (w *Window) Check(seq int64) (Result, []byte) {
	if w.initialized && seq < max(0, w.highest-WindowSize+1) {
		return TooOld, nil
	}
	if b, ok := w.responses[seq]; ok {
		return Duplicate, b
	}
	return New, nil
}

func (w *Window) Remember(seq int64, response []byte) {
	if result, _ := w.Check(seq); result != New {
		return
	}
	if w.responses == nil {
		w.responses = map[int64][]byte{}
	}
	if !w.initialized || seq > w.highest {
		w.highest = seq
		w.initialized = true
		for n := range w.responses {
			if n < max(0, seq-WindowSize+1) {
				delete(w.responses, n)
			}
		}
	}
	w.responses[seq] = slices.Clone(response)
}
