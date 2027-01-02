// Command appmap reads the Go source of the four Chronomap containers and writes
// the code map that the "Containers" tab of doc/app-map.html shows: every data
// structure, function, method and HTTP route, with its doc comment, signature,
// fields, callers and callees, the Kafka message types and topics it touches
// and the database tables its SQL names.
//
// Usage (from the repository root):
//
//	go run ./doc/appmap              # rewrites the generated block in doc/app-map.html
//	go run ./doc/appmap -o code.json # writes the JSON instead
//
// Doc comments are the source of the descriptions. A symbol without one gets the
// text of doc/appmap/notes.txt when it has an entry there.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	modPrefix = "chronomap/"
	htmlPath  = "doc/app-map.html"
	beginMark = "/*CODE:BEGIN*/"
	endMark   = "/*CODE:END*/"
	notesPath = "doc/appmap/notes.txt"
)

// containers: the packages that belong to each container. Every other linked
// chronomap package is shared and is shown only as far as the container reaches it.
var containers = []struct {
	ID   string
	Pkgs []string
}{
	{"web", []string{"cmd/web", "internal/web", "internal/remote", "internal/mapsvg"}},
	{"cc", []string{"cmd/command-center", "internal/cc"}},
	{"agents", []string{"cmd/agents", "internal/agents", "internal/llm"}},
	{"store", []string{"cmd/store", "internal/store"}},
}

// pkgNotes describes packages that carry no package comment.
var pkgNotes = map[string]string{
	"internal/bus":       "The Kafka contract shared by all containers: topics, message types, the envelope, every payload struct, the producer and consumer helpers and the request/reply helper.",
	"internal/model":     "The UI domain model (Cohort, Query, ChatMsg...) that pages work with, and the query-panel logic. Smaller than the bus rows.",
	"internal/mock":      "In-memory backend with seed data. web and the Command Centre run on it when KAFKA_BROKERS is empty.",
	"internal/mapsvg":    "Draws the world map as inline SVG (Equal Earth projection) with markers and connection lines.",
	"internal/remote":    "The web Backend that talks to the store over Kafka: queries, commands, caches and the event listeners that clear them.",
	"internal/llm":       "The language-model abstraction and its Gemini REST client, with the daily token budget.",
	"internal/cc":        "The Command Centre: the operator control plane (Data, Events, Agents and Controls tabs).",
	"internal/web":       "The web application: the Map and Agents pages, the edit window and the snapshot forms.",
	"internal/agents":    "The agent runtime and the four agents: concierge, researcher, resolver and connector.",
	"internal/store":     "The only database client: applies commands, answers queries, relays the outbox.",
	"cmd/web":            "Process entry point of the web container.",
	"cmd/command-center": "Process entry point of the command-center container.",
	"cmd/agents":         "Process entry point of the agents container (runs all four agents).",
	"cmd/store":          "Process entry point of the store container.",
	"data/naturalearth":  "Embedded Natural Earth country outlines used by the map.",
}

type listPkg struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	Export     string
	Standard   bool
	Imports    []string
}

// Sym is one node of the map.
type Sym struct {
	ID    string     `json:"ID"`
	K     string     `json:"k"`              // struct, iface, type, func, method, imethod, route
	N     string     `json:"N"`              // name
	P     string     `json:"P"`              // package
	R     string     `json:"R,omitempty"`    // receiver type (methods)
	F     string     `json:"F,omitempty"`    // file:line
	S     string     `json:"S,omitempty"`    // signature
	D     string     `json:"D,omitempty"`    // description (doc comment or note)
	Note  bool       `json:"Note,omitempty"` // D comes from notes.txt
	Fl    [][]string `json:"Fl,omitempty"`   // fields: name, type, doc, tag
	Ms    []string   `json:"Ms,omitempty"`   // methods of a type
	U     []string   `json:"U,omitempty"`    // functions called or referenced
	UT    []string   `json:"UT,omitempty"`   // types used
	UB    []string   `json:"UB,omitempty"`   // used by
	Msg   []string   `json:"Msg,omitempty"`
	Top   []string   `json:"Top,omitempty"`
	Tb    []string   `json:"Tb,omitempty"`
	Rt    []string   `json:"Rt,omitempty"` // routes that lead here
	H     string     `json:"H,omitempty"`  // route: handler id
	Im    []string   `json:"Im,omitempty"` // iface: implementers
	Is    []string   `json:"Is,omitempty"` // type: interfaces it implements
	Ex    bool       `json:"Ex,omitempty"` // exported
	Lines int        `json:"Lines,omitempty"`
}

