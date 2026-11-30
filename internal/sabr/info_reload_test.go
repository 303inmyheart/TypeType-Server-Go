package sabr

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefusedReloadDropsTheCachedSession(t *testing.T) {
	var sessions atomic.Int32
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Error(w, `{"error":"YouTube MWEB player response is UNPLAYABLE: Video unavailable"}`, http.StatusInternalServerError)
			return
		}
		sessions.Add(1)
		expire := time.Now().Add(6 * time.Hour).Unix()
		fmt.Fprintf(w, `{"serverAbrStreamingUrl":"https://rr1.googlevideo.com/videoplayback?expire=%d"}`, expire)
	}))
	defer token.Close()
	tk := NewToken(token.URL)
	ctx := context.Background()
	if _, err := tk.Info(ctx, "v"); err != nil {
		t.Fatal(err)
	}
	if _, err := tk.Info(ctx, "v"); err != nil || sessions.Load() != 1 {
		t.Fatalf("second ask should reuse the session, got %d calls, err %v", sessions.Load(), err)
	}
	if _, err := tk.Reload(ctx, "v", "params"); err == nil {
		t.Fatal("the reload should fail")
	}
	if _, err := tk.Info(ctx, "v"); err != nil || sessions.Load() != 2 {
		t.Fatalf("after a refused reload the next ask should fetch a new session, got %d calls, err %v", sessions.Load(), err)
	}
}
