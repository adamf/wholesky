// lockscan is a rough scan of Go packages for the ways a lock can stop a
// program: 2 locks taken in opposite orders, a lock taken again while it
// is held, and a wait made with a lock held.
//
// It reads the packages with their types and follows static calls, calls
// through an interface (to each type here that implements it) and calls
// through a function value (to each function that is assigned to that
// variable, field or parameter anywhere in the code). The last is what
// finds a hook that one package gives another. It prints:
//
//	A.  a lock taken again while it is held
//	A2. cycles in the order locks are taken, with a path for each edge
//	A3. each pair of locks that are held together
//	B.  waits reached with a lock held: channels, sleeps, the network, files
//	C.  calls under a lock that it could not follow
//	D.  functions that end with a lock held
//
// It does not know one instance of a type from another, and it reads a
// function in the order it is written: each finding is a place to read,
// and not a proof. It found the cycle between the economy's lock and the
// tariff's in docs/lock-ups.md.
//
// It is a module of its own, so that wholesky does not depend on what it
// is built with:
//
//	cd tools/lockscan && go build -o /tmp/lockscan . && cd ../.. && /tmp/lockscan -dir .
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

type heldInfo struct {
	mode string
	expr string
	pos  token.Pos
}
type held map[string]heldInfo

func (h held) copy() held {
	c := make(held, len(h))
	for k, v := range h {
		c[k] = v
	}
	return c
}
func union(a, b held) held {
	c := a.copy()
	for k, v := range b {
		if _, ok := c[k]; !ok {
			c[k] = v
		}
	}
	return c
}

type acq struct {
	key, mode, expr string
	held            held
	pos             token.Pos
}
type call struct {
	targets []string
	iface   *types.Interface
	method  string
	varObj  types.Object
	text    string
	held    held
	pos     token.Pos
}
type block struct {
	what, cat string
	held      held
	pos       token.Pos
}
type fn struct {
	name   string
	pos    token.Pos
	acqs   []acq
	calls  []call
	blocks []block
	leaks  []string
}

var (
	fset     *token.FileSet
	fns      = map[string]*fn{}
	assigned = map[types.Object][]string{}
	aliases  = map[types.Object][]types.Object{}
	litNames = map[*ast.FuncLit]string{}
	namedAll []types.Type
	prefix   = flag.String("prefix", "github.com/adamf/", "analyse packages with this path prefix")
	showAllB = flag.Bool("all-blocks", false, "print every blocking witness")
	maxWit   = flag.Int("wit", 4, "witnesses per finding")
)

type pendingLit struct {
	lit  *ast.FuncLit
	name string
}

type walker struct {
	pkg      *packages.Package
	info     *types.Info
	f        *fn
	deferred map[string]bool
	pending  []pendingLit
	encl     string
	nlit     *int
	inComm   bool
}

func short(p *types.Package) string { return p.Name() }

func typeName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	return types.TypeString(t, short)
}

func deref(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func isMutex(t types.Type) bool {
	t = deref(t)
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	return n.Obj().Pkg().Path() == "sync" && (n.Obj().Name() == "Mutex" || n.Obj().Name() == "RWMutex")
}

func (w *walker) lockKey(x ast.Expr) string {
	x = ast.Unparen(x)
	t := w.info.TypeOf(x)
	if !isMutex(t) {
		return typeName(deref(t)) + ".(embedded)"
	}
	switch e := x.(type) {
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			if _, isPkg := w.info.Uses[id].(*types.PkgName); isPkg {
				return id.Name + "." + e.Sel.Name
			}
		}
		return typeName(deref(w.info.TypeOf(e.X))) + "." + e.Sel.Name
	case *ast.Ident:
		obj := w.info.Uses[e]
		if obj == nil {
			obj = w.info.Defs[e]
		}
		if obj != nil && obj.Pkg() != nil && obj.Parent() == obj.Pkg().Scope() {
			return obj.Pkg().Name() + "." + e.Name
		}
		if obj != nil {
			return "local " + e.Name + "@" + fset.Position(obj.Pos()).String()
		}
	case *ast.UnaryExpr:
		return w.lockKey(e.X)
	}
	return "expr " + types.ExprString(x)
}