type pkgOut struct {
	Doc     string   `json:"doc"`
	Imports []string `json:"imports"`
}

type contOut struct {
	Pkgs   []string `json:"pkgs"`
	Shared []string `json:"shared"`
	Syms   []string `json:"syms"`
}

type out struct {
	Pkgs map[string]*pkgOut  `json:"pkgs"`
	Cont map[string]*contOut `json:"cont"`
	Syms map[string]*Sym     `json:"syms"`
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "appmap:", err)
		os.Exit(1)
	}
}

func rel(path string) string { return strings.TrimPrefix(path, modPrefix) }

func main() {
	outFile := flag.String("o", "", "write the JSON here instead of into "+htmlPath)
	flag.Parse()

	pkgs := goList()
	tables := migrationTables()
	notes := readNotes()

	fset := token.NewFileSet()
	checked := map[string]*types.Package{}
	exports := map[string]string{}
	for _, p := range pkgs {
		if p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
	}
	gc := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	})
	imp := importerFunc(func(path string) (*types.Package, error) {
		if p, ok := checked[path]; ok {
			return p, nil
		}
		return gc.Import(path)
	})

	res := &out{Pkgs: map[string]*pkgOut{}, Cont: map[string]*contOut{}, Syms: map[string]*Sym{}}
	type fileInfo struct {
		f    *ast.File
		src  []byte
		path string
	}
	type pkgData struct {
		lp    listPkg
		files []fileInfo
		info  *types.Info
		tpkg  *types.Package
	}
	var all []*pkgData
	for _, lp := range pkgs {
		if !strings.HasPrefix(lp.ImportPath, modPrefix) {
			continue
		}
		pd := &pkgData{lp: lp, info: &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}}
		var files []*ast.File
		for _, gf := range lp.GoFiles {
			p := filepath.Join(lp.Dir, gf)
			src, err := os.ReadFile(p)
			must(err)
			f, err := parser.ParseFile(fset, p, src, parser.ParseComments)
			must(err)
			pd.files = append(pd.files, fileInfo{f, src, p})
			files = append(files, f)
		}
		conf := types.Config{Importer: imp, Error: func(err error) { fmt.Fprintln(os.Stderr, "type error:", err) }}
		tp, _ := conf.Check(lp.ImportPath, fset, files, pd.info)
		pd.tpkg = tp
		checked[lp.ImportPath] = tp
		all = append(all, pd)
	}

	root, _ := os.Getwd()
	relFile := func(pos token.Pos) string {
		p := fset.Position(pos)
		r, err := filepath.Rel(root, p.Filename)
		if err != nil {
			r = p.Filename
		}
		return r + ":" + strconv.Itoa(p.Line)
	}

	// ---- pass 1: symbols
	type decl struct {
		sym  *Sym
		node ast.Node
		pd   *pkgData
	}
	var decls []decl
	typeSyms := map[string]*Sym{}
	for _, pd := range all {
		pk := rel(pd.lp.ImportPath)
		po := &pkgOut{}
		for _, fi := range pd.files {
			if fi.f.Doc != nil && po.Doc == "" {
				po.Doc = strings.TrimSpace(fi.f.Doc.Text())
			}
		}
		if po.Doc == "" {
			po.Doc = pkgNotes[pk]
		}
		for _, imp := range pd.lp.Imports {
			if strings.HasPrefix(imp, modPrefix) {
				po.Imports = append(po.Imports, rel(imp))
			}
		}
		res.Pkgs[pk] = po
		for _, fi := range pd.files {
			text := func(a, b token.Pos) string {
				return squash(string(fi.src[fset.Position(a).Offset:fset.Position(b).Offset]))
			}
			for _, d := range fi.f.Decls {
				switch x := d.(type) {
				case *ast.FuncDecl:
					s := &Sym{N: x.Name.Name, P: pk, F: relFile(x.Pos()), K: "func", Ex: x.Name.IsExported()}
					if x.Recv != nil && len(x.Recv.List) == 1 {
						s.K = "method"
						s.R = recvName(x.Recv.List[0].Type)
						s.ID = pk + "." + s.R + "." + s.N
					} else {
						s.ID = pk + "." + s.N
					}
					end := x.Type.End()
					s.S = text(x.Pos(), end)
					if x.Doc != nil {
						s.D = strings.TrimSpace(x.Doc.Text())
					}
					if x.Body != nil {
						s.Lines = fset.Position(x.End()).Line - fset.Position(x.Pos()).Line + 1
					}
					res.Syms[s.ID] = s
					decls = append(decls, decl{s, x, pd})
				case *ast.GenDecl:
					if x.Tok != token.TYPE {
						continue
					}
					for _, sp := range x.Specs {
						ts := sp.(*ast.TypeSpec)
						s := &Sym{N: ts.Name.Name, P: pk, F: relFile(ts.Pos()), K: "type", Ex: ts.Name.IsExported()}
						s.ID = pk + "." + s.N
						doc := ts.Doc
						if doc == nil && len(x.Specs) == 1 {
							doc = x.Doc
						}
						if doc != nil {
							s.D = strings.TrimSpace(doc.Text())
						}
						switch t := ts.Type.(type) {
						case *ast.StructType:
							s.K = "struct"
							s.S = "type " + s.N + " struct"
							for _, fld := range t.Fields.List {
								ty := text(fld.Type.Pos(), fld.Type.End())
								fd := ""
								if fld.Doc != nil {
									fd = strings.TrimSpace(fld.Doc.Text())
								} else if fld.Comment != nil {
									fd = strings.TrimSpace(fld.Comment.Text())
								}
								tag := ""
								if fld.Tag != nil {
									tag, _ = strconv.Unquote(fld.Tag.Value)
								}
								if len(fld.Names) == 0 {
									s.Fl = append(s.Fl, []string{ty, "(embedded)", fd, tag})
								}
								for _, nm := range fld.Names {
									s.Fl = append(s.Fl, []string{nm.Name, ty, fd, tag})
								}
							}
						case *ast.InterfaceType:
							s.K = "iface"
							s.S = "type " + s.N + " interface"
							for _, m := range t.Methods.List {
								md := ""
								if m.Doc != nil {
									md = strings.TrimSpace(m.Doc.Text())
								} else if m.Comment != nil {
									md = strings.TrimSpace(m.Comment.Text())
								}
								if len(m.Names) == 0 {
									s.Fl = append(s.Fl, []string{text(m.Type.Pos(), m.Type.End()), "(embedded)", md, ""})
									continue
								}
								ms := &Sym{N: m.Names[0].Name, P: pk, R: s.N, K: "imethod", F: relFile(m.Pos()), Ex: m.Names[0].IsExported(), D: md}
								ms.ID = s.ID + "." + ms.N
								ms.S = ms.N + text(m.Type.Pos(), m.Type.End())
								res.Syms[ms.ID] = ms
								s.Ms = append(s.Ms, ms.ID)
							}
						default:
							s.S = "type " + s.N + " " + text(ts.Type.Pos(), ts.Type.End())
						}
						res.Syms[s.ID] = s
						typeSyms[s.ID] = s
						decls = append(decls, decl{s, ts, pd})
					}
				}
			}
		}
	}
	// methods of types
	for _, s := range res.Syms {
		if s.K == "method" {
			if t := typeSyms[s.P+"."+s.R]; t != nil {
				t.Ms = append(t.Ms, s.ID)
			}
		}
	}

	// ---- pass 2: uses
	tableRE := buildTableRE(tables)
	idOf := func(obj types.Object) string {
		if obj == nil || obj.Pkg() == nil || !strings.HasPrefix(obj.Pkg().Path(), modPrefix) {
			return ""
		}
		pk := rel(obj.Pkg().Path())
		switch o := obj.(type) {
		case *types.Func:
			sig := o.Type().(*types.Signature)
			if r := sig.Recv(); r != nil {
				t := r.Type()
				if p, ok := t.(*types.Pointer); ok {
					t = p.Elem()
				}
				if n, ok := t.(*types.Named); ok {
					return pk + "." + n.Obj().Name() + "." + o.Name()
				}
				return ""
			}
			return pk + "." + o.Name()
		case *types.TypeName:
			if o.Parent() != o.Pkg().Scope() {
				return ""
			}
			return pk + "." + o.Name()
		}
		return ""
	}
	for _, d := range decls {
		s := d.sym
		uf, ut := set{}, set{}
		msgs, tops, tbs := set{}, set{}, set{}
		ast.Inspect(d.node, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				obj := d.pd.info.Uses[x]
				if obj == nil {
					return true
				}
				if c, ok := obj.(*types.Const); ok && c.Pkg() != nil && c.Pkg().Path() == modPrefix+"internal/bus" && c.Val().Kind().String() == "String" {
					v, _ := strconv.Unquote(c.Val().String())
					switch {
					case strings.HasPrefix(c.Name(), "Type"):
						msgs.add(v)
					case strings.HasPrefix(c.Name(), "Topic"):
						tops.add(v)
					}
					return true
				}
				id := idOf(obj)
				if id == "" || id == s.ID {
					return true
				}
				switch obj.(type) {
				case *types.Func:
					if _, ok := res.Syms[id]; ok {
						uf.add(id)
					}
				case *types.TypeName:
					if _, ok := res.Syms[id]; ok && id != s.P+"."+s.R {
						ut.add(id)
					}
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING && tableRE != nil {
					if v, err := strconv.Unquote(x.Value); err == nil {
						for _, m := range tableRE.FindAllStringSubmatch(v, -1) {
							tbs.add(strings.ToLower(m[1]))
						}
					}
				}
			}
			return true
		})
		if s.K == "type" || s.K == "struct" || s.K == "iface" {
			// a type uses nothing but the types of its fields
			uf = set{}
		}
		s.U, s.UT = uf.list(), ut.list()
		s.Msg, s.Top, s.Tb = msgs.list(), tops.list(), tbs.list()
	}

	// ---- HTTP routes: mux.HandleFunc("GET /x", handler)
	for _, d := range decls {
		fd, ok := d.node.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) != 2 {
				return true
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
				return true
			}
			lit, ok := c.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			pat, _ := strconv.Unquote(lit.Value)
			r := &Sym{K: "route", N: pat, P: d.sym.P, F: relFile(c.Pos()), Ex: true}
			r.ID = "route:" + d.sym.P + ":" + pat
			switch h := c.Args[1].(type) {
			case *ast.SelectorExpr:
				if id := idOf(d.pd.info.Uses[h.Sel]); id != "" && res.Syms[id] != nil {
					r.H = id
					res.Syms[id].Rt = append(res.Syms[id].Rt, r.ID)
				}
			case *ast.Ident:
				if id := idOf(d.pd.info.Uses[h]); id != "" && res.Syms[id] != nil {
					r.H = id
					res.Syms[id].Rt = append(res.Syms[id].Rt, r.ID)
				}
			}
			res.Syms[r.ID] = r
			return true
		})
	}

	// ---- interfaces and implementers
	var named []*types.Named
	for _, pd := range all {
		sc := pd.tpkg.Scope()
		for _, nm := range sc.Names() {
			if tn, ok := sc.Lookup(nm).(*types.TypeName); ok {
				if n, ok := tn.Type().(*types.Named); ok {
					named = append(named, n)
				}
			}
		}
	}
	nid := func(n *types.Named) string { return rel(n.Obj().Pkg().Path()) + "." + n.Obj().Name() }
	for _, in := range named {
		iface, ok := in.Underlying().(*types.Interface)
		if !ok || iface.NumMethods() == 0 || res.Syms[nid(in)] == nil {
			continue
		}
		for _, t := range named {
			if _, isI := t.Underlying().(*types.Interface); isI || t == in || res.Syms[nid(t)] == nil {
				continue
			}
			if types.Implements(t, iface) || types.Implements(types.NewPointer(t), iface) {
				res.Syms[nid(in)].Im = append(res.Syms[nid(in)].Im, nid(t))
				res.Syms[nid(t)].Is = append(res.Syms[nid(t)].Is, nid(in))
			}
		}
	}

	// an interface method without a comment borrows the comment of an implementation
	for _, s := range res.Syms {
		if s.K != "imethod" || s.D != "" {
			continue
		}
		for _, im := range res.Syms[s.P+"."+s.R].Im {
			if m := res.Syms[im+"."+s.N]; m != nil && m.D != "" {
				s.D = m.D
				break
			}
		}
	}

	// ---- used-by, notes, sorting
	for id, s := range res.Syms {
		for _, t := range s.U {
			res.Syms[t].UB = append(res.Syms[t].UB, id)
		}
		for _, t := range s.UT {
			res.Syms[t].UB = append(res.Syms[t].UB, id)
		}
		if s.D == "" {
			if n, ok := notes[id]; ok {
				s.D, s.Note = n, true
			}
		}
	}
	for _, s := range res.Syms {
		for _, l := range []*[]string{&s.Ms, &s.UB, &s.Im, &s.Is, &s.Rt} {
			sort.Strings(*l)
			*l = uniq(*l)
		}
	}

	// ---- containers
	for _, c := range containers {
		co := &contOut{Pkgs: c.Pkgs}
		own := map[string]bool{}
		for _, p := range c.Pkgs {
			own[p] = true
		}
		// linked chronomap packages that are not own = shared
		linked := set{}
		for _, p := range c.Pkgs {
			for _, q := range res.Pkgs[p].Imports {
				linked.add(q)
			}
		}
		for changed := true; changed; {
			changed = false
			for q := range linked {
				for _, r := range res.Pkgs[q].Imports {
					if !linked[r] {
						linked.add(r)
						changed = true
					}
				}
			}
		}
		// reachability into shared packages
		in := set{}
		var queue []string
		push := func(id string) {
			if id != "" && !in[id] && res.Syms[id] != nil {
				in.add(id)
				queue = append(queue, id)
			}
		}
		for id, s := range res.Syms {
			if own[s.P] {
				push(id)
			}
		}
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			s := res.Syms[id]
			for _, t := range s.U {
				push(t)
			}
			for _, t := range s.UT {
				push(t)
			}
			for _, t := range s.Ms {
				push(t)
			}
			if s.H != "" {
				push(s.H)
			}
		}
		shared := set{}
		for id := range in {
			if p := res.Syms[id].P; !own[p] {
				if linked[p] {
					shared.add(p)
				} else {
					delete(in, id)
				}
			}
		}
		co.Shared = shared.list()
		co.Syms = in.list()
		res.Cont[c.ID] = co
	}

	buf, err := json.Marshal(res)
	must(err)
	if *outFile != "" {
		must(os.WriteFile(*outFile, buf, 0o644))
		return
	}
	inject(buf)
	n := map[string]int{}
	for _, s := range res.Syms {
		n[s.K]++
	}
	fmt.Println("appmap:", len(res.Syms), "symbols", n, "-> "+htmlPath)
	for _, c := range containers {
		und := 0
		for _, id := range res.Cont[c.ID].Syms {
			if s := res.Syms[id]; s.D == "" && s.K != "route" {
				und++
			}
		}
		fmt.Printf("  %-7s %4d symbols, shared %v, without description: %d\n", c.ID, len(res.Cont[c.ID].Syms), res.Cont[c.ID].Shared, und)
	}
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(p string) (*types.Package, error) { return f(p) }

