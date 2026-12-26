// skycheck asks a running world whether its laws hold, and exits non-zero
// if they do not. It is the release gate: deploy to staging, let the day
// fly, run skycheck against it.
//
//	go run ./cmd/skycheck https://wholesky-demo.fly.dev
//
// With -audit it checks the chain of a world's saved audit, and says
// where the chain breaks when a record was changed, taken out or put in.
//
//	go run ./cmd/skycheck -audit state.json.audit
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/sim"
)

// checkAudit checks the chain of an audit's file and says what it found.
// It returns the status to exit with: 0 when the chain holds, 1 when it
// breaks, and 2 when the file was not read.
func checkAudit(path string, out io.Writer) int {
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(out, "skycheck:", err)
		return 2
	}
	defer f.Close()
	c := airline.VerifyAudit(f)
	if c.OK {
		fmt.Fprintf(out, "the chain holds: %d records, and the hash of the last is %s\n", c.Records, c.Head)
		return 0
	}
	fmt.Fprintf(out, "THE CHAIN BREAKS at line %d, record %d: %s. The %d records before it hold.\n", c.Line, c.Seq, c.Why, c.Records)
	return 1
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "-audit" {
		os.Exit(checkAudit(os.Args[2], os.Stdout))
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: skycheck <base-url>\n       skycheck -audit <the audit's file, beside a world's state file>")
		os.Exit(2)
	}
	base := strings.TrimRight(os.Args[1], "/")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(base + "/invariants.json")
	if err != nil {
		fmt.Fprintln(os.Stderr, "skycheck:", err)
		os.Exit(2)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "skycheck: %s\n", resp.Status)
		os.Exit(2)
	}
	var v struct {
		sim.Invariants
		Unreachable []string `json:"unreachable"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&v); err != nil {
		fmt.Fprintln(os.Stderr, "skycheck:", err)
		os.Exit(2)
	}
	fmt.Printf("%d shards, %d cabins, %d seats sold, %d oversold, %d downgauged\n", v.Shards, v.Cabins, v.Sold, len(v.Oversold), v.Downgauged)
	for _, o := range v.Oversold {
		fmt.Printf("OVERSOLD %s%s %s %s %s: %d sold of %d\n", o.Carrier, o.Flight, o.Date, o.Board, o.Compartment, o.Sold, o.Seats)
	}
	for _, u := range v.Unreachable {
		fmt.Printf("UNREACHABLE shard %s\n", u)
	}
	if !v.OK() || len(v.Unreachable) > 0 {
		os.Exit(1)
	}
}
