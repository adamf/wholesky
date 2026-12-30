package eye

import (
	"net/http"
	"testing"

	"github.com/adamf/wholesky/internal/ui/uitest"
	"github.com/adamf/wholesky/internal/world"
)

// The globe's page writes no HTML from a value that is not escaped, has
// no script in an attribute, and is served with a policy that runs only
// the page's own scripts. The panel of a flight shows names, service
// request codes and remarks that a person who books can write.
func TestThePageWritesNoHTMLFromData(t *testing.T) {
	mux := http.NewServeMux()
	New(&world.Manifest{}, 1).Routes(mux)
	uitest.Guard(t, "GET /eye", uitest.Served(t, mux, "/eye"))
}
