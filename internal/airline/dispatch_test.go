package airline

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The release in 1 line, as the board has it.
func TestTheReleaseInOneLine(t *testing.T) {
	r := Release{Alternate: "MKE", AlternateKM: 108, RouteMin: 121, BlockKg: 7992, TakeOffKg: 58872, MaxTakeOffKg: 70000}
	for _, c := range []struct {
		change func(*Release)
		want   string
	}{
		{func(*Release) {}, "alternate MKE 108 km (not required) · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t"},
		{func(r *Release) { r.AlternateRequired, r.AlternateWhy = true, "ceiling 1000 ft is under 2,000 ft" },
			"alternate MKE 108 km (required: ceiling 1000 ft is under 2,000 ft) · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t"},
		{func(r *Release) { r.Alternate = "" }, "no alternate · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t"},
		{func(r *Release) {
			r.Alternate, r.AlternateRequired, r.AlternateWhy = "", true, "the flight is more than 6 hours"
		},
			"no alternate (required: the flight is more than 6 hours) · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t"},
		{func(r *Release) { r.ExtraKg = 1000 }, "alternate MKE 108 km (not required) · route 121 min · fuel 7992 kg, 1000 extra · take-off 58.9 t of 70.0 t"},
		{func(r *Release) { r.ExtraKg, r.TankerKg = 1000, 3000 }, "alternate MKE 108 km (not required) · route 121 min · fuel 7992 kg, 1000 extra, 3000 for the next leg · take-off 58.9 t of 70.0 t"},
		{func(r *Release) { r.CargoLeftKg = 600 }, "alternate MKE 108 km (not required) · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t · leaves 600 kg of cargo and 0 kg of bags"},
		{func(r *Release) { r.BagsLeftKg = 400 }, "alternate MKE 108 km (not required) · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t · leaves 0 kg of cargo and 400 kg of bags"},
		{func(r *Release) { r.Over = []string{"fuel capacity by 720 kg", "take-off weight by 100 kg"} },
			"alternate MKE 108 km (not required) · route 121 min · fuel 7992 kg · take-off 58.9 t of 70.0 t · over: fuel capacity by 720 kg, take-off weight by 100 kg"},
	} {
		x := r
		c.change(&x)
		if got := x.Line(); got != c.want {
			t.Errorf("the release in 1 line is\n%q, want\n%q", got, c.want)
		}
	}
}

// deskWorld is a world with a dispatch desk that keeps what it was asked.
type deskWorld struct {
	World
	carrier string
	q       DispatchQuery
}

func (d *deskWorld) Dispatch(carrier string, q DispatchQuery) (DispatchView, error) {
	d.carrier, d.q = carrier, q
	return DispatchView{Carrier: carrier}, nil
}

// The route of the dispatch desk reads the flight and the policy to try
// from its query, and a world with no desk has no such route.
func TestTheRouteOfTheDispatchDesk(t *testing.T) {
	w := &deskWorld{}
	mux := http.NewServeMux()
	(&Server{Reg: New(0), World: w}).Routes(mux)
	get := func(path string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code
	}
	if code := get("/carrier/ua/dispatch"); code != 200 || w.carrier != "UA" || w.q != (DispatchQuery{}) {
		t.Errorf("GET /carrier/ua/dispatch: %d, the desk was asked for %s with %+v", code, w.carrier, w.q)
	}
	if code := get("/carrier/UA/dispatch?flight=ua0117&board=ord&extra=0&tanker=ON"); code != 200 || w.q.Flight != "UA0117" || w.q.Board != "ORD" || w.q.Extra == nil || *w.q.Extra != 0 || w.q.Tanker == nil || !*w.q.Tanker {
		t.Errorf("a flight and a policy to try: %d, %+v", code, w.q)
	}
	if code := get("/carrier/UA/dispatch?extra=25&tanker=off"); code != 200 || *w.q.Extra != 25 || *w.q.Tanker {
		t.Errorf("25 minutes and no fuel for the next leg: %d, %+v", code, w.q)
	}
	for _, q := range []string{"extra=many", "tanker=maybe"} {
		if code := get("/carrier/UA/dispatch?" + q); code != 400 {
			t.Errorf("GET /carrier/UA/dispatch?%s answered %d, want 400", q, code)
		}
	}
	bare := http.NewServeMux()
	(&Server{Reg: New(0), World: struct{ World }{}}).Routes(bare)
	rec := httptest.NewRecorder()
	bare.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/UA/dispatch", nil))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "no dispatch desks") {
		t.Errorf("a world with no dispatch desk answered %d %s", rec.Code, rec.Body.String())
	}
	// The 2 levers are levers of operations, each with 1 field.
	for kind, field := range map[string]string{"extrafuel": "minutes", "tanker": "policy"} {
		dept, ok := DepartmentOfAction(kind)
		var a ActionInfo
		for _, x := range Actions {
			if x.Kind == kind {
				a = x
			}
		}
		if !ok || dept != "ops" || len(a.Fields) != 1 || a.Fields[0].Name != field || a.Danger {
			t.Errorf("the lever %s is of the department %q with the fields %+v", kind, dept, a.Fields)
		}
	}
}
