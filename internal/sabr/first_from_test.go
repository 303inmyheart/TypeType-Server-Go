package sabr

import "testing"

func held(start, dur int64) *Segment { return &Segment{StartMs: start, DurMs: dur, done: true} }

func TestFirstFromWaitsForTheSegmentBefore(t *testing.T) {
	tr := &track{segs: map[int]*Segment{12: held(60_000, 5_000), 13: held(65_000, 5_000)}, endSeq: 20}
	if _, ok := tr.firstFrom(58_000); ok {
		t.Fatal("segment 11 may still start after 58 s, so 12 cannot be the first yet")
	}
	tr.segs[11] = held(55_000, 5_000)
	if seq, ok := tr.firstFrom(58_000); !ok || seq != 12 {
		t.Fatalf("got %d %v, want 12", seq, ok)
	}
}

func TestFirstFromKeepsAMisplacedSegment(t *testing.T) {
	tr := &track{segs: map[int]*Segment{7: held(40_000, 9_000), 8: held(49_000, 2_000), 9: held(51_000, 5_000)}, endSeq: 20}
	if seq, ok := tr.firstFrom(45_000); !ok || seq != 8 {
		t.Fatalf("got %d %v, want 8", seq, ok)
	}
}

func TestFirstFromPastTheEnd(t *testing.T) {
	tr := &track{segs: map[int]*Segment{20: held(95_000, 5_000)}, endSeq: 20}
	if seq, ok := tr.firstFrom(97_000); !ok || seq != 21 {
		t.Fatalf("got %d %v, want 21", seq, ok)
	}
	if seq, ok := (&track{segs: map[int]*Segment{1: held(0, 5_000)}, endSeq: 20}).firstFrom(0); !ok || seq != 1 {
		t.Fatalf("got %d %v, want 1", seq, ok)
	}
}