func (w *walker) lockOp(c *ast.CallExpr) (op string, x ast.Expr, ok bool) {
	sel, isSel := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !isSel {
		return
	}
	switch sel.Sel.Name {
	case "Lock", "Unlock", "RLock", "RUnlock":
	default:
		return
	}
	f, isFunc := w.info.Uses[sel.Sel].(*types.Func)
	if !isFunc {
		return
	}
	sig := f.Type().(*types.Signature)
	if sig.Recv() == nil || !isMutex(sig.Recv().Type()) {
		return
	}
	return sel.Sel.Name, sel.X, true
}

func (w *walker) litName(l *ast.FuncLit) string {
	if n, ok := litNames[l]; ok {
		return n
	}
	*w.nlit++
	p := fset.Position(l.Pos())
	n := fmt.Sprintf("%s$%d@%s:%d", w.encl, *w.nlit, trim(p.Filename), p.Line)
	litNames[l] = n
	w.pending = append(w.pending, pendingLit{l, n})
	return n
}

func trim(f string) string {
	for _, m := range []string{"/wholesky/", "/jetway@", "/jetway/"} {
		if i := strings.LastIndex(f, m); i >= 0 {
			s := f[i+1:]
			return s
		}
	}
	return f
}

func objOf(info *types.Info, e ast.Expr) types.Object {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if o := info.Uses[x]; o != nil {
			return o
		}
		return info.Defs[x]
	case *ast.SelectorExpr:
		return info.Uses[x.Sel]
	case *ast.IndexExpr:
		// generic instantiation f[T], or element of a map or slice of funcs
		return objOf(info, x.X)
	case *ast.IndexListExpr:
		return objOf(info, x.X)
	}
	return nil
}

func origin(o types.Object) types.Object {
	switch v := o.(type) {
	case *types.Func:
		return v.Origin()
	case *types.Var:
		return v.Origin()
	}
	return o
}

// funcExpr names the function an expression stands for: a literal, a named
// function, or a method value. For a function-typed variable it returns the
// variable, so that the destination can alias it.
func (w *walker) funcExpr(e ast.Expr) (name string, v types.Object) {
	e = ast.Unparen(e)
	if l, ok := e.(*ast.FuncLit); ok {
		return w.litName(l), nil
	}
	t := w.info.TypeOf(e)
	if t == nil {
		return "", nil
	}
	if _, ok := t.Underlying().(*types.Signature); !ok {
		return "", nil
	}
	switch o := origin(objOf(w.info, e)).(type) {
	case *types.Func:
		if sig := o.Type().(*types.Signature); sig.Recv() != nil && types.IsInterface(sig.Recv().Type()) {
			return "", nil
		}
		return o.FullName(), nil
	case *types.Var:
		return "", o
	}
	return "", nil
}

func (w *walker) assign(dst types.Object, rhs ast.Expr) {
	if dst == nil {
		return
	}
	dst = origin(dst)
	name, v := w.funcExpr(rhs)
	if name != "" {
		assigned[dst] = append(assigned[dst], name)
	} else if v != nil {
		aliases[dst] = append(aliases[dst], v)
	}
}

var blockers = []struct{ pre, cat string }{
	{"time.Sleep", "sleep"},
	{"(*sync.WaitGroup).Wait", "wait"},
	{"(*sync.Cond).Wait", "wait"},
	{"(*golang.org/x/sync/errgroup.Group).Wait", "wait"},
	{"(*golang.org/x/time/rate.Limiter).Wait", "wait"},
	{"(*net/http.Client).", "net"},
	{"net/http.Get", "net"}, {"net/http.Post", "net"}, {"net/http.Head", "net"},
	{"(*net/http.Server).", "net"},
	{"net.Dial", "net"}, {"(*net.Dialer).Dial", "net"},
	{"(net.Conn).Read", "net"}, {"(net.Conn).Write", "net"},
	{"(*net.TCPConn).Read", "net"}, {"(*net.TCPConn).Write", "net"},
	{"(net.Listener).Accept", "net"},
	{"(*crypto/tls.Conn).", "net"}, {"crypto/tls.Dial", "net"},
	{"(net/http.ResponseWriter).Write", "net"},
	{"(net/http.Flusher).Flush", "net"},
	{"io.ReadAll", "io"}, {"io.Copy", "io"}, {"io.ReadFull", "io"},
	{"(io.Writer).Write", "io"}, {"(io.Reader).Read", "io"},
	{"(*bufio.Reader).Read", "io"}, {"(*bufio.Writer).Flush", "io"}, {"(*bufio.Scanner).Scan", "io"},
	{"(*encoding/json.Encoder).Encode", "io"}, {"(*encoding/json.Decoder).Decode", "io"},
	{"fmt.Fprint", "io"},
	{"(*os/exec.Cmd).", "exec"},
	{"(*database/sql.", "db"}, {"(*github.com/jackc/pgx", "db"}, {"(github.com/jackc/pgx", "db"},
	{"(*os.File).Write", "file"}, {"(*os.File).Sync", "file"}, {"(*os.File).Read", "file"},
	{"os.WriteFile", "file"}, {"os.ReadFile", "file"}, {"os.Rename", "file"}, {"os.OpenFile", "file"}, {"os.Create", "file"}, {"os.Open", "file"},
}

