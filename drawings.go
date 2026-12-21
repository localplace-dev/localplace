package main

// The project map: a project's pages, API routes, database tables, how they
// connect, outside services, tests and setup, made by localplace from the
// code itself (no AI). A version's map is compared with where it started,
// and what it changed is marked.
//
// Reading is pattern-based, for common setups: Express/Hono/Fastify-style
// routes, Next.js app and pages routes, Flask/FastAPI decorators, Go
// net/http handlers, SQL migrations and SQL in code, Prisma models, HTML
// pages and the scripts they load. It's a map, not a proof: anything it
// can't place is left out rather than guessed.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type drawSet struct {
	Project  string       `json:"project"`
	Rev      string       `json:"rev"` // commit, or "working" for files on disk
	Pages    []drawPage   `json:"pages"`
	Routes   []drawRoute  `json:"routes"`
	Tables   []drawTable  `json:"tables"`
	Tests    []drawTest   `json:"tests"`
	Services []string     `json:"services"` // outside services and the database kind
	Env      []string     `json:"env"`      // settings it needs (.env.example keys)
	Scripts  []drawScript `json:"scripts"`  // package.json scripts that matter

	defs []string // every file that defines or changes a table
}

type drawPage struct {
	Path     string   `json:"path"` // URL path
	File     string   `json:"file"`
	Code     []string `json:"code"`     // scripts it loads (and what they import)
	Calls    []string `json:"calls"`    // "GET /api/products"
	Links    []string `json:"links"`    // other pages it links to
	Controls []string `json:"controls"` // "button: Add", "input: search"
	Sum      string   `json:"sum"`      // fingerprint of its markup and code
}

type drawRoute struct {
	Method string   `json:"method"`
	Path   string   `json:"path"`
	File   string   `json:"file"`
	Line   int      `json:"line"`
	Reads  []string `json:"reads"`
	Writes []string `json:"writes"`
	Uses   []string `json:"uses"` // the app's own functions it calls, two levels deep: "file: fn, fn"
	Sum    string   `json:"sum"`  // fingerprint of its code, to spot edits
	body   string
	Pages  []string `json:"pages"` // pages that call it
	Tests  []string `json:"tests"` // test files that hit it
}

type drawTable struct {
	Name    string   `json:"name"`
	File    string   `json:"file"`
	Columns []string `json:"columns"`
}

type drawTest struct {
	File  string `json:"file"`
	Cases int    `json:"cases"`
}

type drawScript struct {
	Name, Cmd string
}

// ---------------------------------------------------------------- sources

// drawSource is the files of one version: a commit in git, or a folder.
type drawSource interface {
	list() []string
	read(name string) []byte
}

type gitSource struct {
	root, rev string
	names     []string
}

func newGitSource(root, rev string) (*gitSource, error) {
	out, err := exec.Command("git", "-C", root, "ls-tree", "-r", "-z", "--name-only", rev).Output()
	if err != nil {
		return nil, fmt.Errorf("can't read %s in %s: %v", rev, root, err)
	}
	g := &gitSource{root: root, rev: rev}
	for _, n := range strings.Split(string(out), "\x00") {
		if n != "" {
			g.names = append(g.names, n)
		}
	}
	return g, nil
}

func (g *gitSource) list() []string { return g.names }
func (g *gitSource) read(name string) []byte {
	b, _ := exec.Command("git", "-C", g.root, "show", g.rev+":"+name).Output()
	return b
}

type dirSource struct{ root string }

