package api

import "encoding/binary"

type sidxPart struct {
	start, end int64
	seconds    float64
}

// sidxSegments is Mp4SegmentIndex.segments: the byte ranges a sidx box at indexStart lists.
func sidxSegments(h []byte, indexStart int64) [][2]int64 {
	parts := sidxTimeline(h, indexStart)
	if parts == nil {
		return nil
	}
	out := make([][2]int64, len(parts))
	for i, p := range parts {
		out[i] = [2]int64{p.start, p.end}
	}
	return out
}

// sidxTimeline reads the sidx box at indexStart: the byte range and the duration of every subsegment.
func sidxTimeline(h []byte, indexStart int64) []sidxPart {
	if indexStart < 0 || indexStart+8 > int64(len(h)) {
		return nil
	}
	b := h[indexStart:]
	size := int64(binary.BigEndian.Uint32(b))
	if string(b[4:8]) != "sidx" || size < 8 || indexStart+size > int64(len(h)) {
		return nil
	}
	p := 8
	need := func(n int) bool { return p+n <= len(b) }
	if !need(12) {
		return nil
	}
	version, timescale := b[p], binary.BigEndian.Uint32(b[p+8:])
	p += 12
	var first int64
	if version == 0 {
		if !need(8) {
			return nil
		}
		first = int64(binary.BigEndian.Uint32(b[p+4:]))
		p += 8
	} else {
		if !need(16) {
			return nil
		}
		first = int64(binary.BigEndian.Uint64(b[p+8:]))
		p += 16
	}
	if !need(4) {
		return nil
	}
	count := int(binary.BigEndian.Uint16(b[p+2:]))
	p += 4
	if count == 0 || first < 0 || len(b)-p < count*12 {
		return nil
	}
	start := indexStart + size + first
	out := make([]sidxPart, 0, count)
	for range count {
		ref := int32(binary.BigEndian.Uint32(b[p:]))
		if ref <= 0 {
			return nil
		}
		var seconds float64
		if timescale > 0 {
			seconds = float64(binary.BigEndian.Uint32(b[p+4:])) / float64(timescale)
		}
		out = append(out, sidxPart{start: start, end: start + int64(ref) - 1, seconds: seconds})
		start += int64(ref)
		p += 12
	}
	return out
}