// async names functions outside the analysed code that keep a function for
// later and do not call it before they return.
var async = []string{"AfterFunc", "HandleFunc", ".Handle", "OnceFunc", "OnceValue", "signal.Notify", "SetFinalizer", "AddCleanup", "(*testing."}

func (w *walker) call(c *ast.CallExpr, h held) held {
	if op, x, ok := w.lockOp(c); ok {
		key := w.lockKey(x)
		switch op {
		case "Lock", "RLock":
			m := "W"
			if op == "RLock" {
				m = "R"
			}
			w.f.acqs = append(w.f.acqs, acq{key, m, types.ExprString(x), h.copy(), c.Pos()})
			h = h.copy()
			h[key] = heldInfo{m, types.ExprString(x), c.Pos()}
		default:
			h = h.copy()
			delete(h, key)
		}
		return h
	}
	fun := ast.Unparen(c.Fun)
	if l, ok := fun.(*ast.FuncLit); ok {
		return w.stmts(l.Body.List, h)
	}
	// A conversion is not a call.
	if tv, ok := w.info.Types[fun]; ok && tv.IsType() {
		return h
	}
	cl := call{text: types.ExprString(fun), held: h.copy(), pos: c.Pos()}
	o := origin(objOf(w.info, fun))
	switch o := o.(type) {
	case *types.Func:
		sig := o.Type().(*types.Signature)
		full := o.FullName()
		if sig.Recv() != nil && types.IsInterface(sig.Recv().Type()) {
			cl.iface, _ = sig.Recv().Type().Underlying().(*types.Interface)
			cl.method = o.Name()
		} else {
			cl.targets = []string{full}
		}
		for _, b := range blockers {
			if strings.HasPrefix(full, b.pre) {
				w.f.blocks = append(w.f.blocks, block{full, b.cat, h.copy(), c.Pos()})
				break
			}
		}
		ours := o.Pkg() != nil && strings.HasPrefix(o.Pkg().Path(), *prefix)
		later := false
		for _, a := range async {
			if strings.Contains(full, a) {
				later = true
			}
		}
		for i, a := range c.Args {
			var p *types.Var
			switch {
			case i < sig.Params().Len():
				p = sig.Params().At(i)
			case sig.Variadic() && sig.Params().Len() > 0:
				p = sig.Params().At(sig.Params().Len() - 1)
			}
			name, v := w.funcExpr(a)
			if ours && cl.iface == nil && p != nil {
				if name != "" {
					assigned[origin(p)] = append(assigned[origin(p)], name)
				} else if v != nil {
					aliases[origin(p)] = append(aliases[origin(p)], v)
				}
			} else if !later && name != "" {
				// Code outside the scan: take it that the function is called before the call returns.
				cl.targets = append(cl.targets, name)
			} else if !later && v != nil {
				w.f.calls = append(w.f.calls, call{varObj: v, text: types.ExprString(a) + " (passed to " + full + ")", held: h.copy(), pos: c.Pos()})
			}
		}
	case *types.Var:
		cl.varObj = o
	case *types.Builtin, *types.TypeName, *types.Nil:
		return h
	default:
		if t := w.info.TypeOf(fun); t != nil {
			if _, ok := t.Underlying().(*types.Signature); ok {
				cl.text = "?" + cl.text
				cl.varObj = nil
				cl.targets = nil
				w.f.calls = append(w.f.calls, cl)
			}
		}
		return h
	}
	w.f.calls = append(w.f.calls, cl)
	return h
}

