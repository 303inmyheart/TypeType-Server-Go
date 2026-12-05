package plugins

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
)

func BenchmarkWarmCall(b *testing.B) {
	m := loadBench(b)
	ctx := context.Background()
	for b.Loop() {
		if err := m.call(ctx, FnSearch, SearchRequest{Query: "hello"}, &SearchPage{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkColdCall(b *testing.B) {
	m := loadBench(b)
	ctx := context.Background()
	for b.Loop() {
		if err := m.call(ctx, FnSearch, SearchRequest{Query: "hello"}, &SearchPage{}); err != nil {
			b.Fatal(err)
		}
		(<-m.idle).Close(ctx)
	}
}

func BenchmarkInstanceMemory(b *testing.B) {
	m := loadBench(b)
	ctx := context.Background()
	for b.Loop() {
		before := rssKB(b)
		for range m.limits.Instances {
			p, err := m.instance(ctx)
			if err != nil {
				b.Fatal(err)
			}
			defer p.Close(ctx)
		}
		b.ReportMetric(float64(rssKB(b)-before)/float64(m.limits.Instances), "KB-RSS/instance")
	}
}

func loadBench(b *testing.B) *module {
	b.Helper()
	m, err := testRuntime(Limits{}).Load(context.Background(), fixture(b, "good"), nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { m.close(context.Background()) })
	return m
}

func rssKB(b *testing.B) int {
	f, err := os.Open("/proc/self/status")
	if err != nil {
		b.Skip("needs /proc")
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if v, ok := strings.CutPrefix(s.Text(), "VmRSS:"); ok {
			n, _ := strconv.Atoi(strings.Fields(v)[0])
			return n
		}
	}
	b.Skip("no VmRSS")
	return 0
}
