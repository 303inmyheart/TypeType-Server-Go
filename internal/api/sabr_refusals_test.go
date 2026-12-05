package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRefusalsBackOffAndShareOneAttempt(t *testing.T) {
	rf := newRefusals()
	now := time.Unix(1_800_000_000, 0)
	if rf.wait("v", now) != 0 {
		t.Fatal("a video never refused must not wait")
	}
	if got := rf.refused("v", now); got != refusalFirstBackoff {
		t.Fatalf("first backoff = %s", got)
	}
	if got := rf.refused("v", now.Add(time.Second)); got != refusalFirstBackoff-time.Second {
		t.Fatalf("the hold signal of the same refusal must not grow the backoff: %s", got)
	}
	if left := rf.wait("v", now.Add(time.Second)); left != 3*time.Second {
		t.Fatalf("wait = %s", left)
	}
	at := now.Add(refusalFirstBackoff)
	if !rf.holds("v", now.Add(time.Second)) || rf.holds("v", at) {
		t.Fatal("holds must follow the gate")
	}
	if rf.wait("v", at) != 0 {
		t.Fatal("the gate must open after the backoff")
	}
	if rf.wait("v", at.Add(time.Millisecond)) == 0 {
		t.Fatal("a second resume right after must wait for the shared attempt")
	}
	if got := rf.refused("v", at.Add(time.Second)); got != 2*refusalFirstBackoff {
		t.Fatalf("second backoff = %s", got)
	}
	for i := range 10 {
		rf.refused("v", at.Add(time.Duration(i+2)*refusalMaxBackoff))
	}
	if got := rf.m["v"].backoff; got != refusalMaxBackoff {
		t.Fatalf("backoff must stop at %s: %s", refusalMaxBackoff, got)
	}
	rf.refused("w", now)
	rf.accepted()
	if rf.wait("v", at) != 0 || rf.wait("w", now) != 0 {
		t.Fatal("an accepted session must release every waiting resume")
	}
	rf.refused("v", now)
	rf.played("v")
	if rf.wait("v", now) != 0 {
		t.Fatal("a played resume must forget the refusal")
	}
	var none *refusals
	none.refused("v", now)
	if none.wait("v", now) != 0 {
		t.Fatal("a server without refusals never waits")
	}
}

func TestRefusedResumeAnswersWithoutANewSession(t *testing.T) {
	s := &Server{refusals: newRefusals(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.refusals.refused("qTfJ8jgkcMs", time.Now())
	req := httptest.NewRequest(http.MethodPost, "/sabr/playback/qTfJ8jgkcMs", strings.NewReader(`{"startTimeMs":66941}`))
	req.SetPathValue("videoId", "qTfJ8jgkcMs")
	rec := httptest.NewRecorder()
	s.sabrCreate(rec, req)
	var body struct {
		Code         string `json:"code"`
		Retryable    bool   `json:"retryable"`
		StartOver    bool   `json:"startOver"`
		RetryAfterMs int    `json:"retryAfterMs"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusServiceUnavailable || body.Code != "resume_refused" || !body.Retryable || !body.StartOver {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
	if body.RetryAfterMs != 4000 || rec.Header().Get("Retry-After") != "4" {
		t.Fatalf("retry = %d %q", body.RetryAfterMs, rec.Header().Get("Retry-After"))
	}
}