func (w *walker) expr(e ast.Expr, h held) held {
	if e == nil {
		return h
	}
	switch x := e.(type) {
	case *ast.FuncLit:
		w.litName(x)
		return h
	case *ast.CallExpr:
		if _, ok := ast.Unparen(x.Fun).(*ast.FuncLit); !ok {
			h = w.expr(x.Fun, h)
		}
		for _, a := range x.Args {
			h = w.expr(a, h)
		}
		return w.call(x, h)
	case *ast.UnaryExpr:
		h = w.expr(x.X, h)
		if x.Op == token.ARROW && !w.inComm {
			w.f.blocks = append(w.f.blocks, block{"receive from " + types.ExprString(x.X), "chan", h.copy(), x.Pos()})
		}
		return h
	case *ast.CompositeLit:
		for _, el := range x.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok {
					if f, ok := w.info.Uses[id].(*types.Var); ok && f.IsField() {
						w.assign(f, kv.Value)
					}
				} else {
					h = w.expr(kv.Key, h)
				}
				h = w.expr(kv.Value, h)
			} else {
				h = w.expr(el, h)
			}
		}
		return h
	case *ast.ParenExpr:
		return w.expr(x.X, h)
	case *ast.SelectorExpr:
		return w.expr(x.X, h)
	case *ast.IndexExpr:
		h = w.expr(x.X, h)
		return w.expr(x.Index, h)
	case *ast.IndexListExpr:
		return w.expr(x.X, h)
	case *ast.SliceExpr:
		h = w.expr(x.X, h)
		h = w.expr(x.Low, h)
		h = w.expr(x.High, h)
		return w.expr(x.Max, h)
	case *ast.StarExpr:
		return w.expr(x.X, h)
	case *ast.BinaryExpr:
		h = w.expr(x.X, h)
		return w.expr(x.Y, h)
	case *ast.KeyValueExpr:
		h = w.expr(x.Key, h)
		return w.expr(x.Value, h)
	case *ast.TypeAssertExpr:
		return w.expr(x.X, h)
	}
	return h
}

func terminates(list []ast.Stmt) bool {
	if len(list) == 0 {
		return false
	}
	switch s := list[len(list)-1].(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok != token.FALLTHROUGH
	case *ast.ExprStmt:
		if c, ok := s.X.(*ast.CallExpr); ok {
			n := types.ExprString(c.Fun)
			return n == "panic" || n == "os.Exit" || strings.HasPrefix(n, "log.Fatal") || strings.HasSuffix(n, ".Fatal") || strings.HasSuffix(n, ".Fatalf")
		}
	case *ast.BlockStmt:
		return terminates(s.List)
	}
	return false
}

func (w *walker) stmts(list []ast.Stmt, h held) held {
	for _, s := range list {
		h = w.stmt(s, h)
	}
	return h
}

