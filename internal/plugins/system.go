package plugins

import (
	"context"
	"errors"
)

// ErrOff refuses every change that would fetch or run plugin code while plugins are turned off on the server.
var ErrOff = errors.New("plugins are turned off on this server")

// On reports whether the server runs plugins. A new server keeps them off until an admin turns them on.
func (m *Manager) On() bool { return m != nil && m.on.Load() }

// SetOn turns plugins on or off for the whole server. Off unloads every plugin at once and keeps them installed; on
// loads the enabled ones again and never installs anything.
func (m *Manager) SetOn(ctx context.Context, on bool) error {
	m.admin.Lock()
	defer m.admin.Unlock()
	if err := m.st.setSystem(ctx, on); err != nil {
		return err
	}
	if m.on.Swap(on) == on {
		return nil
	}
	if !on {
		m.unloadAll()
		return nil
	}
	return m.loadEnabled(ctx)
}

func (m *Manager) loadEnabled(ctx context.Context) error {
	records, err := m.st.all(ctx)
	if err != nil {
		return err
	}
	for _, r := range records {
		if !r.Enabled || r.Quarantine {
			continue
		}
		if err := m.activate(ctx, r, r.Current.wasm); err != nil {
			m.fail(r.ID, err.Error())
		}
	}
	return nil
}

func (m *Manager) unloadAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.byID))
	for id := range m.byID {
		ids = append(ids, id)
	}
	clear(m.fails)
	m.mu.Unlock()
	for _, id := range ids {
		m.unregister(id)
	}
}

func (m *Manager) requireOn() error {
	if !m.on.Load() {
		return ErrOff
	}
	return nil
}
