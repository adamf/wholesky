package sim

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A handler of the world's address can be built by 2 callers at 1 time.
//
// The world gives jetway a function that puts the world's routes on a
// handler, and jetway runs it for each handler that is built from the
// switch's API. A world that serves its console builds 1, and a test or a
// program that wants a server of its own builds another. Until 1 January
// 2027 that function also set the guards of the eye and of the fleet
// board, so 2 handlers that were built at 1 time wrote the same 2 fields:
// the race detector stopped a test of the tools on a loaded machine.
//
// The world of the laws is booted with a console, so that it builds its
// own handler, and 8 callers build a handler at 1 time. Each handler then
// answers for the world: the statistics are read with 200, and the 2
// controls that are the operator's, the clock of the eye and the circuit
// of a carrier on the fleet board, are refused with 403 without the
// world's key. Under the race detector the old code fails here.
func TestAHandlerOfTheWorldIsBuiltByTwoAtATime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, lawsManifest(), Options{Console: "127.0.0.1:0", AllowPrivatePeers: true, GDSCount: 1, IROPSInterval: time.Hour, LinkSecret: "keep", Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	handlers := make([]http.Handler, 8)
	var wg sync.WaitGroup
	for i := range handlers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			handlers[i] = s.Switch.API.Handler()
		}()
	}
	wg.Wait()
	for i, h := range handlers {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/stats/data.json", nil))
		if rec.Code != http.StatusOK {
			t.Errorf("handler %d: the statistics answer %d, want 200", i, rec.Code)
		}
		for _, control := range []string{"/eye/time", "/fleet/node/UA/link"} {
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", control, nil))
			if rec.Code != http.StatusForbidden {
				t.Errorf("handler %d: %s with no key answers %d, want 403: the control is the operator's", i, control, rec.Code)
			}
		}
	}
}
