package ui

import (
	"strings"
	"testing"
)

// The front door and the page of the runs put text that a stranger gave
// between single quotes: their escape function escapes the apostrophe.
func TestThePagesEscapeAnApostrophe(t *testing.T) {
	for name, page := range map[string]string{"the front door": HomeHTML, "the page of the runs": RunsHTML} {
		if !strings.Contains(page, "function esc(s)") {
			t.Errorf("%s has no escape function: the test does not read the page", name)
			continue
		}
		if !strings.Contains(page, `.replace(/[&<>"']/g,`) || !strings.Contains(page, `"'":"&#39;"`) {
			t.Errorf("the escape function of %s does not escape an apostrophe", name)
		}
	}
}

// The bar has the audit of the world, and a carrier's tabs have the
// carrier's own.
func TestTheBarAndTheTabsHaveTheAudit(t *testing.T) {
	if nav := Nav("audit"); !strings.Contains(nav, `<a href="/audit" class="on" aria-current="page"`) {
		t.Errorf("the bar has no audit: %s", nav)
	}
	if tabs := CarrierTabs("UA", "audit"); !strings.Contains(tabs, `<a href="/audit/UA" class="on" aria-current="page"`) || !strings.Contains(tabs, `<a href="/ops/UA"`) {
		t.Errorf("a carrier's tabs have no audit: %s", tabs)
	}
}
