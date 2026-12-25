package airline

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// flows is a world with a flow desk for 1 carrier.
type flows struct{ plain }

func (flows) Flow(carrier string) (any, bool) {
	if carrier != "UA" {
		return nil, false
	}
	return map[string]any{"carrier": "UA", "pos": 660}, true
}

// A carrier's flow desk is the carrier's to read. A carrier that is not
// on this machine, and a world that keeps no plan of the day, each answer
// 404 and say which.
func TestTheFlowDeskOfACarrierIsServed(t *testing.T) {
	get := func(w World, path string) (int, map[string]any) {
		mux := http.NewServeMux()
		(&Server{World: w, Reg: New(0)}).Routes(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]any
		json.Unmarshal(rec.Body.Bytes(), &body) //nolint:errcheck
		return rec.Code, body
	}
	if code, body := get(flows{}, "/carrier/ua/flow"); code != 200 || body["carrier"] != "UA" || body["pos"] != float64(660) {
		t.Errorf("the desk of UA: %d %v", code, body)
	}
	if code, body := get(flows{}, "/carrier/DL/flow"); code != 404 || body["error"] != "no carrier DL on this machine" {
		t.Errorf("the desk of DL: %d %v", code, body)
	}
	if code, body := get(plain{}, "/carrier/UA/flow"); code != 404 || body["error"] != "this world keeps no plan of the day" {
		t.Errorf("a world that keeps no plan of the day: %d %v", code, body)
	}
}
