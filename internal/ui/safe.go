package ui

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
)

// SafeJS is the helper that each page's script puts data into HTML
// through. A page is a Go string with its own script, and each page gets
// this 1 copy.
//
// esc gives a value as text: it is safe between tags and in an attribute
// that has quotes. weblink gives a whole address for href or src: an
// address of this site, or one that begins with http or https, and "#"
// for each other address. setattrs sets the attributes of an element from an
// object, and sets none that holds script or an address.
//
// The test of each package that has a page reads the page's script with
// jetway's pageguard and fails where HTML is written from a value that
// did not pass through esc or weblink.
const SafeJS = `
function esc(s){ return String(s==null?"":s).replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c])); }
function weblink(u){ u=String(u==null?"":u).trim(); return /^(https?:\/\/[^\/\\]|\/(?![\/\\])|\.\/|#|\?)/i.test(u)&&!/[\x00-\x20\x7f]/.test(u)?esc(u):"#"; }
function setattrs(e,a){ for(const k in a){ if(!/^on|href|^(src|srcdoc|style|action|formaction)$/i.test(k)) e.setAttribute(k,a[k]); } return e; }
`

// Policy is the Content-Security-Policy of a page whose scripts and
// style elements have the nonce. A script that data brings into the page
// has not the nonce, and the browser does not run it: no script in an
// attribute, no javascript: address, no script element without the
// nonce, no script of another site. The page asks this site only, and
// nothing frames it.
//
// A style attribute is allowed: the pages set many, and a style
// attribute runs no script. An older browser that does not know
// style-src-elem reads style-src.
func Policy(nonce string) string {
	return "default-src 'self'; script-src 'nonce-" + nonce + "'; style-src 'self' 'unsafe-inline'; style-src-elem 'nonce-" + nonce +
		"'; style-src-attr 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'"
}

// AnswerPolicy is the policy of an answer that is not a page: JSON, text,
// a file of data. A browser that shows such an answer as a document runs
// nothing from it and loads nothing for it. With sandbox the document
// has no origin: it has not the storage of the world's site, where the
// tokens are. A page that asks for the answer with fetch or as a stream
// of events gets it as before: the policy of an answer is for the
// document that a browser makes of it, and fetch makes none.
const AnswerPolicy = "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; sandbox"

// Nonce is a new random value for 1 answer.
func Nonce() string {
	var b [18]byte
	rand.Read(b[:]) //nolint:errcheck
	return base64.RawStdEncoding.EncodeToString(b[:])
}

// Nonced gives a page with the nonce on each of its script and style
// elements. The page is the server's own text: a value from a request
// must be in it as text before this is called, so that it can bring no
// element that gets the nonce.
func Nonced(page, nonce string) string {
	page = strings.ReplaceAll(page, "<script>", `<script nonce="`+nonce+`">`)
	return strings.ReplaceAll(page, "<style>", `<style nonce="`+nonce+`">`)
}

// WritePage sends a page with the headers of every page: the policy with
// a new nonce, no guess of the type by the browser, and no address of the
// page to another site.
func WritePage(w http.ResponseWriter, page string) {
	nonce := Nonce()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", Policy(nonce))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	w.Write([]byte(Nonced(page, nonce))) //nolint:errcheck
}

// Secure gives each answer of a server the headers that an answer has
// when its handler sets none: no guess of the type, no address to
// another site, and the policy of an answer that is not a page. A page
// sets its own policy over this one (WritePage).
func Secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", AnswerPolicy)
		next.ServeHTTP(w, r)
	})
}
