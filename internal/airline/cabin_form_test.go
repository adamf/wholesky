package airline

import (
	"sort"
	"strings"
	"testing"
)

// The form of each lever that takes a cabin offers the 4 cabins.
//
// A lever names a cabin with `class`: Y, W, C or F. The world takes each
// of them. The forms of `capacity` and `brand` on a carrier's page had Y,
// C and F, so a person could not hold the limit of premium economy or
// set a step of its ladder from the page. A model's tool had no such
// list and could. Found on 27 December 2026 by a reader of the page.
func TestTheFormOfALeverWithACabinHasThe4Cabins(t *testing.T) {
	forms := 0
	for _, a := range Actions {
		for _, f := range a.Fields {
			if f.Name != "class" || f.Label != "cabin" {
				continue
			}
			forms++
			var got []string
			for _, o := range f.Options {
				if o != "" {
					got = append(got, o)
				}
			}
			sort.Strings(got)
			if strings.Join(got, " ") != "C F W Y" {
				t.Errorf("the form of %s offers the cabins %v; want Y, W, C and F", a.Kind, f.Options)
			}
		}
	}
	if forms != 3 {
		t.Errorf("%d levers have a cabin in their form; want 3: capacity, strategy and brand", forms)
	}
}
