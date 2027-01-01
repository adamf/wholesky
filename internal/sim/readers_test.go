package sim

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

// The lobby refresher and the score sampler read the world's tables on a
// timer. They start when a boot has put its carriers in place, and not
// before. With timers of 1 millisecond in place of 10 and 30 seconds,
// the boot of a small world has the 2 loops read in each millisecond of
// what is left of it. The loops start with each carrier of the world in
// the table: the small world has 6.
//
// Until 1 January 2027 the loops started in bootBase, before the
// carriers: this test then has 0 carriers at the start of the loops, and
// under the race detector it fails for the read of the table of the
// carriers while the boot writes it.
func TestTheReadersStartWhenTheTablesAreInPlace(t *testing.T) {
	wasLobby, wasScores := lobbyEvery, scoresEvery
	lobbyEvery, scoresEvery = time.Millisecond, time.Millisecond
	defer func() { lobbyEvery, scoresEvery = wasLobby, wasScores }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{GDSCount: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if len(s.Tenants) == 0 || s.readersAt != len(s.Tenants) {
		t.Fatalf("the loops that read the tables started with %d of the %d carriers in place", s.readersAt, len(s.Tenants))
	}
	// The loops have read the tables some times: the lobby has its rows.
	rows := func() int {
		s.lobby.mu.RLock()
		defer s.lobby.mu.RUnlock()
		return len(s.lobby.rows)
	}
	for wait := time.Now().Add(10 * time.Second); rows() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the lobby refresher did not read the world in 10 seconds")
		}
	}
}
