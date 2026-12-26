package airline

import (
	"strings"
	"testing"
)

// A person orders a service for some days of the week from the page, as
// a model does with the lever: the form of the lever has a field for the
// days. The page builds a lever's form from its fields, and the lever's
// form had no days.
func TestTheFormOfAnOrderHasTheDays(t *testing.T) {
	for _, a := range Actions {
		if a.Kind != "grow" {
			continue
		}
		var days *Field
		for i := range a.Fields {
			if a.Fields[i].Name == "days" {
				days = &a.Fields[i]
			}
		}
		if days == nil || !days.Optional || days.Hint != "13457" {
			t.Errorf("the form of an order has the days field %+v, want one that can be left empty", days)
		}
		if !strings.Contains(a.About, "refuses days") {
			t.Error("the lever does not say that a world with no calendar refuses days")
		}
		return
	}
	t.Fatal("no lever to order a service")
}
