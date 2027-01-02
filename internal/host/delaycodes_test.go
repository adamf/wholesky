package host

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/mvt"
	"github.com/adamf/wholesky/internal/world"
)

// A movement message has the parts of a delay with their codes. A
// departure is 85 minutes late: 45 for its late aircraft, 30 that the day
// drew with the carrier's cause, 10 for a de-icing, and no slot. The
// element DL has the 2 parts of the most minutes, "93/99/0045/0030", and
// EDL has the third, "75/0010". A part of no minutes is not sent. The
// message that is built and read again has the same parts.
func TestAMovementMessageHasThePartsOfADelay(t *testing.T) {
	dl, edl := wireDelays([]DelayCode{{CodeCarrier, 30}, {CodeAirSystem, 0}, {CodeLateAircraft, 45}, {CodeDeIcing, 10}})
	if want := []mvt.Delay{{Code: "93", Duration: "0045"}, {Code: "99", Duration: "0030"}}; !reflect.DeepEqual(dl, want) {
		t.Errorf("DL has %+v, want %+v", dl, want)
	}
	if want := []mvt.Delay{{Code: "75", Duration: "0010"}}; !reflect.DeepEqual(edl, want) {
		t.Errorf("EDL has %+v, want %+v", edl, want)
	}
	m := &mvt.Message{Kind: mvt.KindMVT, Flight: "ZZ100", Day: "26", Registration: "N1", Station: "DEN",
		AD: &mvt.TimePair{First: "1125", Second: "1137"}, EA: &mvt.ETA{Time: "1400", Airport: "SFO"}, Delays: dl, ExtraDelays: edl}
	text, err := m.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "DL93/99/0045/0030") || !strings.Contains(text, "EDL75/0010") {
		t.Errorf("the message is\n%s\nwant the elements DL93/99/0045/0030 and EDL75/0010", text)
	}
	back, err := mvt.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Delays, dl) || !reflect.DeepEqual(back.ExtraDelays, edl) {
		t.Errorf("the message read again has DL %+v and EDL %+v", back.Delays, back.ExtraDelays)
	}
	if dl, edl := wireDelays(nil); dl != nil || edl != nil {
		t.Errorf("no part gives DL %+v and EDL %+v, want none", dl, edl)
	}
	// The tenant's message: the parts that the world gives, and code 93
	// for a world that gives none. A departure on time has no element.
	out := world.Flight{Carrier: "ZZ", Number: "0100", From: "DEN", To: "SFO"}
	tn := &Tenant{delayCodes: func(world.Flight, time.Time) []DelayCode { return []DelayCode{{CodeAirSystem, 60}} }}
	if dl, edl := tn.MovementDelays(out, time.Time{}, 60); !reflect.DeepEqual(dl, []mvt.Delay{{Code: "81", Duration: "0100"}}) || edl != nil {
		t.Errorf("the tenant's message has DL %+v and EDL %+v, want the code 81 with 0100", dl, edl)
	}
	if dl, _ := (&Tenant{}).MovementDelays(out, time.Time{}, 75); !reflect.DeepEqual(dl, []mvt.Delay{{Code: "93", Duration: "0115"}}) {
		t.Errorf("with no parts the message has DL %+v, want the code 93 with 0115", dl)
	}
	if dl, edl := tn.MovementDelays(out, time.Time{}, 0); dl != nil || edl != nil {
		t.Errorf("a departure on time has DL %+v and EDL %+v, want none", dl, edl)
	}
	// What a reader has for a code.
	for code, want := range map[string]string{
		"71": ReadWeather, "75": ReadWeather, "77": ReadWeather,
		"81": ReadAirSystem, "83": ReadAirSystem, "84": ReadAirSystem, "85": ReadAirSystem, "87": ReadAirSystem, "88": ReadAirSystem, "89": ReadAirSystem,
		"93": ReadLateAircraft, "94": ReadLateCrew, "95": ReadLateCrew,
		"99": ReadCarrier, "96": ReadCarrier, "91": ReadCarrier, "41": ReadCarrier, "62": ReadCarrier, "78": ReadCarrier, "90": ReadCarrier,
	} {
		if got := CauseOfDelayCode(code); got != want {
			t.Errorf("a reader has %q for the code %s, want %q", got, code, want)
		}
	}
}
