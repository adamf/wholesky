package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/ui"
)

// The tools over HTTP.
//
// A model in a seat needs the tools, and an agent runtime gives it them
// over MCP. Some runtimes give a model a shell and nothing more. A
// subagent of a Claude Code session is one, and Claude Code does not
// start inside another Claude Code session, so scripts/seat-model.sh
// cannot seat a model from there. For such a model
//
//	skyagent -http 127.0.0.1:8791 -world http://127.0.0.1:8090
//
// serves the same tools as plain HTTP:
//
//	GET  /tools         each tool, what it does and what it takes
//	POST /call/<tool>   the arguments as JSON; the answer is the tool's text
//
// A call that is refused answers with the object that the tool gives: the
// sentence under error, and under refusal the fields of the refusal when a
// machine of a class of thing refused the move. The status is then 409,
// as it is for a decision that the world took and could not carry out,
// and 400 for each other refusal.
//	GET  /export/<carrier>/<set>.<csv|jsonl>   a set of the carrier's day, as the export tool describes it
//
// The seat's token stays in this process, as it does over MCP. Whoever
// can reach the address runs the airline, so it is a loopback address
// unless the operator gives another.

// toolsOverHTTP is the handler, and a function that ends its session.
func toolsOverHTTP(ctx context.Context, s *seat) (http.Handler, func(), error) {
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(ctx)
	go newServer(s).Run(ctx, st) //nolint:errcheck
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "skyagent-http", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	list, err := sess.ListTools(ctx, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	known := map[string]bool{}
	var names []string
	about := map[string]string{}
	for _, t := range list.Tools {
		known[t.Name] = true
		names = append(names, t.Name)
		args := "{}"
		if b, err := json.Marshal(t.InputSchema); err == nil {
			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			}
			if json.Unmarshal(b, &schema) == nil && len(schema.Properties) > 0 {
				p, _ := json.Marshal(schema.Properties)
				args = string(p)
				if len(schema.Required) > 0 {
					args += "\n  needs: " + strings.Join(schema.Required, ", ")
				}
			}
		}
		about[t.Name] = t.Name + ": " + t.Description + "\n  arguments: " + args
	}
	sort.Strings(names)
	// refuse answers a call that was refused with the object that each
	// tool gives for one: the sentence under error.
	refuse := func(w http.ResponseWriter, code int, text string) {
		b, _ := json.MarshalIndent(map[string]string{"error": text}, "", "  ")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		w.Write(append(b, '\n')) //nolint:errcheck
	}
	say := func(w http.ResponseWriter, code int, text string) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(code)
		io.WriteString(w, text) //nolint:errcheck
		if !strings.HasSuffix(text, "\n") {
			io.WriteString(w, "\n") //nolint:errcheck
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		say(w, 200, "The tools of a seat in a wholesky world.\n\n  GET  /tools         each tool, what it does and what it takes\n  POST /call/<tool>   the arguments as JSON; the answer is the tool's text\n  GET  /export/<carrier>/<set>.<csv|jsonl>?world_day=N   a set of the carrier's day as a file: see the export tool\n\n  curl -s "+"http://"+r.Host+"/tools\n  curl -s -X POST http://"+r.Host+"/call/world -d '{}'\n\nThe tools: "+strings.Join(names, ", "))
	})
	mux.HandleFunc("GET /tools", func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		for _, n := range names {
			b.WriteString(about[n] + "\n\n")
		}
		say(w, 200, b.String())
	})
	mux.HandleFunc("POST /call/{tool}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("tool")
		if !known[name] {
			refuse(w, http.StatusNotFound, "no tool "+name+". The tools: "+strings.Join(names, ", "))
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			refuse(w, http.StatusBadRequest, "the arguments are more than a megabyte")
			return
		}
		args := map[string]any{}
		if len(strings.TrimSpace(string(raw))) > 0 {
			if err := json.Unmarshal(raw, &args); err != nil {
				refuse(w, http.StatusBadRequest, "the arguments are not a JSON object: "+err.Error())
				return
			}
		}
		res, err := sess.CallTool(r.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			refuse(w, http.StatusBadRequest, err.Error())
			return
		}
		var parts []string
		for _, c := range res.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				parts = append(parts, t.Text)
			}
		}
		if res.IsError {
			// A tool gives a refusal as 1 object. The status is 409 when a
			// machine of a class of thing refused the move, or when the
			// world took the answer to a decision and could not carry the
			// choice out. It is 400 for each other refusal.
			body := strings.Join(parts, "\n")
			var obj map[string]any
			if json.Unmarshal([]byte(body), &obj) != nil {
				refuse(w, http.StatusBadRequest, body)
				return
			}
			code := http.StatusBadRequest
			if obj["refusal"] != nil || obj["decided"] != nil {
				code = http.StatusConflict
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			io.WriteString(w, body+"\n") //nolint:errcheck
			return
		}
		say(w, 200, strings.Join(parts, "\n"))
	})
	// A seat's exports, for a model that reads a file with its shell.
	mux.HandleFunc("GET /export/{carrier}/{file}", exportOverHTTP(s))
	return mux, func() { sess.Close(); cancel() }, nil
}

// notFromAPage refuses a request that a web page made. The tools have no
// key: a program that reaches the address runs the airline, and the
// address is a loopback address for that reason. A browser on the same
// machine reaches a loopback address for each page that it shows. A page
// of another site can post to it, and a page whose name was pointed at
// 127.0.0.1 can read the answers too: the seat's exports, and the token
// of a role that it made the seat give.
//
// A browser says where a request comes from. A request from a page has
// Origin, or Sec-Fetch-Site with a value other than none and
// same-origin. A page of a name that was pointed at this address sends
// that name as Host. A shell and a program send none of these, and their
// Host is an address or localhost.
func notFromAPage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		site := r.Header.Get("Sec-Fetch-Site")
		switch {
		case r.Header.Get("Origin") != "", site != "" && site != "none" && site != "same-origin":
			http.Error(w, "error: the tools take no request from a web page", http.StatusForbidden)
		case host != "localhost" && net.ParseIP(host) == nil:
			http.Error(w, "error: the tools answer at their address, and not at a name", http.StatusForbidden)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// serveHTTP serves the tools on an address until the context ends.
func serveHTTP(ctx context.Context, s *seat, addr string, started func(net.Addr)) error {
	h, stop, err := toolsOverHTTP(ctx, s)
	if err != nil {
		return err
	}
	defer stop()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("the tools over HTTP: %w", err)
	}
	if started != nil {
		started(ln.Addr())
	}
	srv := &http.Server{Handler: ui.Secure(notFromAPage(h)), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		srv.Close() //nolint:errcheck
	}()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