func (d dirSource) list() []string {
	var out []string
	filepath.WalkDir(d.root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(d.root, p)
		rel = filepath.ToSlash(rel)
		if e.IsDir() {
			if rel != "." && drawSkipDir(e.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		out = append(out, rel)
		return nil
	})
	return out
}

func (d dirSource) read(name string) []byte {
	b, _ := os.ReadFile(filepath.Join(d.root, filepath.FromSlash(name)))
	return b
}

func drawSkipDir(n string) bool {
	switch n {
	case "node_modules", ".git", "dist", "build", "out", ".next", ".nuxt", ".svelte-kit", "coverage", "vendor",
		"__pycache__", ".venv", "venv", "env", ".localplace", "target", ".turbo", ".cache", "data":
		return true
	}
	return false
}

func drawSkipFile(n string) bool {
	for _, part := range strings.Split(path.Dir(n), "/") {
		if part != "." && drawSkipDir(part) {
			return true
		}
	}
	b := path.Base(n)
	return strings.HasSuffix(b, ".min.js") || strings.HasSuffix(b, ".map") || b == "package-lock.json" ||
		b == "yarn.lock" || b == "pnpm-lock.yaml"
}

// ---------------------------------------------------------------- reading

var (
	reJSRoute    = regexp.MustCompile(`\b(?:app|router|server|api|r|fastify|hono)\.(get|post|put|patch|delete|all)\(\s*(['"` + "`" + `])(/[^'"` + "`" + `]*)['"` + "`" + `]`)
	rePyRoute    = regexp.MustCompile(`@\w+\.(get|post|put|patch|delete|route)\(\s*['"](/[^'"]*)['"]([^)]*)`)
	rePyMethods  = regexp.MustCompile(`methods\s*=\s*\[([^\]]*)\]`)
	reGoRoute    = regexp.MustCompile(`\.HandleFunc\(\s*"(?:(GET|POST|PUT|PATCH|DELETE) )?(/[^"]*)"`)
	reNextMethod = regexp.MustCompile(`export\s+(?:async\s+)?function\s+(GET|POST|PUT|PATCH|DELETE)\b`)
	reCreate     = regexp.MustCompile(`(?is)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?["` + "`" + `]?(\w+)["` + "`" + `]?\s*\((.*?)\)\s*;`)
	reAlterAdd   = regexp.MustCompile(`(?i)ALTER\s+TABLE\s+["` + "`" + `]?(\w+)["` + "`" + `]?\s+ADD\s+(?:COLUMN\s+)?["` + "`" + `]?(\w+)`)
	rePrisma     = regexp.MustCompile(`(?s)model\s+(\w+)\s*\{(.*?)\n\}`)
	reWrite      = regexp.MustCompile(`(?i)\b(?:INSERT\s+(?:OR\s+\w+\s+)?INTO|UPDATE|DELETE\s+FROM)\s+["` + "`" + `]?(\w+)`)
	reRead       = regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+["` + "`" + `]?(\w+)`)
	rePrismaUse  = regexp.MustCompile(`\bprisma\.(\w+)\.(find\w*|count|aggregate|groupBy|create\w*|update\w*|delete\w*|upsert)`)
	reFetch      = regexp.MustCompile(`\b(?:fetch|axios\.(get|post|put|patch|delete))\(\s*(['"` + "`" + `])(/[^'"` + "`" + `?$]*)`)
	reMount      = regexp.MustCompile(`\.use\(\s*['"](/[\w\-/]+)['"]\s*,`)
	reLiteral    = regexp.MustCompile(`(['"` + "`" + `])(/[\w\-./]+)`)
	reMethodOpt  = regexp.MustCompile(`method\s*:\s*['"](\w+)['"]`)
	reScriptSrc  = regexp.MustCompile(`<script[^>]*\bsrc\s*=\s*["']([^"']+)["']`)
	reImport     = regexp.MustCompile(`(?m)(?:^|\s)import\s+(?:[^'"]*?\s+from\s+)?['"](\.{1,2}/[^'"]+|/[^'"]+)['"]`)
	reHref       = regexp.MustCompile(`href\s*=\s*["'](/[^"'#?]*)["']`)
	reHTMLCtl    = regexp.MustCompile(`(?is)<(button|input|select|textarea|form)\b([^>]*)>(?:([^<]{0,60}))?`)
	reJSCtl      = regexp.MustCompile(`createElement\(\s*['"](button|input|select|textarea|form)['"]`)
	reAttr       = regexp.MustCompile(`\b(type|name|placeholder|aria-label|id)\s*=\s*["']([^"']*)["']`)
	reTestCase   = regexp.MustCompile(`(?m)(?:^|[^\w.])(?:test|it)\s*\(\s*['"` + "`" + `]|^\s*def\s+test_\w+|^func\s+Test\w+`)
	reFuncDef    = regexp.MustCompile(`(?m)(?:function\s+(\w+)\s*\(|(?:const|let)\s+(\w+)\s*=\s*(?:async\s*)?\(|^\s*def\s+(\w+)\s*\(|^func\s+(\w+)\s*\()`)
	reCallName   = regexp.MustCompile(`\b([A-Za-z_]\w*)\s*\(`)
)

var drawCodeExt = map[string]bool{".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true, ".py": true, ".go": true}

var drawServices = map[string]string{
	"stripe": "Stripe (payments)", "@sendgrid/mail": "SendGrid (email)", "nodemailer": "email (SMTP)", "resend": "Resend (email)",
	"postmark": "Postmark (email)", "twilio": "Twilio (texts)", "openai": "OpenAI", "@anthropic-ai/sdk": "Anthropic (Claude)",
	"@supabase/supabase-js": "Supabase", "firebase": "Firebase", "firebase-admin": "Firebase", "pg": "Postgres",
	"postgres": "Postgres", "mysql2": "MySQL", "mysql": "MySQL", "redis": "Redis", "ioredis": "Redis", "mongoose": "MongoDB",
	"mongodb": "MongoDB", "better-sqlite3": "SQLite", "sqlite3": "SQLite", "@prisma/client": "Prisma",
	"@aws-sdk/client-s3": "AWS S3 (files)", "@clerk/nextjs": "Clerk (sign-in)", "next-auth": "NextAuth (sign-in)",
	"@auth0/nextjs-auth0": "Auth0 (sign-in)", "@vercel/postgres": "Postgres", "drizzle-orm": "Drizzle",
}

// readDrawSet reads one version's files into a project map.
func readDrawSet(project, rev string, src drawSource) *drawSet {
	ds := &drawSet{Project: project, Rev: rev, Pages: []drawPage{}, Routes: []drawRoute{}, Tables: []drawTable{},
		Tests: []drawTest{}, Services: []string{}, Env: []string{}}
	names := []string{}
	for _, n := range src.list() {
		if !drawSkipFile(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	files := map[string]string{}
	get := func(n string) string {
		if s, ok := files[n]; ok {
			return s
		}
		b := src.read(n)
		if len(b) > 400_000 || bytes.IndexByte(b, 0) >= 0 {
			b = nil
		}
		files[n] = string(b)
		return files[n]
	}

	// Tables: SQL files, SQL in code, Prisma.
	tables := map[string]*drawTable{}
	addCol := func(t, file string, cols ...string) {
		key := strings.ToLower(t)
		if tables[key] == nil {
			tables[key] = &drawTable{Name: t, File: file, Columns: []string{}}
		}
		for _, c := range cols {
			if c != "" && !containsFold(tables[key].Columns, c) {
				tables[key].Columns = append(tables[key].Columns, c)
			}
		}
	}
	models := map[string]bool{} // Prisma models, so relation fields aren't taken for columns
	for _, n := range names {
		if path.Ext(n) == ".prisma" {
			for _, m := range rePrisma.FindAllStringSubmatch(get(n), -1) {
				models[m[1]] = true
			}
		}
	}
	for _, n := range names {
		ext := path.Ext(n)
		if ext != ".sql" && !drawCodeExt[ext] && ext != ".prisma" {
			continue
		}
		s := get(n)
		for _, m := range reCreate.FindAllStringSubmatch(s, -1) {
			addCol(m[1], n, sqlColumns(m[2])...)
		}
		for _, m := range reAlterAdd.FindAllStringSubmatch(s, -1) {
			if !sqlKeyword(m[2]) {
				addCol(m[1], n, m[2])
			}
		}
		if reCreate.MatchString(s) || reAlterAdd.MatchString(s) || (ext == ".prisma" && rePrisma.MatchString(s)) {
			ds.defs = append(ds.defs, n)
		}
		if ext == ".prisma" {
			for _, m := range rePrisma.FindAllStringSubmatch(s, -1) {
				var cols []string
				for _, ln := range strings.Split(m[2], "\n") {
					f := strings.Fields(ln)
					if len(f) >= 2 && !strings.HasPrefix(f[0], "@") && !strings.HasPrefix(f[0], "//") {
						typ := strings.TrimRight(f[1], "?[]")
						if models[typ] || strings.HasSuffix(f[1], "[]") {
							continue // a relation, not a column
						}
						cols = append(cols, f[0])
					}
				}
				addCol(m[1], n, cols...)
			}
		}
	}
	for _, t := range tables {
		ds.Tables = append(ds.Tables, *t)
	}
	sort.Slice(ds.Tables, func(i, j int) bool { return ds.Tables[i].Name < ds.Tables[j].Name })

	// Helper functions anywhere in the code, so a route that calls one
	// gets the tables that function touches.
	funcs := map[string]string{}    // name -> body text
	funcFile := map[string]string{} // name -> the file defining it
	for _, n := range names {
		if !drawCodeExt[path.Ext(n)] || isTestFile(n) {
			continue
		}
		s := get(n)
		locs := reFuncDef.FindAllStringSubmatchIndex(s, -1)
		for i, l := range locs {
			name := ""
			for g := 1; g <= 4; g++ {
				if l[2*g] >= 0 {
					name = s[l[2*g]:l[2*g+1]]
				}
			}
			end := len(s)
			if i+1 < len(locs) {
				end = locs[i+1][0]
			}
			if name != "" && funcs[name] == "" {
				funcs[name] = s[l[0]:min(end, l[0]+6000)]
				funcFile[name] = n
			}
		}
	}
	touch := func(body string) (reads, writes []string) {
		scan := body
		for _, c := range reCallName.FindAllStringSubmatch(body, -1) {
			if f, ok := funcs[c[1]]; ok && !strings.Contains(body, f) {
				scan += "\n" + f
			}
		}
		w := map[string]bool{}
		for _, m := range reWrite.FindAllStringSubmatch(scan, -1) {
			if t := tables[strings.ToLower(m[1])]; t != nil {
				w[t.Name] = true
			}
		}
		r := map[string]bool{}
		for _, m := range reRead.FindAllStringSubmatch(scan, -1) {
			if t := tables[strings.ToLower(m[1])]; t != nil && !w[t.Name] {
				r[t.Name] = true
			}
		}
		for _, m := range rePrismaUse.FindAllStringSubmatch(scan, -1) {
			if t := tables[strings.ToLower(m[1])]; t != nil {
				if strings.HasPrefix(m[2], "find") || m[2] == "count" || m[2] == "aggregate" || m[2] == "groupBy" {
					if !w[t.Name] {
						r[t.Name] = true
					}
				} else {
					w[t.Name] = true
					delete(r, t.Name)
				}
			}
		}
		return keys(r), keys(w)
	}

	// Routes. Routers mounted under one prefix (Router().use("/api", api))
	// get it in front of their paths.
	mounts := map[string]bool{}
	for _, n := range names {
		if ext := path.Ext(n); drawCodeExt[ext] && ext != ".py" && ext != ".go" && !isTestFile(n) {
			for _, m := range reMount.FindAllStringSubmatch(get(n), -1) {
				mounts[strings.TrimRight(m[1], "/")] = true
			}
		}
	}
	mountPrefix := ""
	if len(mounts) == 1 {
		for k := range mounts {
			mountPrefix = k
		}
	}
	for _, n := range names {
		ext := path.Ext(n)
		if !drawCodeExt[ext] || isTestFile(n) {
			continue
		}
		s := get(n)
		type hit struct {
			method, path string
			at           int
		}
		var hits []hit
		switch ext {
		case ".py":
			for _, m := range rePyRoute.FindAllStringSubmatchIndex(s, -1) {
				verb, p, rest := s[m[2]:m[3]], s[m[4]:m[5]], s[m[6]:m[7]]
				if verb == "route" {
					verb = "GET"
					if mm := rePyMethods.FindStringSubmatch(rest); mm != nil {
						verb = strings.ToUpper(strings.Trim(strings.Split(mm[1], ",")[0], ` '"`))
					}
				}
				hits = append(hits, hit{strings.ToUpper(verb), p, m[0]})
			}
		case ".go":
			for _, m := range reGoRoute.FindAllStringSubmatchIndex(s, -1) {
				verb := "ANY"
				if m[2] >= 0 {
					verb = s[m[2]:m[3]]
				}
				hits = append(hits, hit{verb, s[m[4]:m[5]], m[0]})
			}
		default:
			for _, m := range reJSRoute.FindAllStringSubmatchIndex(s, -1) {
				hits = append(hits, hit{strings.ToUpper(s[m[2]:m[3]]), s[m[6]:m[7]], m[0]})
			}
			if p, ok := nextRoutePath(n); ok {
				for _, m := range reNextMethod.FindAllStringSubmatchIndex(s, -1) {
					hits = append(hits, hit{s[m[2]:m[3]], p, m[0]})
				}
			}
		}
		sort.Slice(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
		onRouter := func(at int) bool { // router.get(...), not app.get(...)
			w := s[at:]
			if i := strings.IndexByte(w, '.'); i > 0 {
				w = w[:i]
			}
			switch w {
			case "router", "api", "r":
				return true
			}
			return false
		}
		for i, h := range hits {
			end := len(s)
			if i+1 < len(hits) && hits[i+1].at > h.at {
				end = hits[i+1].at
			}
			if e := handlerEnd(s, h.at, ext); e > h.at && e < end {
				end = e
			}
			r, w := touch(s[h.at:end])
			p := h.path
			if mountPrefix != "" && (ext == ".js" || ext == ".ts" || ext == ".mjs" || ext == ".cjs") && onRouter(h.at) && !strings.HasPrefix(p, mountPrefix+"/") && p != mountPrefix {
				p = strings.TrimSuffix(mountPrefix+p, "/")
			}
			ds.Routes = append(ds.Routes, drawRoute{Method: h.method, Path: p, File: n, Sum: drawSum(s[h.at:end]), body: s[h.at:end],
				Line: strings.Count(s[:h.at], "\n") + 1, Reads: r, Writes: w, Pages: []string{}, Tests: []string{}})
		}
	}

	// What each route's code calls in the app's own code, two levels deep,
	// grouped by file: where to look to change what it does.
	for i := range ds.Routes {
		r := &ds.Routes[i]
		byFile := map[string][]string{}
		seen := map[string]bool{}
		var walk func(body string, depth int)
		walk = func(body string, depth int) {
			for _, c := range reCallName.FindAllStringSubmatch(body, -1) {
				name := c[1]
				f, ok := funcFile[name]
				if !ok || seen[name] || len(seen) >= 12 {
					continue
				}
				seen[name] = true
				byFile[f] = append(byFile[f], name)
				if depth < 2 {
					walk(funcs[name], depth+1)
				}
			}
		}
		walk(r.body, 1)
		files := make([]string, 0, len(byFile))
		for f := range byFile {
			files = append(files, f)
		}
		sort.Strings(files)
		r.Uses = []string{}
		for _, f := range files {
			r.Uses = append(r.Uses, f+": "+strings.Join(byFile[f], ", "))
		}
	}

	// Pages: HTML files and Next.js pages, and what their code calls.
	codeOf := func(start string) []string {
		seen := map[string]bool{}
		var walk func(f string)
		walk = func(f string) {
			if seen[f] || !have[f] || len(seen) > 40 {
				return
			}
			seen[f] = true
			for _, m := range reImport.FindAllStringSubmatch(get(f), -1) {
				for _, c := range resolveImport(f, m[1], have) {
					walk(c)
				}
			}
		}
		walk(start)
		return keys(seen)
	}
	addPage := func(urlPath, file string, code []string, html string) {
		pg := drawPage{Path: urlPath, File: file, Code: code, Calls: []string{}, Links: []string{}, Controls: []string{}}
		calls, links, ctls := map[string]bool{}, map[string]bool{}, map[string]bool{}
		texts := []string{html}
		for _, c := range code {
			texts = append(texts, get(c))
		}
		for _, t := range texts {
			for _, m := range reFetch.FindAllStringSubmatchIndex(t, -1) {
				method := "GET"
				if m[2] >= 0 {
					method = strings.ToUpper(t[m[2]:m[3]])
				} else if e := handlerEnd(t, m[0], ".js"); e > m[1] {
					if mm := reMethodOpt.FindStringSubmatch(t[m[1]:e]); mm != nil {
						method = strings.ToUpper(mm[1])
					}
				}
				calls[method+" "+strings.TrimRight(t[m[6]:m[7]], "/")] = true
			}
			// Addresses built before the call (const url = "/api/x?q=..."):
			// any string that is one of the app's own routes.
			for _, m := range reLiteral.FindAllStringSubmatchIndex(t, -1) {
				lit := strings.TrimRight(t[m[4]:m[5]], "/")
				method := "GET"
				eol := strings.IndexByte(t[m[1]:], '\n')
				if eol < 0 {
					eol = len(t) - m[1]
				}
				if mm := reMethodOpt.FindStringSubmatch(t[m[1] : m[1]+eol]); mm != nil {
					method = strings.ToUpper(mm[1])
				}
				for _, r := range ds.Routes {
					if (r.Method == method || r.Method == "ALL" || r.Method == "ANY") && routeMatches(r.Path, lit) && lit != "" {
						calls[method+" "+lit] = true
					}
				}
			}
			for _, m := range reHref.FindAllStringSubmatch(t, -1) {
				if !strings.HasPrefix(m[1], "/src/") && !strings.HasPrefix(m[1], "/api/") && !strings.Contains(path.Base(m[1]), ".css") && m[1] != urlPath {
					links[m[1]] = true
				}
			}
			for _, m := range reHTMLCtl.FindAllStringSubmatch(t, -1) {
				ctls[controlName(m[1], m[2], m[3])] = true
			}
			for _, m := range reJSCtl.FindAllStringSubmatch(t, -1) {
				ctls[strings.ToLower(m[1])+" (made by code)"] = true
			}
		}
		pg.Calls, pg.Links, pg.Controls = keys(calls), keys(links), keys(ctls)
		pg.Sum = drawSum(strings.Join(texts, "\n"))
		ds.Pages = append(ds.Pages, pg)
	}
	for _, n := range names {
		switch {
		case path.Ext(n) == ".html":
			urlPath := "/" + strings.TrimPrefix(strings.TrimPrefix(n, "public/"), "static/")
			urlPath = strings.TrimSuffix(urlPath, "index.html")
			if strings.HasPrefix(n, "tests/") || strings.Contains(n, "/fixtures/") {
				continue
			}
			html := get(n)
			var code []string
			for _, m := range reScriptSrc.FindAllStringSubmatch(html, -1) {
				for _, f := range resolveImport(n, m[1], have) {
					code = append(code, codeOf(f)...)
				}
			}
			addPage(urlPath, n, dedupe(code), html)
		default:
			if p, ok := nextPagePath(n); ok {
				addPage(p, n, codeOf(n), "")
			}
		}
	}
	sort.Slice(ds.Pages, func(i, j int) bool { return ds.Pages[i].Path < ds.Pages[j].Path })

	// Which pages call which routes.
	for i := range ds.Routes {
		r := &ds.Routes[i]
		for _, pg := range ds.Pages {
			for _, c := range pg.Calls {
				if m, p, _ := strings.Cut(c, " "); (m == r.Method || r.Method == "ALL" || r.Method == "ANY") && routeMatches(r.Path, p) {
					r.Pages = appendUnique(r.Pages, pg.Path)
				}
			}
		}
	}

	// Tests, and which routes they hit.
	for _, n := range names {
		if !isTestFile(n) {
			continue
		}
		s := get(n)
		ds.Tests = append(ds.Tests, drawTest{File: n, Cases: len(reTestCase.FindAllString(s, -1))})
		// Functions the test imports from the app's own code: a route that
		// calls one of them is covered too (service-level tests).
		imported := map[string]bool{}
		for _, m := range reImport.FindAllStringSubmatch(s, -1) {
			for _, f := range resolveImport(n, m[1], have) {
				imported[f] = true
			}
		}
		for i := range ds.Routes {
			hit := testHits(s, ds.Routes[i], ds.Routes)
			if !hit && len(imported) > 0 {
				for _, c := range reCallName.FindAllStringSubmatch(ds.Routes[i].body, -1) {
					if imported[funcFile[c[1]]] && strings.Contains(s, c[1]) {
						hit = true
						break
					}
				}
			}
			if hit {
				ds.Routes[i].Tests = appendUnique(ds.Routes[i].Tests, n)
			}
		}
	}

	// Services, settings and scripts.
	svc := map[string]bool{}
	if pj := get("package.json"); pj != "" {
		var p struct {
			Scripts map[string]string `json:"scripts"`
			Deps    map[string]string `json:"dependencies"`
			Dev     map[string]string `json:"devDependencies"`
		}
		json.Unmarshal([]byte(pj), &p)
		for d := range p.Deps {
			if s, ok := drawServices[d]; ok {
				svc[s] = true
			}
		}
		for _, k := range []string{"setup", "dev", "start", "build", "test", "migrate", "seed", "lint"} {
			if v, ok := p.Scripts[k]; ok {
				ds.Scripts = append(ds.Scripts, drawScript{k, v})
			}
		}
	}
	for _, n := range names {
		if drawCodeExt[path.Ext(n)] && strings.Contains(get(n), `"node:sqlite"`) {
			svc["SQLite"] = true
		}
	}
	ds.Services = keys(svc)
	for _, n := range []string{".env.example", ".env.sample", ".env.template"} {
		sc := bufio.NewScanner(strings.NewReader(get(n)))
		for sc.Scan() {
			ln := strings.TrimSpace(sc.Text())
			if k, _, ok := strings.Cut(ln, "="); ok && !strings.HasPrefix(ln, "#") {
				ds.Env = appendUnique(ds.Env, strings.TrimPrefix(strings.TrimSpace(k), "export "))
			}
		}
	}
	return ds
}

// handlerEnd finds where a route's handler ends: the call's closing
// parenthesis (JS, Go), or the end of the decorated function (Python).
// -1 when it can't tell.
func handlerEnd(s string, at int, ext string) int {
	if ext == ".py" {
		// Past the decorator and the def line, up to the next line that
		// starts at the left edge.
		i := strings.Index(s[at:], "\ndef ")
		if i < 0 {
			i = strings.Index(s[at:], "\nasync def ")
		}
		if i < 0 {
			return -1
		}
		rest := s[at+i+1:]
		lines := strings.SplitAfter(rest, "\n")
		n := at + i + 1 + len(lines[0])
		for _, ln := range lines[1:] {
			if ln != "" && ln != "\n" && ln[0] != ' ' && ln[0] != '\t' && ln[0] != '\r' {
				return n
			}
			n += len(ln)
		}
		return n
	}
	open := strings.IndexByte(s[at:], '(')
	if open < 0 {
		return -1
	}
	depth := 0
	var quote byte
	for i := at + open; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '/':
			if i+1 < len(s) && s[i+1] == '/' {
				if j := strings.IndexByte(s[i:], '\n'); j > 0 {
					i += j
				}
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

// drawSum fingerprints code, ignoring spacing.
func drawSum(s string) string {
	h := sha256.Sum256([]byte(strings.Join(strings.Fields(s), " ")))
	return hex.EncodeToString(h[:6])
}

func sqlKeyword(w string) bool {
	switch strings.ToUpper(w) {
	case "CONSTRAINT", "FOREIGN", "PRIMARY", "UNIQUE", "CHECK", "INDEX", "KEY":
		return true
	}
	return false
}

func sqlColumns(body string) []string {
	var cols []string
	depth, start := 0, 0
	parts := []string{}
	for i, r := range body {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, body[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, body[start:])
	for _, p := range parts {
		f := strings.Fields(p)
		if len(f) == 0 {
			continue
		}
		switch strings.ToUpper(f[0]) {
		case "PRIMARY", "FOREIGN", "UNIQUE", "CHECK", "CONSTRAINT", "KEY", "INDEX":
			continue
		}
		cols = append(cols, strings.Trim(f[0], "\"`[]"))
	}
	return cols
}

func controlName(tag, attrs, text string) string {
	tag = strings.ToLower(tag)
	label := strings.TrimSpace(text)
	at := map[string]string{}
	for _, m := range reAttr.FindAllStringSubmatch(attrs, -1) {
		at[strings.ToLower(m[1])] = m[2]
	}
	if tag == "input" && at["type"] == "hidden" {
		return "input (hidden)"
	}
	for _, k := range []string{"aria-label", "placeholder", "name", "id"} {
		if label == "" && at[k] != "" {
			label = at[k]
		}
	}
	if tag == "input" && at["type"] != "" && at["type"] != "text" {
		tag = "input " + at["type"]
	}
	if label == "" || strings.Contains(label, "${") {
		return tag
	}
	if len(label) > 40 {
		label = label[:40] + "…"
	}
	return tag + ": " + label
}

func resolveImport(from, spec string, have map[string]bool) []string {
	var base string
	if strings.HasPrefix(spec, "/") {
		base = strings.TrimPrefix(spec, "/")
		if !have[base] && have["public/"+base] {
			base = "public/" + base
		}
	} else {
		base = path.Join(path.Dir(from), spec)
	}
	for _, c := range []string{base, base + ".js", base + ".ts", base + ".tsx", base + ".jsx", base + ".mjs", base + "/index.js", base + "/index.ts", base + "/index.tsx"} {
		if have[c] && drawCodeExt[path.Ext(c)] {
			return []string{c}
		}
	}
	return nil
}

// nextRoutePath: app/api/orders/[id]/route.ts -> /api/orders/:id;
// pages/api/orders.ts -> /api/orders.
func nextRoutePath(n string) (string, bool) {
	n = strings.TrimPrefix(n, "src/")
	if strings.HasPrefix(n, "app/") && strings.HasPrefix(path.Base(n), "route.") {
		return nextSegs(path.Dir(strings.TrimPrefix(n, "app"))), true
	}
	if strings.HasPrefix(n, "pages/api/") {
		p := strings.TrimSuffix(n, path.Ext(n))
		return nextSegs(strings.TrimSuffix(strings.TrimPrefix(p, "pages"), "/index")), true
	}
	return "", false
}

func nextPagePath(n string) (string, bool) {
	n = strings.TrimPrefix(n, "src/")
	ext := path.Ext(n)
	if ext != ".tsx" && ext != ".jsx" && ext != ".js" && ext != ".ts" {
		return "", false
	}
	if strings.HasPrefix(n, "app/") && strings.HasPrefix(path.Base(n), "page.") {
		return nextSegs(path.Dir(strings.TrimPrefix(n, "app"))), true
	}
	if strings.HasPrefix(n, "pages/") && !strings.HasPrefix(n, "pages/api/") && !strings.HasPrefix(path.Base(n), "_") {
		p := strings.TrimSuffix(strings.TrimPrefix(n, "pages"), ext)
		return nextSegs(strings.TrimSuffix(p, "/index")), true
	}
	return "", false
}

func nextSegs(p string) string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		switch {
		case s == "" || s == "." || strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")"):
		case strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"):
			out = append(out, ":"+strings.Trim(s, "[]."))
		default:
			out = append(out, s)
		}
	}
	return "/" + strings.Join(out, "/")
}

func routeMatches(route, p string) bool {
	rs, ps := strings.Split(strings.Trim(route, "/"), "/"), strings.Split(strings.Trim(p, "/"), "/")
	if len(rs) != len(ps) {
		return false
	}
	for i := range rs {
		if rs[i] != ps[i] && !strings.HasPrefix(rs[i], ":") && !strings.HasPrefix(rs[i], "{") && !strings.HasPrefix(rs[i], "<") && ps[i] != "" {
			return false
		}
	}
	return true
}

func routeFixedPart(p string) string {
	if i := strings.IndexAny(p, ":{<*"); i >= 0 {
		p = p[:i]
	}
	p = strings.TrimRight(p, "/")
	if strings.Count(p, "/") < 1 || len(p) < 4 {
		return ""
	}
	return p
}

var reVerb = regexp.MustCompile(`(?i)\b(get|post|put|patch|delete)\b`)

// testHits reports whether a test file calls a route: its path shows on a
// line, and when other methods share the path, the line names this one
// (a line naming no method counts as GET).
func testHits(src string, r drawRoute, all []drawRoute) bool {
	fixed := routeFixedPart(r.Path)
	if fixed == "" || !strings.Contains(src, fixed) {
		return false
	}
	shared := false
	for _, o := range all {
		if o.Path == r.Path && o.Method != r.Method {
			shared = true
		}
	}
	if !shared {
		return true
	}
	lines := strings.Split(src, "\n")
	for i, ln := range lines {
		if !strings.Contains(ln, fixed) {
			continue
		}
		ctx := ln
		if i > 0 {
			ctx = lines[i-1] + " " + ln
		}
		if i+1 < len(lines) {
			ctx += " " + lines[i+1]
		}
		verbs := map[string]bool{}
		for _, v := range reVerb.FindAllString(ctx, -1) {
			verbs[strings.ToUpper(v)] = true
		}
		if verbs[r.Method] || (r.Method == "GET" && len(verbs) == 0) {
			return true
		}
	}
	return false
}

func isTestFile(n string) bool {
	if !drawCodeExt[path.Ext(n)] {
		return false
	}
	b := path.Base(n)
	return strings.HasPrefix(n, "tests/") || strings.HasPrefix(n, "test/") || strings.Contains(n, "/__tests__/") ||
		strings.Contains(b, ".test.") || strings.Contains(b, ".spec.") || strings.HasPrefix(b, "test_") || strings.HasSuffix(b, "_test.go")
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dedupe(s []string) []string {
	m := map[string]bool{}
	for _, v := range s {
		m[v] = true
	}
	return keys(m)
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func containsFold(s []string, v string) bool {
	for _, x := range s {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}