type set map[string]bool

func (s set) add(v string) { s[v] = true }
func (s set) list() []string {
	var r []string
	for k := range s {
		r = append(r, k)
	}
	sort.Strings(r)
	return r
}

func uniq(a []string) []string {
	var r []string
	for i, v := range a {
		if i == 0 || v != a[i-1] {
			r = append(r, v)
		}
	}
	return r
}

var ws = regexp.MustCompile(`\s+`)

func squash(s string) string { return strings.TrimSpace(ws.ReplaceAllString(s, " ")) }

func recvName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return recvName(x.X)
	case *ast.Ident:
		return x.Name
	case *ast.IndexExpr:
		return recvName(x.X)
	case *ast.IndexListExpr:
		return recvName(x.X)
	}
	return "?"
}

func goList() []listPkg {
	cmd := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Dir,GoFiles,Export,Standard,Imports", "./cmd/...", "./internal/...", "./data/...")
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	must(err)
	var r []listPkg
	dec := json.NewDecoder(bytes.NewReader(b))
	for dec.More() {
		var p listPkg
		must(dec.Decode(&p))
		r = append(r, p)
	}
	return r
}

var createRE = regexp.MustCompile(`(?i)create\s+table\s+(?:if\s+not\s+exists\s+)?([a-z_][a-z0-9_]*)`)

