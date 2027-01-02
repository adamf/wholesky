package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/transport"
	"github.com/adamf/wholesky/internal/world"
)

// Two worlds join: each with its own carriers, distribution systems and
// switch, the second told at boot where the first is. The handshake trunks
// the switches, routes each world's subscribers down the trunk, and hands
// each world the other's flights to sell. A seat sold by the second world's
// distribution system on the first world's carrier crosses the trunk and
// lands in that carrier's book.
func TestTwoWorldsJoinAndSellEachOthersFlights(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mA := smallWorld(t)
	mB, err := world.Compile(world.CompileOptions{DataDir: "../../data", Seed: 2, Countries: []string{"Spain", "Italy", "Netherlands"}, MaxCarriers: 3})
	if err != nil {
		t.Fatal(err)
	}
	// A designator is an address: the worlds' carriers must not overlap.
	inA := map[string]bool{}
	for _, c := range mA.Carriers {
		inA[c.Designator] = true
	}
	var keep []world.Carrier
	for _, c := range mB.Carriers {
		if !inA[c.Designator] {
			keep = append(keep, c)
		}
	}
	mB.Carriers = keep
	var flights []world.Flight
	for _, f := range mB.Flights {
		for _, c := range keep {
			if f.Carrier == c.Designator {
				flights = append(flights, f)
			}
		}
	}
	mB.Flights = flights
	if len(mB.Carriers) == 0 || len(mB.Flights) == 0 {
		t.Skip("no disjoint second world in the vendored data")
	}

	aAddr, bAddr := freeAddr(t), freeAddr(t)
	a, err := Boot(ctx, mA, Options{Log: log, AllowPrivatePeers: true, Console: aAddr, WorldName: "alpha", PublicURL: "http://" + aAddr})
	if err != nil {
		t.Fatalf("world alpha: %v", err)
	}
	defer a.Stop()
	b, err := Boot(ctx, mB, Options{Log: log, AllowPrivatePeers: true, Console: bAddr, WorldName: "bravo", WorldCode: "1Z", WorldCity: "MAD",
		PublicURL: "http://" + bAddr, PeerWorlds: []string{"http://" + aAddr}})
	if err != nil {
		t.Fatalf("world bravo: %v", err)
	}
	// Bravo stops 1 time: at the end, or before it says hello again.
	stopBravo := sync.OnceFunc(b.Stop)
	defer stopBravo()

	// The trunk comes up on both sides, named for the other world's switch.
	deadline := time.Now().Add(60 * time.Second)
	for {
		aSees, bSees := strings.Join(a.Switch.LivePeers(), ","), strings.Join(b.Switch.LivePeers(), ",")
		live := func(list, code string) bool {
			for _, p := range strings.Split(list, ",") {
				if p == code {
					return true
				}
			}
			return false
		}
		if live(aSees, "1Z") && live(bSees, "1X") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the worlds never trunked: alpha sees %s; bravo sees %s", aSees, bSees)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Each world knows the other's carriers and flights.
	cA := mA.Carriers[1].Designator // the EDIFACT carrier of the small world
	cB := mB.Carriers[0].Designator
	deadline = time.Now().Add(90 * time.Second)
	for {
		_, okA := b.foreignCarrier(cA)
		_, okB := a.foreignCarrier(cB)
		if okA && okB && len(b.foreignFlights(cA)) > 0 && len(a.foreignFlights(cB)) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the worlds never learned each other's flights: bravo knows %s %v with %d flights, alpha knows %s %v with %d flights", cA, okA, len(b.foreignFlights(cA)), cB, okB, len(a.foreignFlights(cB)))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(a.Worlds()) != 1 || len(b.Worlds()) != 1 {
		t.Errorf("worlds: alpha %v bravo %v", a.Worlds(), b.Worlds())
	}

	// Each lobby lists the other world's carriers, labelled, and a seat's
	// request for one of them is answered by that world. Two worlds that
	// have both just started must not wait on each other for it: each
	// asked the other for its rows before answering, and the answer took
	// the twenty seconds of the request's timeout.
	deadline = time.Now().Add(8 * time.Second)
	for {
		found := false
		for _, c := range (seatWorld{a}).Carriers() {
			if c.Code == cB && c.World == "bravo" {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("alpha's lobby never listed bravo's %s", cB)
		}
		time.Sleep(200 * time.Millisecond)
	}
	mux := http.NewServeMux()
	a.airlineSrv.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/"+cB+"/state", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"carrier":"`+cB+`"`) {
		t.Fatalf("alpha did not forward a seat's request to bravo: %d %s", rec.Code, rec.Body.String()[:min(200, len(rec.Body.String()))])
	}

	// Bravo's distribution system sells a seat on alpha's carrier; the sell
	// crosses the trunk, alpha's tenant books it, the reply crosses back.
	fA := b.foreignFlights(cA)[0]
	res, err := b.Book(ctx, fA, "Y", 0, "TWOWORLDS")
	if err != nil {
		t.Fatalf("book across worlds: %v", err)
	}
	deadline = time.Now().Add(60 * time.Second)
	for {
		recs, _ := a.Tenants[cA].Store.ListPNRs(ctx, 1000)
		found := false
		for _, r := range recs {
			for _, p := range r.Passengers {
				if strings.EqualFold(p.Surname, "TWOWORLDS") {
					found = true
				}
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the booking %s never reached alpha's %s", res.PNR.RecordLocator, cA)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// And the other way: alpha sells bravo's carrier.
	fB := a.foreignFlights(cB)[0]
	res, err = a.Book(ctx, fB, "Y", 0, "BACKAGAIN")
	if err != nil {
		t.Fatalf("book back across worlds: %v", err)
	}
	deadline = time.Now().Add(60 * time.Second)
	for {
		recs, _ := b.Tenants[cB].Store.ListPNRs(ctx, 1000)
		found := false
		for _, r := range recs {
			for _, p := range r.Passengers {
				if strings.EqualFold(p.Surname, "BACKAGAIN") {
					found = true
				}
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the booking %s never reached bravo's %s", res.PNR.RecordLocator, cB)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Bravo restarts and says hello again with a new token: alpha's trunk
	// peer must take the new one, or bravo never comes back.
	var bHello worldHello
	a.foreignMu.RLock()
	bHello = a.foreign["1Z"].Hello
	a.foreignMu.RUnlock()
	bHello.Token = "after-a-restart"
	// While bravo's trunk is up, a hello with bravo's code and another
	// token is not bravo's: alpha does not give the trunk to it
	// (rehello_test.go). Bravo stops, as for a restart, and its trunk
	// goes down. Then alpha takes the new token.
	if err := a.joinWorld(ctx, bHello, true); err == nil {
		t.Fatal("alpha took a new token for bravo's trunk while the trunk was up")
	}
	stopBravo()
	if !liveOnSwitch(a, "1Z", false, 20*time.Second) {
		t.Fatal("bravo's trunk is still up on alpha 20 s after bravo stopped")
	}
	if err := a.joinWorld(ctx, bHello, true); err != nil {
		t.Fatalf("re-join: %v", err)
	}
	upCh := make(chan struct{}, 1)
	rectx, recancel := context.WithCancel(ctx)
	cl := &transport.Client{Addr: a.Switch.Addr("link-net"), Framer: transport.DefaultFramer(), Log: log,
		Hello:     transport.Hello{Peer: "1Z", Role: "switch", Format: "typeb", Token: "after-a-restart"},
		OnMessage: func(context.Context, string, []byte) error { return nil },
		OnUp: func() {
			select {
			case upCh <- struct{}{}:
			default:
			}
		}}
	go cl.Run(rectx)
	select {
	case <-upCh:
	case <-time.After(10 * time.Second):
		t.Fatal("alpha did not take bravo's new token")
	}
	recancel()
}

// A peer machine told of a joined world by its core takes the other
// world's carriers as sellable without a switch of its own.
func TestShardWorldTakesAJoinedWorld(t *testing.T) {
	s := bootWorld(t, Options{})
	h := worldHello{Name: "charlie", Code: "1C", SwitchTTY: "XCHDD1C", Watcher: "MIADD1G",
		Carriers: []world.Carrier{{Designator: "ZQ", TTYAddress: "MIARMZQ", Format: "typeb"}}}
	body, _ := json.Marshal(h)
	rec := httptest.NewRecorder()
	s.serveShardWorld(rec, httptest.NewRequest("POST", "/shard/world", bytes.NewReader(body)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("shard world: %d", rec.Code)
	}
	if name, ok := s.foreignCarrier("ZQ"); !ok || name != "charlie" {
		t.Errorf("ZQ not taken as charlie's: %q %v", name, ok)
	}
	if s.GDS.Peer("ZQ") == nil {
		t.Error("the distribution system has no peer for the joined carrier")
	}
}

// A world asks another for its schedule 3 times before it gives up, and an
// answer that is not the schedule is an error. The first server answers
// 503 twice and then with a schedule of 1 flight: the third asking has it.
// The second answers 200 with a page of text, and the third 404 with a
// body that would read as an empty schedule: neither is taken for a
// schedule with no flights. Before this, 1 failed fetch left 2 joined
// worlds that knew each other's carriers and none of their flights.
func TestAWorldAsksAgainForAnotherWorldsSchedule(t *testing.T) {
	was := manifestRetry
	manifestRetry = 10 * time.Millisecond
	defer func() { manifestRetry = was }()
	asked := 0
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path != "/world/manifest.json" {
			t.Errorf("the world was asked for %s", r.URL.Path)
		}
		if asked < 3 {
			http.Error(w, "the world is starting", http.StatusServiceUnavailable)
			return
		}
		json.NewEncoder(w).Encode(world.Manifest{Flights: []world.Flight{{Carrier: "AZ", Number: "0001", From: "FCO", To: "LIN"}}}) //nolint:errcheck
	}))
	defer busy.Close()
	m, err := fetchManifest(context.Background(), busy.URL+"/")
	if err != nil || m == nil || len(m.Flights) != 1 || asked != 3 {
		t.Errorf("a world that answers at the third asking: %+v after %d askings, %v", m, asked, err)
	}
	for name, answer := range map[string]http.HandlerFunc{
		"a page of text": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>not here</html>") },
		"404":            func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound); fmt.Fprint(w, "{}") },
	} {
		srv := httptest.NewServer(answer)
		if m, err := fetchManifest(context.Background(), srv.URL); err == nil {
			t.Errorf("%s was taken for a schedule of %d flights", name, len(m.Flights))
		}
		srv.Close()
	}
}
