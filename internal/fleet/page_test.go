package fleet

import (
	"net/http"
	"testing"

	"github.com/adamf/wholesky/internal/ui/uitest"
)

// The page of the systems writes no HTML from a value that is not
// escaped, has no script in an attribute, and is served with a policy
// that runs only the page's own scripts.
func TestThePageWritesNoHTMLFromData(t *testing.T) {
	mux := http.NewServeMux()
	New().Routes(mux)
	uitest.Guard(t, "GET /fleet", uitest.Served(t, mux, "/fleet"))
}
