package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/airline"
)

// skycheck -audit reads the saved audit of a world and says whether its
// chain holds. A file of 3 records holds, and the command exits with 0.
// With the second record changed the chain breaks at line 2, and the
// command says so and exits with 1. A file that is not there is 2.
func TestTheCommandChecksASavedAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json.audit")
	a := airline.NewAudit()
	if err := a.Open(path); err != nil {
		t.Fatal(err)
	}
	for _, mult := range []string{"×0.95", "×0.90", "×0.85"} {
		a.Add(airline.AuditRecord{Carrier: "UA", Holder: "Riley", Kind: airline.Model, Act: airline.ActLever, What: "fares", After: mult})
	}
	a.Close()
	var out bytes.Buffer
	if status := checkAudit(path, &out); status != 0 || !strings.HasPrefix(out.String(), "the chain holds: 3 records") {
		t.Errorf("a file that holds: status %d, %q", status, out.String())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Replace(b, []byte("×0.90"), []byte("×0.50"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if status := checkAudit(path, &out); status != 1 || !strings.HasPrefix(out.String(), "THE CHAIN BREAKS at line 2, record 2: ") || !strings.Contains(out.String(), "The 1 records before it hold.") {
		t.Errorf("a file with its second record changed: status %d, %q", status, out.String())
	}
	out.Reset()
	if status := checkAudit(filepath.Join(t.TempDir(), "no such file"), &out); status != 2 {
		t.Errorf("a file that is not there: status %d, %q", status, out.String())
	}
}
