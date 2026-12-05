package plugins

import (
	"slices"
	"sync"
	"time"
)

const latencySamples = 256

// Failure is the last error a plugin produced, as admins see it.
type Failure struct {
	At        int64  `json:"at"`
	Function  string `json:"function"`
	Argument  string `json:"argument"`
	Code      string `json:"code"`
	Source    string `json:"source"`
	Detail    string `json:"detail"`
	RequestID string `json:"requestId"`
}

type Stats struct {
	Calls     int64            `json:"calls"`
	Errors    int64            `json:"errors"`
	ByCode    map[string]int64 `json:"byCode"`
	P50Ms     int64            `json:"p50Ms"`
	P95Ms     int64            `json:"p95Ms"`
	LastError *Failure         `json:"lastError"`
}

type metrics struct {
	mu     sync.Mutex
	calls  int64
	errors int64
	byCode map[string]int64
	lat    []int64
	next   int
	last   *Failure
	recent []bool
}

func newMetrics() *metrics { return &metrics{byCode: map[string]int64{}} }

func (m *metrics) record(d time.Duration, f *Failure) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	ms := d.Milliseconds()
	if len(m.lat) < latencySamples {
		m.lat = append(m.lat, ms)
	} else {
		m.lat[m.next] = ms
		m.next = (m.next + 1) % latencySamples
	}
	faulty := f != nil && f.Source == SourcePlugin
	if f != nil {
		m.errors++
		m.byCode[f.Code]++
		m.last = f
	}
	m.recent = append(m.recent, faulty)
	if len(m.recent) > 50 {
		m.recent = m.recent[1:]
	}
}

// faultRate is the share of the last calls the plugin failed by its own fault, and how many calls it covers.
func (m *metrics) faultRate() (float64, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.recent) == 0 {
		return 0, 0
	}
	n := 0
	for _, f := range m.recent {
		if f {
			n++
		}
	}
	return float64(n) / float64(len(m.recent)), len(m.recent)
}

func (m *metrics) snapshot() Stats {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Stats{Calls: m.calls, Errors: m.errors, ByCode: map[string]int64{}, LastError: m.last}
	for k, v := range m.byCode {
		s.ByCode[k] = v
	}
	if len(m.lat) > 0 {
		sorted := slices.Clone(m.lat)
		slices.Sort(sorted)
		s.P50Ms = sorted[len(sorted)/2]
		s.P95Ms = sorted[min(len(sorted)-1, len(sorted)*95/100)]
	}
	return s
}
