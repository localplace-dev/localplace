package main

// The project map as a page, for people: overview and what changed, an
// architecture diagram (pages → API routes → database), pages (with a
// phone-size screenshot when the version is running), API routes, database
// tables, and setup and tests. A version's changes are outlined in red and
// tagged "changed".

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"strings"
	"time"
)

type drawMeta struct {
	Version string   // the version's name, "" for the project itself
	Summary string   // what the agent said it changes
	Base    string   // what the changes are against
	Rules   []string // the person's rules for the project
	Other   []string // files the version changed that the map doesn't show
	When    time.Time
}

func esc(s string) string { return html.EscapeString(s) }

const changedTag = `<span class="chg">changed</span>`

// archDiagram draws pages → API routes → tables, with services beside them.
func archDiagram(ds *drawSet, ch []drawChange) string {
	const colW, boxH, gap, top = 230.0, 40.0, 26.0, 60.0
	xs := []float64{20, 330, 640}
	rows := max(len(ds.Pages), len(ds.Routes), len(ds.Tables), 1)
	H := top + float64(rows)*(boxH+gap) + 30
	W := 890.0
	if len(ds.Services) > 0 {
		W = 1150
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="arch" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" xmlns="http://www.w3.org/2000/svg">`, W, H, W, H)
	for i, t := range []string{"PAGES", "API ROUTES", "DATABASE TABLES"} {
		fmt.Fprintf(&b, `<text class="colhead" x="%.0f" y="34">%s</text>`, xs[i], t)
	}
	pos := map[string][2]float64{}
	box := func(col int, i int, id, label, sub, part, item string) {
		x, y := xs[col], top+float64(i)*(boxH+gap)
		pos[id] = [2]float64{x, y}
		cls := "node"
		if clouded(ch, part, item) != nil {
			cls += " changed"
		}
		fmt.Fprintf(&b, `<rect class="%s" x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="6"/>`, cls, x, y, colW, boxH)
		fmt.Fprintf(&b, `<text class="nl" x="%.0f" y="%.0f">%s</text>`, x+10, y+17, esc(label))
		fmt.Fprintf(&b, `<text class="ns" x="%.0f" y="%.0f">%s</text>`, x+10, y+32, esc(sub))
		if strings.Contains(cls, "changed") {
			fmt.Fprintf(&b, `<rect class="tagbg" x="%.0f" y="%.0f" width="52" height="16" rx="8"/><text class="tag" x="%.0f" y="%.0f">changed</text>`, x+colW-58, y-8, x+colW-32, y+4)
		}
	}
	for i, p := range ds.Pages {
		box(0, i, "p"+p.Path, p.Path, p.File, "pages", p.Path)
	}
	for i, r := range ds.Routes {
		box(1, i, "r"+r.Method+" "+r.Path, r.Method+" "+r.Path, fmt.Sprintf("%s:%d", r.File, r.Line), "routes", r.Method+" "+r.Path)
	}
	for i, t := range ds.Tables {
		box(2, i, "t"+strings.ToLower(t.Name), t.Name, fmt.Sprintf("%d %s", len(t.Columns), plural(len(t.Columns), "column", "columns")), "database", t.Name)
	}
	link := func(from, to string, dashed bool, k int) {
		a, ok1 := pos[from]
		z, ok2 := pos[to]
		if !ok1 || !ok2 {
			return
		}
		x1, y1 := a[0]+colW, a[1]+boxH/2
		x2, y2 := z[0], z[1]+boxH/2
		mx := x1 + 22 + float64(k%5)*8
		cls := "link"
		if dashed {
			cls += " read"
		}
		fmt.Fprintf(&b, `<path class="%s" d="M%.0f %.0f H%.0f V%.0f H%.0f"/><circle class="dot" cx="%.0f" cy="%.0f" r="2.5"/>`, cls, x1, y1, mx, y2, x2, x2, y2)
	}
	k := 0
	for _, r := range ds.Routes {
		id := "r" + r.Method + " " + r.Path
		for _, p := range r.Pages {
			link("p"+p, id, false, k)
			k++
		}
		for _, t := range r.Writes {
			link(id, "t"+strings.ToLower(t), false, k)
			k++
		}
		for _, t := range r.Reads {
			link(id, "t"+strings.ToLower(t), true, k)
			k++
		}
	}
	if len(ds.Services) > 0 {
		fmt.Fprintf(&b, `<text class="colhead" x="920" y="34">SERVICES AND ENGINES</text>`)
		for i, s := range ds.Services {
			y := top + float64(i)*(boxH+gap)
			fmt.Fprintf(&b, `<rect class="node svc" x="920" y="%.0f" width="210" height="%.0f" rx="6"/><text class="nl" x="930" y="%.0f">%s</text>`, y, boxH, y+25, esc(s))
		}
	}
	b.WriteString(`</svg><p class="legend"><span class="ln"></span> calls / writes <span class="ln dash"></span> reads <span class="chg">changed</span> changed in this version</p>`)
	return b.String()
}

// section is one part of the map.
func section(id, title string, body string) string {
	return fmt.Sprintf(`<section class="part" id="%s"><h2>%s</h2>%s</section>`, esc(id), esc(title), body)
}

// renderDrawings is the whole map as one page.
func renderDrawings(ds *drawSet, ch []drawChange, m drawMeta, shots map[string][]byte) []byte {
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><title>Project map: ` + esc(ds.Project) + `</title><style>` + drawCSS + `</style></head><body>`)
	sub := "project map"
	if m.Version != "" {
		sub = "version " + esc(m.Version) + " against " + esc(m.Base)
	}
	fmt.Fprintf(&b, `<header class="top"><h1>%s</h1><p>%s · made by localplace from the code, no AI · %s</p><nav><a href="#overview">Overview</a><a href="#architecture">Architecture</a><a href="#pages">Pages</a><a href="#routes">API routes</a><a href="#database">Database</a><a href="#setup">Setup and tests</a></nav></header>`,
		esc(ds.Project), sub, m.When.Format("Jan 2, 2006"))

	// Overview.
	var ov strings.Builder
	count := func(part string) int {
		n := 0
		for _, c := range ch {
			if c.Sheet == part {
				n++
			}
		}
		return n
	}
	ov.WriteString(`<div class="stats">`)
	for _, s := range []struct {
		n     int
		label string
		part  string
	}{{len(ds.Pages), "pages", "pages"}, {len(ds.Routes), "API routes", "routes"}, {len(ds.Tables), "tables", "database"}, {len(ds.Tests), "test files", "setup"}} {
		c := ""
		if k := count(s.part); k > 0 {
			c = fmt.Sprintf(`<span class="chg">%d changed</span>`, k)
		}
		fmt.Fprintf(&ov, `<div class="stat"><b>%d</b> %s %s</div>`, s.n, s.label, c)
	}
	ov.WriteString(`</div>`)
	if m.Version != "" {
		if m.Summary != "" {
			fmt.Fprintf(&ov, `<p class="summary">%s</p>`, esc(m.Summary))
		}
		ov.WriteString(`<h3>What changed</h3><ul class="changes">`)
		for _, c := range ch {
			fmt.Fprintf(&ov, `<li><span class="kind %s">%s</span> <b>%s</b> <code>%s</code>%s</li>`, esc(c.Kind), esc(c.Kind), esc(partName(c)), esc(c.Item),
				map[bool]string{true: ` <span class="muted">` + esc(c.Detail) + `</span>`, false: ""}[c.Detail != ""])
		}
		if len(ch) == 0 {
			ov.WriteString(`<li class="muted">Nothing in the map changed.</li>`)
		}
		if len(m.Other) > 0 {
			fmt.Fprintf(&ov, `<li><span class="kind changed">also</span> <b>Not in the map</b> <code>%s</code></li>`, esc(strings.Join(m.Other, ", ")))
		}
		ov.WriteString(`</ul>`)
	}
	b.WriteString(section("overview", "Overview", ov.String()))

	b.WriteString(section("architecture", "Architecture", `<div class="scroll">`+archDiagram(ds, ch)+`</div>`))

	// Pages.
	var pl strings.Builder
	pl.WriteString(`<div class="pages">`)
	for _, p := range ds.Pages {
		cls, tag := "page", ""
		c := clouded(ch, "pages", p.Path)
		if c != nil {
			cls, tag = "page changed", changedTag
		}
		fmt.Fprintf(&pl, `<div class="%s"><h3><code>%s</code> %s <small>%s</small></h3>`, cls, esc(p.Path), tag, esc(p.File))
		if png := shots[p.Path]; png != nil {
			fmt.Fprintf(&pl, `<img class="shot" alt="%s at phone size" src="data:image/png;base64,%s">`, esc(p.Path), base64.StdEncoding.EncodeToString(png))
		}
		pl.WriteString(`<h4>Controls</h4><ul>`)
		for _, x := range p.Controls {
			fmt.Fprintf(&pl, `<li>%s</li>`, esc(x))
		}
		if len(p.Controls) == 0 {
			pl.WriteString(`<li class="muted">none found</li>`)
		}
		pl.WriteString(`</ul><h4>API calls</h4><ul>`)
		for _, x := range p.Calls {
			fmt.Fprintf(&pl, `<li><code>%s</code></li>`, esc(x))
		}
		if len(p.Calls) == 0 {
			pl.WriteString(`<li class="muted">none</li>`)
		}
		pl.WriteString(`</ul>`)
		if len(p.Links) > 0 {
			fmt.Fprintf(&pl, `<h4>Links to</h4><p><code>%s</code></p>`, esc(strings.Join(p.Links, ", ")))
		}
		if len(p.Code) > 0 {
			fmt.Fprintf(&pl, `<h4>Code</h4><p class="muted">%s</p>`, esc(strings.Join(p.Code, ", ")))
		}
		if c != nil && c.Detail != "" {
			fmt.Fprintf(&pl, `<p class="why">%s</p>`, esc(c.Detail))
		}
		pl.WriteString(`</div>`)
	}
	if len(ds.Pages) == 0 {
		pl.WriteString(`<p class="muted">No pages found.</p>`)
	}
	pl.WriteString(`</div>`)
	b.WriteString(section("pages", "Pages", pl.String()))

	// API routes.
	var ps strings.Builder
	ps.WriteString(`<table><tr><th>Route</th><th>Code</th><th>Database</th><th>Called by</th><th>Tests</th></tr>`)
	for _, r := range ds.Routes {
		cls, tag, note := "", "", ""
		if c := clouded(ch, "routes", r.Method+" "+r.Path); c != nil {
			cls, tag = ` class="changed"`, " "+changedTag
			if c.Detail != "" {
				note = `<div class="why">` + esc(c.Detail) + `</div>`
			}
		}
		var dbs []string
		if len(r.Writes) > 0 {
			dbs = append(dbs, "writes "+strings.Join(r.Writes, ", "))
		}
		if len(r.Reads) > 0 {
			dbs = append(dbs, "reads "+strings.Join(r.Reads, ", "))
		}
		tests := esc(strings.Join(r.Tests, ", "))
		if tests == "" {
			tests = `<span class="warn">no test found</span>`
		}
		fmt.Fprintf(&ps, `<tr%s><td><code>%s %s</code>%s%s</td><td><code>%s:%d</code>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
			cls, esc(r.Method), esc(r.Path), tag, note, esc(r.File), r.Line, usesHTML(r.Uses), esc(strings.Join(dbs, "; ")), esc(strings.Join(r.Pages, ", ")), tests)
	}
	ps.WriteString(`</table>`)
	if len(ds.Routes) == 0 {
		ps.WriteString(`<p class="muted">No API routes found.</p>`)
	}
	b.WriteString(section("routes", "API routes", ps.String()))

	// Database.
	var rs strings.Builder
	if len(ds.Services) > 0 {
		fmt.Fprintf(&rs, `<p class="muted">Engines and services: %s</p>`, esc(strings.Join(ds.Services, ", ")))
	}
	rs.WriteString(`<table><tr><th>Table</th><th>Columns</th><th>Defined in</th><th>Read by</th><th>Written by</th></tr>`)
	for _, t := range ds.Tables {
		var rd, wr []string
		for _, r := range ds.Routes {
			if containsFold(r.Reads, t.Name) {
				rd = append(rd, r.Method+" "+r.Path)
			}
			if containsFold(r.Writes, t.Name) {
				wr = append(wr, r.Method+" "+r.Path)
			}
		}
		cls, tag, note := "", "", ""
		if c := clouded(ch, "database", t.Name); c != nil {
			cls, tag = ` class="changed"`, " "+changedTag
			if c.Detail != "" {
				note = `<div class="why">` + esc(c.Detail) + `</div>`
			}
		}
		fmt.Fprintf(&rs, `<tr%s><td><code>%s</code>%s%s</td><td>%s</td><td><code>%s</code></td><td>%s</td><td>%s</td></tr>`, cls, esc(t.Name), tag, note,
			esc(strings.Join(t.Columns, ", ")), esc(t.File), esc(strings.Join(rd, ", ")), esc(strings.Join(wr, ", ")))
	}
	rs.WriteString(`</table>`)
	if len(ds.Tables) == 0 {
		rs.WriteString(`<p class="muted">No tables found.</p>`)
	}
	b.WriteString(section("database", "Database", rs.String()))

	// Setup and tests.
	var gn strings.Builder
	gn.WriteString(`<ul class="setup">`)
	for _, s := range ds.Scripts {
		fmt.Fprintf(&gn, `<li><b>npm run %s</b> <code>%s</code></li>`, esc(s.Name), esc(s.Cmd))
	}
	if len(ds.Env) > 0 {
		fmt.Fprintf(&gn, `<li><b>.env</b> %s</li>`, esc(strings.Join(ds.Env, ", ")))
	}
	for _, t := range ds.Tests {
		tag := ""
		if clouded(ch, "setup", t.File) != nil {
			tag = " " + changedTag
		}
		fmt.Fprintf(&gn, `<li><b>Tests</b> <code>%s</code> %d%s</li>`, esc(t.File), t.Cases, tag)
	}
	for _, r := range m.Rules {
		fmt.Fprintf(&gn, `<li><b>Your rule</b> %s</li>`, esc(r))
	}
	gn.WriteString(`</ul><p class="muted">localplace reads this map from the code, without AI. It's a map, not a proof: what it can't place is left out, not guessed.</p>`)
	b.WriteString(section("setup", "Setup and tests", gn.String()))
	b.WriteString(`</body></html>`)
	return b.Bytes()
}