func (w *walker) stmt(s ast.Stmt, h held) held {
	switch x := s.(type) {
	case nil:
	case *ast.ExprStmt:
		return w.expr(x.X, h)
	case *ast.AssignStmt:
		for _, r := range x.Rhs {
			h = w.expr(r, h)
		}
		for _, l := range x.Lhs {
			h = w.expr(l, h)
		}
		if len(x.Lhs) == len(x.Rhs) {
			for i := range x.Lhs {
				w.assign(objOf(w.info, x.Lhs[i]), x.Rhs[i])
			}
		}
	case *ast.DeclStmt:
		if gd, ok := x.Decl.(*ast.GenDecl); ok {
			for _, sp := range gd.Specs {
				if vs, ok := sp.(*ast.ValueSpec); ok {
					for i, v := range vs.Values {
						h = w.expr(v, h)
						if i < len(vs.Names) {
							w.assign(w.info.Defs[vs.Names[i]], v)
						}
					}
				}
			}
		}
	case *ast.DeferStmt:
		if op, mx, ok := w.lockOp(x.Call); ok {
			if op == "Unlock" || op == "RUnlock" {
				w.deferred[w.lockKey(mx)] = true
			}
			return h
		}
		if l, ok := ast.Unparen(x.Call.Fun).(*ast.FuncLit); ok {
			for _, a := range x.Call.Args {
				h = w.expr(a, h)
			}
			after := w.stmts(l.Body.List, h.copy())
			for k := range h {
				if _, still := after[k]; !still {
					w.deferred[k] = true
				}
			}
			return h
		}
		return w.expr(x.Call, h)
	case *ast.GoStmt:
		for _, a := range x.Call.Args {
			h = w.expr(a, h)
		}
		if l, ok := ast.Unparen(x.Call.Fun).(*ast.FuncLit); ok {
			w.litName(l)
		} else {
			// the receiver expression is evaluated here
			if sel, ok := ast.Unparen(x.Call.Fun).(*ast.SelectorExpr); ok {
				h = w.expr(sel.X, h)
			}
		}
	case *ast.ReturnStmt:
		for _, r := range x.Results {
			h = w.expr(r, h)
		}
	case *ast.IfStmt:
		h = w.stmt(x.Init, h)
		h = w.expr(x.Cond, h)
		out := held{}
		any := false
		b := w.stmts(x.Body.List, h.copy())
		if !terminates(x.Body.List) {
			out, any = union(out, b), true
		}
		switch e := x.Else.(type) {
		case nil:
			out, any = union(out, h), true
		case *ast.BlockStmt:
			eb := w.stmts(e.List, h.copy())
			if !terminates(e.List) {
				out, any = union(out, eb), true
			}
		default:
			eb := w.stmt(e, h.copy())
			out, any = union(out, eb), true
		}
		if !any {
			return h
		}
		return out
	case *ast.ForStmt:
		h = w.stmt(x.Init, h)
		h = w.expr(x.Cond, h)
		b := w.stmts(x.Body.List, h.copy())
		b = w.stmt(x.Post, b)
		return union(h, b)
	case *ast.RangeStmt:
		h = w.expr(x.X, h)
		if t := w.info.TypeOf(x.X); t != nil {
			if _, ok := t.Underlying().(*types.Chan); ok {
				w.f.blocks = append(w.f.blocks, block{"range over channel " + types.ExprString(x.X), "chan", h.copy(), x.Pos()})
			}
		}
		b := w.stmts(x.Body.List, h.copy())
		return union(h, b)
	case *ast.SwitchStmt:
		h = w.stmt(x.Init, h)
		h = w.expr(x.Tag, h)
		return w.clauses(x.Body.List, h)
	case *ast.TypeSwitchStmt:
		h = w.stmt(x.Init, h)
		h = w.stmt(x.Assign, h)
		return w.clauses(x.Body.List, h)
	case *ast.SelectStmt:
		hasDefault := false
		for _, c := range x.Body.List {
			if cc := c.(*ast.CommClause); cc.Comm == nil {
				hasDefault = true
			}
		}
		if !hasDefault {
			var what []string
			for _, c := range x.Body.List {
				cc := c.(*ast.CommClause)
				switch m := cc.Comm.(type) {
				case *ast.SendStmt:
					what = append(what, "send "+types.ExprString(m.Chan))
				case *ast.ExprStmt:
					what = append(what, types.ExprString(m.X))
				case *ast.AssignStmt:
					what = append(what, types.ExprString(m.Rhs[0]))
				}
			}
			w.f.blocks = append(w.f.blocks, block{"select {" + strings.Join(what, "; ") + "}", "chan", h.copy(), x.Pos()})
		}
		out := h.copy()
		for _, c := range x.Body.List {
			cc := c.(*ast.CommClause)
			w.inComm = true
			ch := w.stmt(cc.Comm, h.copy())
			w.inComm = false
			b := w.stmts(cc.Body, ch)
			if !terminates(cc.Body) {
				out = union(out, b)
			}
		}
		return out
	case *ast.SendStmt:
		h = w.expr(x.Chan, h)
		h = w.expr(x.Value, h)
		if !w.inComm {
			w.f.blocks = append(w.f.blocks, block{"send on " + types.ExprString(x.Chan), "chan", h.copy(), x.Pos()})
		}
	case *ast.BlockStmt:
		return w.stmts(x.List, h)
	case *ast.LabeledStmt:
		return w.stmt(x.Stmt, h)
	case *ast.IncDecStmt:
		return w.expr(x.X, h)
	}
	return h
}

func (w *walker) clauses(list []ast.Stmt, h held) held {
	out := h.copy()
	for _, c := range list {
		cc, ok := c.(*ast.CaseClause)
		if !ok {
			continue
		}
		ch := h.copy()
		for _, e := range cc.List {
			ch = w.expr(e, ch)
		}
		b := w.stmts(cc.Body, ch)
		if !terminates(cc.Body) {
			out = union(out, b)
		}
	}
	return out
}

func walkFunc(pkg *packages.Package, name string, pos token.Pos, body *ast.BlockStmt, nlit *int, encl string) []pendingLit {
	w := &walker{pkg: pkg, info: pkg.TypesInfo, f: &fn{name: name, pos: pos}, deferred: map[string]bool{}, encl: encl, nlit: nlit}
	h := w.stmts(body.List, held{})
	if !terminates(body.List) {
		for k := range h {
			if !w.deferred[k] {
				w.f.leaks = append(w.f.leaks, k)
			}
		}
	}
	fns[name] = w.f
	return w.pending
}

