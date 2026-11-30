package api

import (
	"testing"

	"typetype.dev/server/internal/sabr"
)

func TestPartsStartOnTheSessionStartTime(t *testing.T) {
	times := []sabr.SegTime{{StartMs: 0}, {StartMs: 1000}, {StartMs: 2000}, {StartMs: 3000}, {StartMs: 4000}, {StartMs: 5000},
		{StartMs: 30000}, {StartMs: 60000}}
	tr := &dlTrack{size: len(times), times: times}
	dur := int64(90000)
	if got := tr.boundary(1, 2, dur); got != 8 {
		t.Fatalf("part 2 of 2 starts at sequence %d, want 8 (the first segment at or after 45 s)", got)
	}
	if got := tr.boundary(0, 2, dur); got != 1 {
		t.Fatalf("first part starts at %d", got)
	}
	if got := tr.boundary(1, 2, 0); got != 5 {
		t.Fatalf("without a duration the count split gives %d, want 5", got)
	}
}