func usesHTML(u []string) string {
	if len(u) == 0 {
		return ""
	}
	return `<div class="muted uses">uses ` + esc(strings.Join(u, " · ")) + `</div>`
}

func partName(c drawChange) string {
	if c.Sheet == "setup" && isTestFile(c.Item) {
		return "Tests"
	}
	return map[string]string{"pages": "Page", "routes": "API route", "database": "Table", "setup": "Setup"}[c.Sheet]
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

const drawCSS = `
*{box-sizing:border-box}
body{margin:0;background:#f4f5f7;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;color:#1d2129}
.top{background:#fff;border-bottom:1px solid #dfe2e7;padding:18px 26px 0;position:sticky;top:0;z-index:2}
.top h1{margin:0;font-size:22px}.top p{margin:2px 0 10px;color:#5c6370;font-size:13px}
.top nav{display:flex;gap:18px;flex-wrap:wrap}.top nav a{color:#3d4451;text-decoration:none;padding:6px 0 10px;font-size:13px;border-bottom:2px solid transparent}
.top nav a:hover{border-color:#3d6df2}
.part{background:#fff;border:1px solid #dfe2e7;border-radius:10px;margin:18px 26px;padding:18px 22px}
.part h2{margin:0 0 12px;font-size:17px}
h3{font-size:14px;margin:16px 0 6px}
code{font:12.5px ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;background:#f1f3f6;padding:1px 5px;border-radius:4px}
.muted{color:#6b7280}.warn{color:#a15c00}
.chg{display:inline-block;background:#fde8e8;color:#c42020;font-size:11px;font-weight:600;padding:1px 8px;border-radius:10px;vertical-align:1px}
.stats{display:flex;gap:12px;flex-wrap:wrap}.stat{border:1px solid #e3e6eb;border-radius:8px;padding:10px 14px;min-width:150px}.stat b{font-size:20px;margin-right:4px}
.summary{font-size:15px;margin:14px 0 4px}
.changes{list-style:none;padding:0;margin:0}.changes li{padding:6px 0;border-bottom:1px solid #eef0f3}
.kind{display:inline-block;min-width:66px;font-size:11px;font-weight:700;text-transform:uppercase;color:#6b7280}
.kind.added{color:#13803d}.kind.removed{color:#b42318}.kind.changed{color:#b45309}
.scroll{overflow-x:auto}
table{border-collapse:collapse;width:100%;font-size:13px}
th{text-align:left;font-size:12px;color:#5c6370;font-weight:600;padding:8px 10px;border-bottom:1px solid #dfe2e7}
td{padding:9px 10px;border-bottom:1px solid #eef0f3;vertical-align:top}
tr.changed td{background:#fff6f6}tr.changed td:first-child{box-shadow:inset 3px 0 0 #e03131}
.why{color:#c42020;font-size:12px;margin-top:3px}.uses{font-size:12px;margin-top:3px}
.pages{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:16px}
.page{border:1px solid #dfe2e7;border-radius:8px;padding:12px 14px}
.page.changed{border:2px solid #e03131;padding:11px 13px}
.page h3{margin:0 0 8px}.page h3 small{font-weight:400;color:#6b7280}
.page h4{margin:10px 0 3px;font-size:11.5px;color:#5c6370;text-transform:uppercase;letter-spacing:.04em}
.page ul{margin:0;padding-left:18px}.page p{margin:0}
.shot{width:100%;max-width:230px;border:1px solid #dfe2e7;border-radius:6px;display:block;margin:2px 0 6px}
.setup{padding-left:18px}.setup li{margin:5px 0}
svg.arch{display:block}
.colhead{font:600 11px -apple-system,Segoe UI,sans-serif;fill:#5c6370;letter-spacing:.06em}
.node{fill:#fff;stroke:#9aa3af;stroke-width:1.3}.node.changed{stroke:#e03131;stroke-width:2.4}.node.svc{stroke-dasharray:5 3}
.nl{font:600 12.5px ui-monospace,Menlo,monospace;fill:#1d2129}.ns{font:11px -apple-system,sans-serif;fill:#6b7280}
.link{fill:none;stroke:#5c6370;stroke-width:1.3}.link.read{stroke-dasharray:5 4}.dot{fill:#5c6370}
.tagbg{fill:#fde8e8}.tag{font:600 10px -apple-system,sans-serif;fill:#c42020;text-anchor:middle}
.legend{font-size:12px;color:#5c6370;display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.ln{display:inline-block;width:28px;border-top:1.5px solid #5c6370}.ln.dash{border-top-style:dashed;margin-left:10px}
a{color:#2f5bd8}
`
