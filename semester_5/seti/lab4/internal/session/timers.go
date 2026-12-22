package session

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/discovery"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/protocol/pb"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) timers(now time.Time) {
	before := len(s.catalog)
	s.catalog.Prune(now)
	if len(s.catalog) != before {
		s.dirty = true
	}
	searching := s.mode == Recovering
	if s.mode == Connecting && s.playerID == 0 {
		p, ok := s.peer(s.master)
		searching = !ok || now.Sub(p.LastReceived) >= discovery.Interval
		if now.Sub(s.joinStart) >= JoinTimeout {
			searching = true
			s.mode = Recovering
			s.recoveryStart = now
			s.buffered = nil
			if ok {
				p.Deactivate()
			}
			s.dirty = true
		}
	}
	if (s.mode == Menu && s.browsing || searching) && now.Sub(s.lastDiscover) >= discovery.Interval {
		s.lastDiscover = now
		s.discover(s.course, now)
	}
	if s.mode == Menu {
		return
	}
	if searching {
		if s.mode == Recovering && now.Sub(s.recoveryStart) >= discovery.Expiry {
			s.finish(fmt.Errorf("no replacement game announcement within %s", discovery.Expiry))
			return
		}
		var latest discovery.Entry
		for _, e := range s.catalog.List() {
			if e.Key.Name != s.name || e.Key.Endpoint == s.master || !e.Updated.After(s.failedJoins[e.Key.Endpoint]) {
				continue
			}
			if e.Updated.After(latest.Updated) {
				latest = e
			}
		}
		if latest.Key.Endpoint.IsValid() {
			s.startJoin(latest.Key, now, true)
			return
		}
		if s.mode == Recovering {
			return
		}
	}
	if s.mode == Connecting {
		if s.playerID != 0 && !s.haveConfig && now.Sub(s.joinStart) >= JoinTimeout {
			s.finish(fmt.Errorf("join/configuration timeout after %s", JoinTimeout))
			return
		}
		if !s.readySince.IsZero() && !s.haveState && now.Sub(s.readySince) >= game.MaxDelay+reliability.Timeout {
			s.finish(fmt.Errorf("initial state timeout after %s", game.MaxDelay+reliability.Timeout))
			return
		}
		if s.playerID != 0 && !s.haveConfig && now.Sub(s.lastConfig) >= ConfigInterval {
			s.lastConfig = now
			s.discover(s.master, now)
		}
	}
	if s.mode == Leaving && now.Sub(s.leaveStarted) >= reliability.Timeout {
		s.finish(nil)
		return
	}
	if s.isMaster() {
		if s.mode == Playing {
			changed := false
			for _, id := range s.currentGame.State.IDs() {
				if id == s.playerID {
					continue
				}
				ep := s.currentGame.State.Players[id].Endpoint
				p, ok := s.peer(ep)
				if !ok || now.Sub(p.LastReceived) >= reliability.Timeout {
					s.remove(id)
					changed = true
				}
			}
			if changed {
				s.assignDeputy()
				s.publishState(now, true)
				s.notifyRoles(now)
			}
			if s.mode == Menu {
				return
			}
			if !now.Before(s.nextTick) {
				s.currentGame.Tick(s.directions)
				clear(s.directions)
				s.nextTick = s.nextTick.Add(s.config.Delay)
				if !s.nextTick.After(now) {
					s.nextTick = now.Add(s.config.Delay)
				}
				s.publishState(now, true)
			}
			if s.mode == Menu {
				return
			}
			if now.Sub(s.lastAnnounce) >= discovery.Interval {
				s.announce(now, netip.AddrPort{})
			}
		}
	} else if s.playerID != 0 && (s.mode == Playing || s.mode == Connecting || s.mode == Leaving) {
		if p, ok := s.peer(s.master); !ok || now.Sub(p.LastReceived) >= reliability.Timeout {
			if s.mode == Leaving {
				s.finish(nil)
				return
			}
			if !s.haveState {
				s.finish(fmt.Errorf("MASTER unavailable during join (no messages for %s)", reliability.Timeout))
				return
			}
			if s.currentGame.State.RoleID(game.Deputy) == s.playerID || s.assignedDeputy {
				s.promote(now, 0)
			} else {
				s.switchMaster(now)
			}
		}
	}
	if s.mode == Menu {
		return
	}
	for k, p := range s.reliability.Peers {
		if k.Game != s.name {
			continue
		}
		s.retryPending(k.Endpoint, p, now)
		if s.mode == Menu {
			return
		}
		if !p.Active {
			continue
		}
		if now.Sub(p.LastSent) < reliability.PingInterval || s.playerID == 0 || p.HasPending(reliability.Ping) {
			continue
		}
		var receiver int32
		if s.isMaster() {
			receiver = s.currentGame.State.EndpointID(k.Endpoint)
		} else if k.Endpoint == s.master {
			receiver = s.masterID
		}
		if receiver == 0 {
			continue
		}
		m := s.message(receiver)
		if m == nil {
			return
		}
		m.Type = &pb.GameMessage_Ping{Ping: &pb.GameMessage_PingMsg{}}
		s.send(m, k.Endpoint, reliability.Ping, now)
		if s.mode == Menu {
			return
		}
	}
}

func (s *Session) retryPending(endpoint netip.AddrPort, peer *reliability.Peer, now time.Time) {
	for _, seq := range slices.Sorted(maps.Keys(peer.Deferred)) {
		v := peer.Deferred[seq]
		if v.Kind == reliability.Status && peer.OutsideWindow(seq) {
			if now.Sub(v.LastSent) >= s.config.Delay+reliability.Timeout {
				delete(peer.Deferred, seq)
				s.notify(fmt.Errorf("status change could not be confirmed"))
			}
			continue
		}
		if err := peer.Track(seq, v.Data, v.Kind, now); err != nil {
			break
		}
		delete(peer.Deferred, seq)
		if !s.write(v.Data, endpoint, now) {
			break
		}
	}
	for _, seq := range slices.Sorted(maps.Keys(peer.Pending)) {
		pending := peer.Pending[seq]
		if !peer.Active && (pending.Kind != reliability.Error || now.Sub(peer.LastReceived) >= reliability.Timeout) {
			delete(peer.Pending, seq)
			continue
		}
		if peer.OutsideWindow(seq) {
			switch pending.Kind {
			case reliability.Join:
				peer.Ack(seq)
				s.sendJoin(now, false)
				return
			case reliability.Leave:
				s.finish(nil)
				return
			case reliability.Status:
				if now.Sub(pending.LastSent) >= s.config.Delay+reliability.Timeout {
					peer.Ack(seq)
					s.notify(fmt.Errorf("status change could not be confirmed"))
				}
			}
			continue
		}
		if now.Sub(pending.LastSent) < reliability.RetryInterval {
			continue
		}
		pending.LastSent = now
		peer.Pending[seq] = pending
		if !s.write(pending.Data, endpoint, now) {
			break
		}
	}
}
