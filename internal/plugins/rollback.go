package plugins

import (
	"context"
	"fmt"
	"time"
)

// watchUpdate rolls a freshly updated plugin back by itself when most of its calls fail by its own fault.
func (m *Manager) watchUpdate(p *Plugin) {
	p.mu.RLock()
	since := p.since
	p.mu.RUnlock()
	rate, n := p.stats.faultRate()
	if time.Since(since) > rollbackWindow || n < rollbackMinCalls || rate < rollbackRate {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := m.rollback(ctx, p.Ref().ID, true); err == nil {
			m.log.Error("plugin_auto_rollback", "plugin", p.Ref().ID, "from", p.Ref().Version, "faultRate", rate)
		}
	}()
}

// Rollback puts the previous version back in service; the replaced one becomes the previous version.
func (m *Manager) Rollback(ctx context.Context, id string) error {
	_, err := m.rollback(ctx, id, false)
	return err
}

func (m *Manager) rollback(ctx context.Context, id string, auto bool) (string, error) {
	m.admin.Lock()
	defer m.admin.Unlock()
	if err := m.requireOn(); err != nil {
		return "", err
	}
	r, err := m.st.get(ctx, id)
	if err != nil || r == nil {
		return "", ErrNotFound
	}
	if r.Previous == nil {
		return "", ErrNoPrevious
	}
	r.Current, *r.Previous = *r.Previous, r.Current
	if err := m.commit(ctx, r, nil, r.Current.Version); err != nil {
		return "", err
	}
	if auto {
		m.st.setState(ctx, id, true, false, fmt.Sprintf("rolled back from %s: most calls failed after the update", r.Previous.Version))
	}
	return r.Current.Version, nil
}