func pos(p token.Pos) string {
	q := fset.Position(p)
	return fmt.Sprintf("%s:%d", trim(q.Filename), q.Line)
}

func shortFn(n string) string {
	n = strings.ReplaceAll(n, "github.com/adamf/wholesky/internal/", "")
	n = strings.ReplaceAll(n, "github.com/adamf/wholesky/", "")
	n = strings.ReplaceAll(n, "github.com/adamf/jetway/pkg/", "jw/")
	n = strings.ReplaceAll(n, "github.com/adamf/jetway/", "jw/")
	return n
}

var ifaceCache = map[string][]string{}

func implementers(it *types.Interface, method string) []string {
	key := fmt.Sprintf("%p.%s", it, method)
	if v, ok := ifaceCache[key]; ok {
		return v
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range namedAll {
		for _, cand := range []types.Type{t, types.NewPointer(t)} {
			if types.IsInterface(cand) {
				continue
			}
			if !types.Implements(cand, it) {
				continue
			}
			ms := types.NewMethodSet(cand)
			if sel := ms.Lookup(nil, method); sel != nil {
				if f, ok := sel.Obj().(*types.Func); ok {
					n := f.Origin().FullName()
					if !seen[n] {
						seen[n] = true
						out = append(out, n)
					}
				}
			} else {
				for i := 0; i < ms.Len(); i++ {
					if ms.At(i).Obj().Name() == method {
						n := ms.At(i).Obj().(*types.Func).Origin().FullName()
						if !seen[n] {
							seen[n] = true
							out = append(out, n)
						}
					}
				}
			}
		}
	}
	ifaceCache[key] = out
	return out
}

func varTargets(o types.Object, seen map[types.Object]bool) []string {
	if o == nil || seen[o] {
		return nil
	}
	seen[o] = true
	out := append([]string(nil), assigned[o]...)
	for _, a := range aliases[o] {
		out = append(out, varTargets(a, seen)...)
	}
	return out
}

func resolve(c *call) []string {
	out := append([]string(nil), c.targets...)
	if c.iface != nil {
		out = append(out, implementers(c.iface, c.method)...)
	}
	if c.varObj != nil {
		out = append(out, varTargets(c.varObj, map[types.Object]bool{})...)
	}
	return out
}

type via struct {
	pos    token.Pos
	callee string // "" when direct
	what   string
	mode   string
}

func chain(m map[string]map[string]via, f, key string) string {
	var parts []string
	for i := 0; i < 12; i++ {
		v, ok := m[f][key]
		if !ok {
			break
		}
		if v.callee == "" {
			parts = append(parts, fmt.Sprintf("%s %s [%s]", shortFn(f), v.what, pos(v.pos)))
			break
		}
		parts = append(parts, fmt.Sprintf("%s [%s]", shortFn(f), pos(v.pos)))
		f = v.callee
	}
	return strings.Join(parts, " -> ")
}

func main() {
	dir := flag.String("dir", ".", "module directory")
	flag.Parse()
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedDeps | packages.NeedImports,
		Dir:  *dir,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var ours []*packages.Package
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if strings.HasPrefix(p.PkgPath, *prefix) {
			ours = append(ours, p)
		}
	})
	sort.Slice(ours, func(i, j int) bool { return ours[i].PkgPath < ours[j].PkgPath })
	for _, p := range ours {
		if len(p.Errors) > 0 {
			fmt.Fprintln(os.Stderr, "errors in", p.PkgPath, p.Errors[0])
		}
		fset = p.Fset
		for _, o := range p.TypesInfo.Defs {
			if tn, ok := o.(*types.TypeName); ok && !tn.IsAlias() {
				if _, isParam := tn.Type().(*types.TypeParam); !isParam {
					namedAll = append(namedAll, tn.Type())
				}
			}
		}
	}
	for _, p := range ours {
		for _, file := range p.Syntax {
			if strings.HasSuffix(p.Fset.Position(file.Pos()).Filename, "_test.go") {
				continue
			}
			for _, d := range file.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					if d.Body == nil {
						continue
					}
					o, _ := p.TypesInfo.Defs[d.Name].(*types.Func)
					if o == nil {
						continue
					}
					n := 0
					name := o.FullName()
					queue := walkFunc(p, name, d.Pos(), d.Body, &n, name)
					for len(queue) > 0 {
						l := queue[0]
						queue = queue[1:]
						queue = append(queue, walkFunc(p, l.name, l.lit.Pos(), l.lit.Body, &n, name)...)
					}
				case *ast.GenDecl:
					// package-level function literals
					n := 0
					for _, sp := range d.Specs {
						vs, ok := sp.(*ast.ValueSpec)
						if !ok {
							continue
						}
						for i, v := range vs.Values {
							w := &walker{pkg: p, info: p.TypesInfo, f: &fn{name: "init"}, deferred: map[string]bool{}, encl: p.PkgPath + ".var", nlit: &n}
							w.expr(v, held{})
							if i < len(vs.Names) {
								w.assign(p.TypesInfo.Defs[vs.Names[i]], v)
							}
							queue := w.pending
							for len(queue) > 0 {
								l := queue[0]
								queue = queue[1:]
								queue = append(queue, walkFunc(p, l.name, l.lit.Pos(), l.lit.Body, &n, p.PkgPath+".var")...)
							}
						}
					}
				}
			}
		}
	}

	// What each function takes and where it can block, through its calls.
	locks := map[string]map[string]via{}
	blocksOf := map[string]map[string]via{}
	for n, f := range fns {
		locks[n] = map[string]via{}
		blocksOf[n] = map[string]via{}
		for _, a := range f.acqs {
			if _, ok := locks[n][a.key]; !ok {
				locks[n][a.key] = via{pos: a.pos, what: "locks " + a.expr + " (" + a.mode + ")", mode: a.mode}
			}
		}
		for _, b := range f.blocks {
			if _, ok := blocksOf[n][b.cat]; !ok {
				blocksOf[n][b.cat] = via{pos: b.pos, what: b.what}
			}
		}
	}
	names := make([]string, 0, len(fns))
	for n := range fns {
		names = append(names, n)
	}
	sort.Strings(names)
	resolved := map[*call][]string{}
	for _, n := range names {
		f := fns[n]
		for i := range f.calls {
			resolved[&f.calls[i]] = resolve(&f.calls[i])
		}
	}
	for changed := true; changed; {
		changed = false
		for _, n := range names {
			f := fns[n]
			for i := range f.calls {
				c := &f.calls[i]
				for _, t := range resolved[c] {
					for k, v := range locks[t] {
						if _, ok := locks[n][k]; !ok {
							locks[n][k] = via{pos: c.pos, callee: t, mode: v.mode}
							changed = true
						}
					}
					for k := range blocksOf[t] {
						if _, ok := blocksOf[n][k]; !ok {
							blocksOf[n][k] = via{pos: c.pos, callee: t}
							changed = true
						}
					}
				}
			}
		}
	}

	type edge struct{ from, to string }
	edges := map[edge][]string{}
	count := map[edge]int{}
	add := func(e edge, w string) {
		count[e]++
		if len(edges[e]) < *maxWit {
			edges[e] = append(edges[e], w)
		}
	}
	type bkey struct{ lock, cat string }
	blk := map[bkey][]string{}
	bcount := map[bkey]int{}
	addB := func(k bkey, w string) {
		bcount[k]++
		if *showAllB || len(blk[k]) < *maxWit {
			blk[k] = append(blk[k], w)
		}
	}
	var dyn []string
	for _, n := range names {
		f := fns[n]
		for _, a := range f.acqs {
			for hk, hv := range a.held {
				add(edge{hk, a.key}, fmt.Sprintf("%s holds %s (%s, %s) and locks %s (%s) [%s]", shortFn(n), hv.expr, hv.mode, pos(hv.pos), a.expr, a.mode, pos(a.pos)))
			}
		}
		for _, b := range f.blocks {
			for hk, hv := range b.held {
				addB(bkey{hk, b.cat}, fmt.Sprintf("%s holds %s (%s) at %s: %s", shortFn(n), hv.expr, hv.mode, pos(b.pos), shortFn(b.what)))
			}
		}
		for i := range f.calls {
			c := &f.calls[i]
			if len(c.held) == 0 {
				continue
			}
			ts := resolved[c]
			if len(ts) == 0 && (c.varObj != nil || strings.HasPrefix(c.text, "?") || c.iface != nil) {
				var hs []string
				for _, hv := range c.held {
					hs = append(hs, hv.expr)
				}
				sort.Strings(hs)
				kind := "function value"
				if c.iface != nil {
					kind = "interface with no type here"
				}
				dyn = append(dyn, fmt.Sprintf("%s holds %s and calls %s (%s) [%s]", shortFn(n), strings.Join(hs, ","), c.text, kind, pos(c.pos)))
				continue
			}
			for _, t := range ts {
				for k, v := range locks[t] {
					for hk, hv := range c.held {
						add(edge{hk, k}, fmt.Sprintf("%s holds %s (%s) and calls %s [%s] => %s (%s)", shortFn(n), hv.expr, hv.mode, c.text, pos(c.pos), chain(locks, t, k), v.mode))
					}
				}
				for cat := range blocksOf[t] {
					for hk, hv := range c.held {
						addB(bkey{hk, cat}, fmt.Sprintf("%s holds %s (%s) and calls %s [%s] => %s", shortFn(n), hv.expr, hv.mode, c.text, pos(c.pos), chain(blocksOf, t, cat)))
					}
				}
			}
		}
	}

	fmt.Printf("functions scanned: %d\n\n", len(fns))
	fmt.Println("== A. a lock taken again while it is held (deadlock when both are 1 instance)")
	var es []edge
	for e := range edges {
		es = append(es, e)
	}
	sort.Slice(es, func(i, j int) bool {
		if es[i].from != es[j].from {
			return es[i].from < es[j].from
		}
		return es[i].to < es[j].to
	})
	for _, e := range es {
		if e.from == e.to {
			fmt.Printf("\n%s -> itself  (%d)\n", e.from, count[e])
			for _, w := range edges[e] {
				fmt.Println("    ", w)
			}
		}
	}
	fmt.Println("\n== A2. lock-order cycles")
	adj := map[string][]string{}
	for _, e := range es {
		if e.from != e.to {
			adj[e.from] = append(adj[e.from], e.to)
		}
	}
	// Strongly connected components (Tarjan).
	index, low, onstack := map[string]int{}, map[string]int{}, map[string]bool{}
	var stack []string
	idx := 0
	var sccs [][]string
	var strong func(v string)
	strong = func(v string) {
		idx++
		index[v], low[v] = idx, idx
		stack = append(stack, v)
		onstack[v] = true
		for _, x := range adj[v] {
			if index[x] == 0 {
				strong(x)
				if low[x] < low[v] {
					low[v] = low[x]
				}
			} else if onstack[x] && index[x] < low[v] {
				low[v] = index[x]
			}
		}
		if low[v] == index[v] {
			var comp []string
			for {
				x := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onstack[x] = false
				comp = append(comp, x)
				if x == v {
					break
				}
			}
			if len(comp) > 1 {
				sccs = append(sccs, comp)
			}
		}
	}
	var nodes []string
	for v := range adj {
		nodes = append(nodes, v)
	}
	sort.Strings(nodes)
	for _, v := range nodes {
		if index[v] == 0 {
			strong(v)
		}
	}
	for _, comp := range sccs {
		sort.Strings(comp)
		in := map[string]bool{}
		for _, c := range comp {
			in[c] = true
		}
		fmt.Printf("\ncycle among: %s\n", strings.Join(comp, ", "))
		for _, e := range es {
			if in[e.from] && in[e.to] && e.from != e.to {
				fmt.Printf("  %s -> %s  (%d)\n", e.from, e.to, count[e])
				for _, w := range edges[e] {
					fmt.Println("      ", w)
				}
			}
		}
	}
	fmt.Println("\n== A3. every lock-order edge")
	for _, e := range es {
		if e.from != e.to {
			fmt.Printf("  %s -> %s  (%d)\n", e.from, e.to, count[e])
		}
	}
	fmt.Println("\n== B. blocking while a lock is held")
	var bks []bkey
	for k := range blk {
		bks = append(bks, k)
	}
	sort.Slice(bks, func(i, j int) bool {
		if bks[i].cat != bks[j].cat {
			return bks[i].cat < bks[j].cat
		}
		return bks[i].lock < bks[j].lock
	})
	for _, k := range bks {
		fmt.Printf("\n[%s] under %s  (%d)\n", k.cat, k.lock, bcount[k])
		for _, w := range blk[k] {
			fmt.Println("    ", w)
		}
	}
	fmt.Println("\n== C. calls under a lock that the scan could not follow")
	sort.Strings(dyn)
	for _, d := range dyn {
		fmt.Println("  ", d)
	}
	fmt.Println("\n== D. functions that end with a lock held")
	for _, n := range names {
		if l := fns[n].leaks; len(l) > 0 {
			sort.Strings(l)
			fmt.Printf("   %s: %s [%s]\n", shortFn(n), strings.Join(l, ", "), pos(fns[n].pos))
		}
	}
}
