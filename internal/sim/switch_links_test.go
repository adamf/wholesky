package sim

import (
	"strings"
	"testing"
)

// The switch has a link for each system that can dial it, and for no
// other. On 20 December 2026 the switch of a healthy world of 5 carriers
// and 3 distribution systems read "16 links, 11 up, 5 down": it kept the
// links of a second region's datalink provider, control centre and
// border agency, and of 2 distribution systems that the world did not
// start. A world on one machine has no second region.
func TestTheSwitchHasNoLinkThatNothingDials(t *testing.T) {
	names := func(o Options) string {
		shards, slots := switchLinks(o)
		var out []string
		for s := 0; s < shards; s++ {
			out = append(out, dspPeer(s), atcPeer(s), govPeer(s))
		}
		for _, sl := range slots {
			out = append(out, sl.Designator)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		what string
		opts Options
		want string
	}{
		{"one machine with 3 distribution systems", Options{GDSCount: 3}, "DSP0 ATC0 GOV0 1G 1S 1A"},
		{"one machine with 1", Options{GDSCount: 1}, "DSP0 ATC0 GOV0 1G"},
		{"one machine, the number not given: all 5", Options{}, "DSP0 ATC0 GOV0 1G 1S 1A 1V 1P"},
		// A core's regions and distribution systems are on other machines:
		// 2 regions can dial it, and the systems are the ones it names.
		{"a core with 2 named systems", Options{NoGDS: true, GDSList: []string{"1G", "1A"}}, "DSP0 ATC0 GOV0 DSP1 ATC1 GOV1 1G 1A"},
		{"a core that names none: all 5", Options{NoGDS: true}, "DSP0 ATC0 GOV0 DSP1 ATC1 GOV1 1G 1S 1A 1V 1P"},
	} {
		if got := names(c.opts); got != c.want {
			t.Errorf("%s: the switch has links for %q, want %q", c.what, got, c.want)
		}
	}
}