func migrationTables() []string {
	files, _ := filepath.Glob("migrations/*.sql")
	s := set{}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, m := range createRE.FindAllStringSubmatch(string(b), -1) {
			s.add(strings.ToLower(m[1]))
		}
	}
	return s.list()
}

func buildTableRE(tables []string) *regexp.Regexp {
	if len(tables) == 0 {
		return nil
	}
	sort.Slice(tables, func(i, j int) bool { return len(tables[i]) > len(tables[j]) })
	return regexp.MustCompile(`(?i)\b(?:from|join|into|update|table)\s+(?:only\s+)?(` + strings.Join(tables, "|") + `)\b`)
}

// readNotes reads notes.txt: "id text" per line (the id ends at the first space);
// lines starting with # are comments.
func readNotes() map[string]string {
	m := map[string]string{}
	f, err := os.Open(notesPath)
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if i := strings.Index(l, " "); i > 0 {
			m[l[:i]] = strings.TrimSpace(l[i+1:])
		}
	}
	return m
}

func inject(js []byte) {
	b, err := os.ReadFile(htmlPath)
	must(err)
	s := string(b)
	i, j := strings.Index(s, beginMark), strings.Index(s, endMark)
	if i < 0 || j < i {
		must(fmt.Errorf("%s has no %s ... %s block", htmlPath, beginMark, endMark))
	}
	// "</" would end the script element
	safe := strings.ReplaceAll(string(js), "</", `<\/`)
	safe = strings.ReplaceAll(safe, "\u2028", `\u2028`)
	safe = strings.ReplaceAll(safe, "\u2029", `\u2029`)
	s = s[:i+len(beginMark)] + "\nconst CODE=" + safe + ";\n" + s[j:]
	must(os.WriteFile(htmlPath, []byte(s), 0o644))
}
