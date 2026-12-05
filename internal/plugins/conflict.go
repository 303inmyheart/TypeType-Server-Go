package plugins

import (
	"fmt"
	"slices"
	"strings"
)

// HostTakenError refuses a plugin whose links another plugin in service already owns: a link must lead to one
// plugin only, or one of the two would silently never see its links.
type HostTakenError struct {
	Host   string
	Plugin Ref
}

func (e *HostTakenError) Error() string {
	return fmt.Sprintf("links on %s already go to %s (%s): disable it first", e.Host, e.Plugin.Name, e.Plugin.ID)
}

func (m *Manager) checkLinks(id string, p Policy) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]string, 0, len(m.byID))
	for other := range m.byID {
		ids = append(ids, other)
	}
	slices.Sort(ids)
	for _, other := range ids {
		if other == id {
			continue
		}
		if host := sharedHost(p.URLs, m.byID[other].Policy().URLs); host != "" {
			return &HostTakenError{Host: host, Plugin: m.byID[other].Ref()}
		}
	}
	return nil
}

// sharedHost returns a link host both lists claim, comparing wildcards with the hosts and wildcards they cover.
func sharedHost(a, b []string) string {
	for _, x := range a {
		for _, y := range b {
			if x == y || matchHost([]string{x}, strings.TrimPrefix(y, "*")) || matchHost([]string{y}, strings.TrimPrefix(x, "*")) {
				return x
			}
		}
	}
	return ""
}
