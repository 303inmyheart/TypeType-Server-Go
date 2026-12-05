package plugins

import (
	"sync"
	"time"
)

const (
	breakerFailures  = 5
	breakerCooldown  = time.Minute
	breakerMaxCool   = 15 * time.Minute
	quarantineOpens  = 5
	quarantineWindow = time.Hour
)

const (
	CircuitClosed     = "closed"
	CircuitOpen       = "open"
	CircuitHalfOpen   = "half_open"
	CircuitQuarantine = "quarantine"
)

// breaker suspends a plugin that keeps failing by its own fault, probes it again after a cooldown that doubles each
// time, and quarantines it when it opens too often: only an admin brings it back.
type breaker struct {
	mu       sync.Mutex
	state    string
	failures int
	cooldown time.Duration
	until    time.Time
	probing  bool
	opens    []time.Time
}

func newBreaker() *breaker { return &breaker{state: CircuitClosed, cooldown: breakerCooldown} }

// allow says whether a call may run now; in half open, only one probe at a time.
func (b *breaker) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case CircuitQuarantine:
		return false
	case CircuitOpen:
		if now.Before(b.until) {
			return false
		}
		b.state = CircuitHalfOpen
		fallthrough
	case CircuitHalfOpen:
		if b.probing {
			return false
		}
		b.probing = true
	}
	return true
}

// done records a call; faulty is true when the plugin itself failed. It returns true when the call quarantined it.
func (b *breaker) done(now time.Time, faulty bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	wasProbe := b.probing
	b.probing = false
	if !faulty {
		if wasProbe || b.state == CircuitHalfOpen {
			b.cooldown = breakerCooldown
		}
		b.state, b.failures = CircuitClosed, 0
		return false
	}
	b.failures++
	if b.state == CircuitClosed && b.failures < breakerFailures {
		return false
	}
	if wasProbe {
		b.cooldown = min(b.cooldown*2, breakerMaxCool)
	}
	b.state, b.until, b.failures = CircuitOpen, now.Add(b.cooldown), 0
	kept := b.opens[:0]
	for _, t := range b.opens {
		if now.Sub(t) < quarantineWindow {
			kept = append(kept, t)
		}
	}
	b.opens = append(kept, now)
	if len(b.opens) >= quarantineOpens {
		b.state = CircuitQuarantine
		return true
	}
	return false
}

func (b *breaker) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state, b.failures, b.cooldown, b.probing, b.opens = CircuitClosed, 0, breakerCooldown, false, nil
}

func (b *breaker) snapshot(now time.Time) (string, time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == CircuitOpen && !now.Before(b.until) {
		return CircuitHalfOpen, time.Time{}
	}
	return b.state, b.until
}
