package airline

import (
	"net/http"
	"strings"
	"testing"
)

// The pricing part of a carrier's page has the fuel part of its prices in
// 1 line, which the page reads from the carrier's economy when it is
// built and after each lever. The lever is among the levers of the
// pricing department, with the per cent and the status as its fields.
func TestTheAirlinesPageHasTheFuelPart(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).Routes(mux)
	_, _, ops := call(t, mux, "GET", "/ops/UA", "", "")
	for _, want := range []string{
		`d.key==="pricing"?"<p id='fuelfares' hidden><b>fuel in your prices</b><span></span></p>`,
		`const r=await fetch("/carrier/"+CODE+"/economy"); const d=await r.json(); const f=d&&d.fuel&&d.fuel.fares;`,
		`el.querySelector("span").textContent=f.text;`, `load(); fuelfares(); });`,
	} {
		if !strings.Contains(ops, want) {
			t.Errorf("the airline's page lacks %q", want)
		}
	}
	var lever *ActionInfo
	for i := range Actions {
		if Actions[i].Kind == "fuelfares" {
			lever = &Actions[i]
		}
	}
	if lever == nil {
		t.Fatal("the world has no lever fuelfares")
	}
	if dept, _ := DepartmentOfAction("fuelfares"); dept != "pricing" || lever.Danger || len(lever.Fields) != 2 ||
		lever.Fields[0].Name != "count" || lever.Fields[0].Type != "number" || !lever.Fields[0].Optional ||
		lever.Fields[1].Name != "status" || strings.Join(lever.Fields[1].Options, ",") != ",off,clear" || !lever.Fields[1].Optional {
		t.Errorf("the lever fuelfares is of %q with the fields %+v", dept, lever.Fields)
	}
}
