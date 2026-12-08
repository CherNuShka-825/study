package session

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/discovery"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/game"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/network"
	"github.com/CherNuShka-825/study/semester_5/seti/lab4/internal/reliability"
)

func (s *Session) Run(ctx context.Context) {
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	defer close(s.snapshots)
	s.publish()
	packets := s.transport.Packets()
	networkErrors := s.transport.Errors()
	for {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case p, ok := <-packets:
			if !ok {
				return
			}
			s.handlePacket(p, time.Now())
		case err, ok := <-networkErrors:
			if !ok {
				networkErrors = nil
				continue
			}
			s.warnNetwork("UDP read/setup", err, time.Now())
		case c, ok := <-s.commands:
			if !ok {
				return
			}
			s.handleUserCommand(c, time.Now())
		case d := <-s.dnsResults:
			if d.Err == nil {
				if s.course != d.Endpoint {
					s.courseLastReply = time.Time{}
				}
				s.course = d.Endpoint
				s.dirty = true
			} else {
				s.warnNetwork("course DNS", d.Err, time.Now())
			}
		case <-ticker.C:
			now := time.Now()
			if !s.courseLastReply.IsZero() && now.Sub(s.courseLastReply) >= discovery.Expiry {
				s.courseLastReply = time.Time{}
				s.dirty = true
			}
			if s.networkWarning != "" && now.Sub(s.warningAt) >= NetworkWarningInterval {
				s.networkWarning = ""
				s.dirty = true
			}
			s.timers(now)
		}
		s.runCheats(time.Now())
		if s.dirty {
			s.publish()
		}
	}
}

func (s *Session) ResolveCourse(ctx context.Context) {
	for {
		lookup, cancel := context.WithTimeout(ctx, DNSTimeout)
		ep, err := network.Resolve(lookup)
		cancel()
		select {
		case <-ctx.Done():
			return
		case s.dnsResults <- dnsResult{ep, err}:
		}
		timer := time.NewTimer(DNSInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Session) publish() {
	v := Snapshot{
		Mode: s.mode, Name: s.name, ID: s.playerID,
		Config: s.config, HasState: s.haveState,
		Games: s.catalog.List(), Course: s.course,
		CourseResponding: !s.courseLastReply.IsZero(),
		Error:            s.lastError, Warning: s.networkWarning,
		Cheats: s.cheats.Modes(), CheatReturning: s.cheats.Returning(),
	}
	if s.currentGame != nil && s.haveState {
		v.State = s.currentGame.State.Clone()
	}
	select {
	case <-s.snapshots:
	default:
	}
	select {
	case s.snapshots <- v:
	default:
	}
	s.dirty = false
}

func (s *Session) isMaster() bool {
	return s.currentGame != nil && s.haveState && s.currentGame.State.RoleID(game.Master) == s.playerID && s.playerID != 0
}

func (s *Session) key(ep netip.AddrPort) reliability.Key {
	return reliability.Key{Game: s.name, Endpoint: ep}
}

func (s *Session) peer(ep netip.AddrPort) (*reliability.Peer, bool) {
	return s.reliability.Get(s.key(ep))
}

func (s *Session) activate(ep netip.AddrPort, now time.Time) (*reliability.Peer, error) {
	p, err := s.reliability.Ensure(s.key(ep))
	if err == nil {
		if !p.Active {
			p.LastReceived = now
			p.LastSent = now
		}
		p.Active = true
	}
	return p, err
}

func (s *Session) notify(err error) {
	if err == nil {
		return
	}
	s.lastError = err.Error()
	s.log.Warn("session", "error", err)
	s.dirty = true
}

func (s *Session) warnNetwork(operation string, err error, now time.Time) {
	if err == nil {
		return
	}
	if !s.logError(operation, err, now) {
		return
	}
	s.networkWarning = fmt.Sprintf("%s: %v", operation, err)
	s.warningAt = now
	s.dirty = true
}

func (s *Session) logError(operation string, err error, now time.Time) bool {
	if last := s.lastNetworkLog[operation]; !last.IsZero() && now.Sub(last) < NetworkWarningInterval {
		return false
	}
	s.lastNetworkLog[operation] = now
	s.log.Warn(operation, "error", err)
	return true
}
