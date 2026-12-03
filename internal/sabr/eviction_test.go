package sabr

import (
	"context"
	"testing"
	"time"
)

func usedSession(st *Store, id string, idle time.Duration) *Session {
	_, cancel := context.WithCancel(context.Background())
	s := &Session{ID: id, store: st, cancel: cancel, changed: make(chan struct{}), lastUsed: time.Now().Add(-idle)}
	st.sessions[s.ID] = s
	return s
}

func TestEvictionKeepsPlayingSessionsOverTheLimit(t *testing.T) {
	st := NewStore(Options{MaxSessions: 2})
	usedSession(st, "playing-a", 5*time.Second)
	usedSession(st, "playing-b", 10*time.Second)
	usedSession(st, "new", 0)
	st.evictOldest(1, -1, "new")
	for _, id := range []string{"playing-a", "playing-b", "new"} {
		if st.Lookup(id) == nil {
			t.Fatalf("%s was released while it was playing", id)
		}
	}
}

func TestEvictionReleasesUntakenPreparedSessionsFirst(t *testing.T) {
	st := NewStore(Options{MaxSessions: 2})
	usedSession(st, "idle", 2*time.Minute)
	preparedSession(st, "hover", "u|h", 0, 0)
	usedSession(st, "new", 0)
	st.evictOldest(1, -1, "new")
	if st.Lookup("hover") != nil {
		t.Fatal("an untaken prepared session outlived an idle one")
	}
	if st.Lookup("idle") == nil {
		t.Fatal("more sessions were released than asked")
	}
}

func TestEvictionReleasesIdleSessionsBeforePlayingOnes(t *testing.T) {
	st := NewStore(Options{MaxSessions: 2})
	usedSession(st, "paused", time.Minute)
	usedSession(st, "playing", time.Second)
	usedSession(st, "new", 0)
	st.evictOldest(1, -1, "new")
	if st.Lookup("paused") != nil || st.Lookup("playing") == nil {
		t.Fatal("eviction did not pick the idle session")
	}
}

func TestEvictionReleasesTheOldestPlayingSessionsFarAboveTheLimit(t *testing.T) {
	st := NewStore(Options{MaxSessions: 1})
	usedSession(st, "older", 20*time.Second)
	usedSession(st, "recent", time.Second)
	usedSession(st, "new", 0)
	st.evictOldest(2, 1, "new")
	if st.Lookup("older") != nil {
		t.Fatal("the store grew past twice its limit")
	}
	if st.Lookup("recent") == nil {
		t.Fatal("more playing sessions were released than needed")
	}
}
