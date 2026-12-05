package plugins

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	idRe     = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*){2,}$`)
	semverRe = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?$`)
	hostRe   = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63}$`)
	keyRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
)

const (
	maxNameLen        = 60
	maxDescriptionLen = 500
	maxHosts          = 64
	maxSettings       = 16
	maxTests          = 8
)

// Validate checks a manifest the way the index CI and the server both do; the error names the field at fault.
func (m *Manifest) Validate() error {
	switch {
	case !idRe.MatchString(m.ID) || len(m.ID) > 100:
		return fmt.Errorf("id: %q is not a reverse domain name like dev.example.peertube", m.ID)
	case !semverRe.MatchString(m.Version):
		return fmt.Errorf("version: %q is not a semantic version", m.Version)
	case m.API != API && m.API != API-1 || m.API < 1:
		return fmt.Errorf("api: %d is not supported, this server speaks %d", m.API, API)
	case strings.TrimSpace(m.Name) == "" || len(m.Name) > maxNameLen:
		return fmt.Errorf("name: required, at most %d characters", maxNameLen)
	case len(m.Description) > maxDescriptionLen:
		return fmt.Errorf("description: at most %d characters", maxDescriptionLen)
	case strings.TrimSpace(m.License) == "":
		return fmt.Errorf("license: required, an SPDX identifier")
	case len(m.Capabilities) == 0:
		return fmt.Errorf("capabilities: at least one of %s", strings.Join(Capabilities, ", "))
	}
	for i, c := range m.Capabilities {
		if !slices.Contains(Capabilities, c) {
			return fmt.Errorf("capabilities[%d]: %q is unknown", i, c)
		}
	}
	if m.Homepage != "" && !strings.HasPrefix(m.Homepage, "https://") {
		return fmt.Errorf("homepage: https required")
	}
	if err := m.validateSettings(); err != nil {
		return err
	}
	for name, hosts := range map[string][]string{"fetch": m.Network.Fetch, "media": m.Network.Media, "urls": m.Network.URLs} {
		if err := m.validateHosts(name, hosts); err != nil {
			return err
		}
	}
	if len(m.Network.URLs) == 0 {
		return fmt.Errorf("network.urls: at least one host, so links can be routed to the plugin")
	}
	if len(m.Tests) > maxTests {
		return fmt.Errorf("tests: at most %d", maxTests)
	}
	for i, t := range m.Tests {
		if t.Function != FnInfo && !m.Has(t.Function) {
			return fmt.Errorf("tests[%d].function: %q is not a declared capability", i, t.Function)
		}
	}
	return nil
}

func (m *Manifest) validateSettings() error {
	if len(m.Settings) > maxSettings {
		return fmt.Errorf("settings: at most %d", maxSettings)
	}
	seen := map[string]bool{}
	for i, s := range m.Settings {
		switch {
		case !keyRe.MatchString(s.Key) || seen[s.Key]:
			return fmt.Errorf("settings[%d].key: %q must be unique, lowercase, letters, digits and _", i, s.Key)
		case strings.TrimSpace(s.Label) == "" || len(s.Label) > maxNameLen:
			return fmt.Errorf("settings[%d].label: required, at most %d characters", i, maxNameLen)
		case s.Type != SettingString && s.Type != SettingList && s.Type != SettingBool:
			return fmt.Errorf("settings[%d].type: one of string, list, bool", i)
		}
		seen[s.Key] = true
	}
	return nil
}

func (m *Manifest) validateHosts(name string, hosts []string) error {
	if len(hosts) > maxHosts {
		return fmt.Errorf("network.%s: at most %d entries", name, maxHosts)
	}
	for i, h := range hosts {
		if key, ok := strings.CutPrefix(h, "setting:"); ok {
			if s := m.setting(key); s == nil || s.Type != SettingList {
				return fmt.Errorf("network.%s[%d]: %q names no list setting", name, i, h)
			}
			continue
		}
		if h == "*" && name == "media" {
			continue
		}
		if !hostRe.MatchString(h) {
			return fmt.Errorf("network.%s[%d]: %q is not a host name or *.domain wildcard", name, i, h)
		}
	}
	return nil
}

func (m *Manifest) setting(key string) *Setting {
	for i := range m.Settings {
		if m.Settings[i].Key == key {
			return &m.Settings[i]
		}
	}
	return nil
}

func (m *Manifest) Has(capability string) bool { return slices.Contains(m.Capabilities, capability) }

func (m *Manifest) Ref() Ref { return Ref{ID: m.ID, Name: m.Name, Version: m.Version} }
