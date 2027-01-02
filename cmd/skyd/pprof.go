package main

import (
	"flag"
	"net"
	"net/http"
	"net/http/pprof"
	"strings"
)

// profiles is the handler of -pprof: the profiles of the process, for
// its operator, on a loopback address.
//
// It does not serve the command line. /debug/pprof/cmdline gave each
// argument of the process, and the link secret is an argument when it
// is given as -link-secret. That secret is the operator's key, and each
// link token is made from it.
//
// It refuses a request that a web page made. The address has no key. A
// browser on the same machine reaches a loopback address for each page
// that it shows, and a page whose name was pointed at 127.0.0.1 reads
// the answers. Such a request has that name as Host, or has Origin, or
// is marked by the browser as from another site.
func profiles() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "the command line of the process is not served: it can have the link secret", http.StatusNotFound)
	})
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		ip := net.ParseIP(host)
		site := r.Header.Get("Sec-Fetch-Site")
		if (host != "localhost" && (ip == nil || !ip.IsLoopback())) || r.Header.Get("Origin") != "" || (site != "" && site != "none" && site != "same-origin") {
			http.Error(w, "the profiles answer a program at their loopback address, and no web page", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// given says whether a flag was given on the command line.
func given(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}
