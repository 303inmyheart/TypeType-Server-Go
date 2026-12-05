package plugins

import (
	"strings"
	"testing"
)

func TestManifestValidation(t *testing.T) {
	good := func() Manifest {
		return Manifest{ID: "dev.example.peertube", Version: "1.2.0", API: API, Name: "PeerTube", License: "GPL-3.0-only",
			Capabilities: []string{FnSearch, FnVideo}, Network: Network{Fetch: []string{"setting:instances"}, Media: []string{"*"}, URLs: []string{"setting:instances"}},
			Settings: []Setting{{Key: "instances", Label: "Instances", Type: SettingList}}}
	}
	m := good()
	if err := m.Validate(); err != nil {
		t.Fatalf("good manifest: %v", err)
	}
	cases := map[string]func(*Manifest){
		"id:":                func(m *Manifest) { m.ID = "PeerTube" },
		"version:":           func(m *Manifest) { m.Version = "1.2" },
		"api:":               func(m *Manifest) { m.API = API + 1 },
		"capabilities[0]:":   func(m *Manifest) { m.Capabilities = []string{"upload"} },
		"network.fetch[0]:":  func(m *Manifest) { m.Network.Fetch = []string{"*"} },
		"network.urls[0]:":   func(m *Manifest) { m.Network.URLs = []string{"setting:missing"} },
		"tests[0].function:": func(m *Manifest) { m.Tests = []Test{{Function: FnComments}} },
		"settings[0].type:":  func(m *Manifest) { m.Settings[0].Type = "number" },
	}
	for want, change := range cases {
		m := good()
		change(&m)
		if err := m.Validate(); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Fatalf("%s: got %v", want, err)
		}
	}
}
