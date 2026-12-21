package main

// The drawing set as sheets, for people: cover and index, one-line diagram,
// plans (one per page, with a phone-size screenshot when the version is
// running), panel schedule (server routes), riser (database tables) and
// general notes. A revision's changes are clouded in red with a delta tag,
// the way a revised electrical sheet is.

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
	Base    string   // what the revision is against
	Rules   []string // the person's rules: general notes
	Other   []string // files the version changed that no sheet shows
	When    time.Time
}

func esc(s string) string { return html.EscapeString(s) }

// cloudRect is the outline of a revision cloud around a box.
func cloudRect(x, y, w, h float64) string {
	const step = 14.0
	var b strings.Builder
	fmt.Fprintf(&b, "M%.1f %.1f", x, y)
	side := func(x0, y0, x1, y1 float64) {
		n := int((abs(x1-x0) + abs(y1-y0)) / step)
		if n < 1 {
			n = 1
		}
		for i := 1; i <= n; i++ {
			px := x0 + (x1-x0)*float64(i)/float64(n)
			py := y0 + (y1-y0)*float64(i)/float64(n)
			r := (abs(x1-x0) + abs(y1-y0)) / float64(n) / 2
			fmt.Fprintf(&b, " A%.1f %.1f 0 0 1 %.1f %.1f", r, r, px, py)
		}
	}
	side(x, y, x+w, y)
	side(x+w, y, x+w, y+h)
	side(x+w, y+h, x, y+h)
	side(x, y+h, x, y)
	return b.String() + "Z"
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func delta(x, y float64, rev string) string {
	return fmt.Sprintf(`<g class="delta"><path d="M%.1f %.1f l9 -16 l9 16 z"/><text x="%.1f" y="%.1f">%s</text></g>`, x, y, x+9, y-3.5, esc(rev))
}

// oneLine draws pages → routes → tables, with services beside the database.
func oneLine(ds *drawSet, ch []drawChange) string {
	const colW, boxH, gap, top = 230.0, 40.0, 30.0, 70.0
	xs := []float64{30, 340, 650}
	rows := max(len(ds.Pages), len(ds.Routes), len(ds.Tables), 1)
	H := top + float64(rows)*(boxH+gap) + 40
	W := 1010.0
	if len(ds.Services) > 0 {
		W = 1220
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="oneline" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f" xmlns="http://www.w3.org/2000/svg">`, W, H, W, H)
	for i, t := range []string{"PAGES — SEE D-101", "SERVER ROUTES — SEE D-201", "DATABASE TABLES — SEE D-301"} {
		fmt.Fprintf(&b, `<text class="colhead" x="%.0f" y="40">%s</text>`, xs[i], t)
	}
	pos := map[string][2]float64{}
	box := func(col int, i int, id, label, sub, sheet, item string) {
		x, y := xs[col], top+float64(i)*(boxH+gap)
		pos[id] = [2]float64{x, y}
		fmt.Fprintf(&b, `<rect class="node" x="%.0f" y="%.0f" width="%.0f" height="%.0f"/>`, x, y, colW, boxH)
		fmt.Fprintf(&b, `<text class="nl" x="%.0f" y="%.0f">%s</text>`, x+10, y+17, esc(label))
		fmt.Fprintf(&b, `<text class="ns" x="%.0f" y="%.0f">%s</text>`, x+10, y+32, esc(sub))
		if c := clouded(ch, sheet, item); c != nil {
			fmt.Fprintf(&b, `<path class="cloud" d="%s"/>`, cloudRect(x-7, y-7, colW+14, boxH+14))
			b.WriteString(delta(x+colW-4, y-6, "1"))
		}
	}
	for i, p := range ds.Pages {
		box(0, i, "p"+p.Path, p.Path, p.File, "plans", p.Path)
	}
	for i, r := range ds.Routes {
		box(1, i, "r"+r.Method+" "+r.Path, r.Method+" "+r.Path, fmt.Sprintf("%s:%d", r.File, r.Line), "panel", r.Method+" "+r.Path)
	}
	for i, t := range ds.Tables {
		box(2, i, "t"+strings.ToLower(t.Name), t.Name, fmt.Sprintf("%d columns", len(t.Columns)), "riser", t.Name)
	}
	wire := func(from, to string, dashed bool, k int) {
		a, ok1 := pos[from]
		z, ok2 := pos[to]
		if !ok1 || !ok2 {
			return
		}
		x1, y1 := a[0]+colW, a[1]+boxH/2
		x2, y2 := z[0], z[1]+boxH/2
		mx := x1 + 20 + float64(k%5)*8
		cls := "wire"
		if dashed {
			cls += " read"
		}
		fmt.Fprintf(&b, `<path class="%s" d="M%.0f %.0f H%.0f V%.0f H%.0f"/><circle class="tick" cx="%.0f" cy="%.0f" r="2.5"/>`, cls, x1, y1, mx, y2, x2, x2, y2)
	}
	k := 0
	for _, r := range ds.Routes {
		id := "r" + r.Method + " " + r.Path
		for _, p := range r.Pages {
			wire("p"+p, id, false, k)
			k++
		}
		for _, t := range r.Writes {
			wire(id, "t"+strings.ToLower(t), false, k)
			k++
		}
		for _, t := range r.Reads {
			wire(id, "t"+strings.ToLower(t), true, k)
			k++
		}
	}
	if len(ds.Services) > 0 {
		fmt.Fprintf(&b, `<text class="colhead" x="960" y="40">OUTSIDE SERVICES / ENGINE</text>`)
		for i, s := range ds.Services {
			y := top + float64(i)*(boxH+gap)
			fmt.Fprintf(&b, `<rect class="node svc" x="960" y="%.0f" width="230" height="%.0f"/><text class="nl" x="970" y="%.0f">%s</text>`, y, boxH, y+25, esc(s))
		}
	}
	fmt.Fprintf(&b, `<g class="legend" transform="translate(30 %.0f)"><path class="wire" d="M0 0 H40"/><text x="48" y="4">calls / writes</text><path class="wire read" d="M150 0 H190"/><text x="198" y="4">reads</text><path class="cloud" d="%s"/><text x="334" y="4">changed in this revision</text></g>`, H-14, cloudRect(290, -9, 34, 18))
	b.WriteString(`</svg>`)
	return b.String()
}

// sheet wraps a drawing in its border and title block.
func sheet(no, title string, ds *drawSet, m drawMeta, body string) string {
	rev := "—"
	if m.Version != "" {
		rev = "1 · " + m.Version
	}
	return fmt.Sprintf(`<section class="sheet" id="%s"><div class="draw">%s</div>
<table class="tb"><tr><td class="tbk">PROJECT</td><td>%s</td><td class="tbk">SHEET</td><td class="sno">%s</td></tr>
<tr><td class="tbk">TITLE</td><td>%s</td><td class="tbk">REV</td><td>%s</td></tr>
<tr><td class="tbk">DRAWN BY</td><td>localplace, from the code (no AI)</td><td class="tbk">DATE</td><td>%s</td></tr></table></section>`,
		esc(no), body, esc(ds.Project), esc(no), esc(title), esc(rev), m.When.Format("2006-01-02"))
}

// renderDrawings is the whole set as one page.
func renderDrawings(ds *drawSet, ch []drawChange, m drawMeta, shots map[string][]byte) []byte {
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><title>Drawings: ` + esc(ds.Project) + `</title><style>` + drawCSS + `</style></head><body>`)

	// D-000 cover.
	var cov strings.Builder
	fmt.Fprintf(&cov, `<h1>%s</h1><p class="big">DRAWING SET%s</p>`, esc(strings.ToUpper(ds.Project)), map[bool]string{true: " — REVISION " + esc(strings.ToUpper(m.Version)), false: ""}[m.Version != ""])
	cov.WriteString(`<h3>SHEET INDEX</h3><table class="sched"><tr><th>SHEET</th><th>TITLE</th><th>CONTENTS</th><th>REV</th></tr>`)
	count := func(sheet string) int {
		n := 0
		for _, c := range ch {
			if c.Sheet == sheet {
				n++
			}
		}
		return n
	}
	for _, s := range [][4]string{
		{"D-001", "ONE-LINE DIAGRAM", fmt.Sprintf("%d pages → %d routes → %d tables", len(ds.Pages), len(ds.Routes), len(ds.Tables)), ""},
		{"D-101", "PLANS (PAGES)", fmt.Sprintf("%d pages", len(ds.Pages)), "plans"},
		{"D-201", "PANEL SCHEDULE (SERVER ROUTES)", fmt.Sprintf("%d routes", len(ds.Routes)), "panel"},
		{"D-301", "RISER (DATABASE TABLES)", fmt.Sprintf("%d tables", len(ds.Tables)), "riser"},
		{"D-401", "GENERAL NOTES", "setup, settings, tests, services, your rules", "notes"},
	} {
		r := ""
		if s[3] != "" && count(s[3]) > 0 {
			r = fmt.Sprintf(`<span class="dtag">△1</span> %d change(s)`, count(s[3]))
		}
		fmt.Fprintf(&cov, `<tr><td><a href="#%s">%s</a></td><td>%s</td><td>%s</td><td>%s</td></tr>`, s[0], s[0], s[1], s[2], r)
	}
	cov.WriteString(`</table>`)
	if m.Version != "" {
		fmt.Fprintf(&cov, `<h3>REVISIONS</h3><table class="sched"><tr><th>REV</th><th>DESCRIPTION</th><th>AGAINST</th><th>DATE</th></tr><tr><td><span class="dtag">△1</span></td><td>%s</td><td>%s</td><td>%s</td></tr></table>`,
			esc(firstNonEmpty(m.Summary, m.Version)), esc(m.Base), m.When.Format("2006-01-02"))
		cov.WriteString(`<h3>REVISION NARRATIVE</h3><ol class="notes">`)
		for _, c := range ch {
			fmt.Fprintf(&cov, `<li><b>%s %s</b> %s%s</li>`, esc(sheetName(c.Sheet)), esc(c.Kind), esc(c.Item), map[bool]string{true: " — " + esc(c.Detail), false: ""}[c.Detail != ""])
		}
		if len(ch) == 0 {
			cov.WriteString(`<li>No change shows on any sheet.</li>`)
		}
		if len(m.Other) > 0 {
			fmt.Fprintf(&cov, `<li><b>Not on a sheet:</b> also changed %s</li>`, esc(strings.Join(m.Other, ", ")))
		}
		cov.WriteString(`</ol>`)
	}
	b.WriteString(sheet("D-000", "COVER AND SHEET INDEX", ds, m, cov.String()))

	// D-001 one-line.
	b.WriteString(sheet("D-001", "ONE-LINE DIAGRAM", ds, m, oneLine(ds, ch)))

	// D-101 plans.
	var pl strings.Builder
	pl.WriteString(`<div class="plans">`)
	ckt := map[string]int{}
	for i, r := range ds.Routes {
		ckt[r.Method+" "+r.Path] = i + 1
	}
	for _, p := range ds.Pages {
		cls := "room"
		tag := ""
		if c := clouded(ch, "plans", p.Path); c != nil {
			cls += " rev"
			tag = `<span class="dtag">△1</span>`
		}
		fmt.Fprintf(&pl, `<div class="%s"><h3>%s %s <small>%s</small></h3>`, cls, tag, esc(p.Path), esc(p.File))
		if png := shots[p.Path]; png != nil {
			fmt.Fprintf(&pl, `<img class="shot" alt="%s at phone size" src="data:image/png;base64,%s">`, esc(p.Path), base64.StdEncoding.EncodeToString(png))
		}
		pl.WriteString(`<div class="dev"><h4>DEVICES (CONTROLS)</h4><ol>`)
		for _, c := range p.Controls {
			fmt.Fprintf(&pl, `<li>%s</li>`, esc(c))
		}
		if len(p.Controls) == 0 {
			pl.WriteString(`<li class="none">none found</li>`)
		}
		pl.WriteString(`</ol><h4>HOME RUNS (CALLS)</h4><ul>`)
		for _, c := range p.Calls {
			n := ""
			if k := callCkt(ds, c); k > 0 {
				n = fmt.Sprintf(` → panel CKT %d`, k)
			}
			fmt.Fprintf(&pl, `<li><code>%s</code>%s</li>`, esc(c), n)
		}
		if len(p.Calls) == 0 {
			pl.WriteString(`<li class="none">none</li>`)
		}
		pl.WriteString(`</ul>`)
		if len(p.Links) > 0 {
			fmt.Fprintf(&pl, `<h4>DOORS (LINKS)</h4><p>%s</p>`, esc(strings.Join(p.Links, ", ")))
		}
		if c := clouded(ch, "plans", p.Path); c != nil && c.Detail != "" {
			fmt.Fprintf(&pl, `<p class="revnote">△1 %s</p>`, esc(c.Detail))
		}
		pl.WriteString(`</div></div>`)
	}
	if len(ds.Pages) == 0 {
		pl.WriteString(`<p>No pages found in this project.</p>`)
	}
	pl.WriteString(`</div>`)
	b.WriteString(sheet("D-101", "PLANS (PAGES)", ds, m, pl.String()))

	// D-201 panel schedule.
	var ps strings.Builder
	ps.WriteString(`<table class="sched panel"><tr><th>CKT</th><th>DESCRIPTION</th><th>LOCATION</th><th>LOAD (DATABASE)</th><th>FED FROM (PAGES)</th><th>TESTS</th></tr>`)
	for i, r := range ds.Routes {
		cls, tag, note := "", "", ""
		if c := clouded(ch, "panel", r.Method+" "+r.Path); c != nil {
			cls, tag = ` class="rev"`, `<span class="dtag">△1</span> `
			if c.Detail != "" {
				note = `<div class="revnote">` + esc(c.Detail) + `</div>`
			}
		}
		load := ""
		if len(r.Writes) > 0 {
			load += "writes " + strings.Join(r.Writes, ", ")
		}
		if len(r.Reads) > 0 {
			if load != "" {
				load += "; "
			}
			load += "reads " + strings.Join(r.Reads, ", ")
		}
		tests := strings.Join(r.Tests, ", ")
		if tests == "" {
			tests = `<span class="warn">none found</span>`
		} else {
			tests = esc(tests)
		}
		fmt.Fprintf(&ps, `<tr%s><td>%s%d</td><td><code>%s %s</code>%s</td><td>%s:%d</td><td>%s</td><td>%s</td><td>%s</td></tr>`,
			cls, tag, i+1, esc(r.Method), esc(r.Path), note, esc(r.File), r.Line, esc(load), esc(strings.Join(r.Pages, ", ")), tests)
	}
	ps.WriteString(`</table>`)
	if len(ds.Routes) == 0 {
		ps.WriteString(`<p>No server routes found.</p>`)
	}
	b.WriteString(sheet("D-201", "PANEL SCHEDULE (SERVER ROUTES)", ds, m, ps.String()))

	// D-301 riser.
	var rs strings.Builder
	db := strings.Join(ds.Services, ", ")
	fmt.Fprintf(&rs, `<p class="big">DATABASE%s</p><table class="sched"><tr><th>TABLE</th><th>COLUMNS</th><th>DEFINED IN</th><th>READ BY</th><th>WRITTEN BY</th></tr>`, map[bool]string{true: " · " + esc(db), false: ""}[db != ""])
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
		if c := clouded(ch, "riser", t.Name); c != nil {
			cls, tag = ` class="rev"`, `<span class="dtag">△1</span> `
			if c.Detail != "" {
				note = `<div class="revnote">` + esc(c.Detail) + `</div>`
			}
		}
		fmt.Fprintf(&rs, `<tr%s><td>%s<b>%s</b>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>`, cls, tag, esc(t.Name), note,
			esc(strings.Join(t.Columns, ", ")), esc(t.File), esc(strings.Join(rd, ", ")), esc(strings.Join(wr, ", ")))
	}
	rs.WriteString(`</table>`)
	b.WriteString(sheet("D-301", "RISER (DATABASE TABLES)", ds, m, rs.String()))

	// D-401 general notes.
	var gn strings.Builder
	gn.WriteString(`<ol class="notes">`)
	for _, s := range ds.Scripts {
		fmt.Fprintf(&gn, `<li><b>%s:</b> <code>%s</code></li>`, esc(strings.ToUpper(s.Name)), esc(s.Cmd))
	}
	if len(ds.Env) > 0 {
		fmt.Fprintf(&gn, `<li><b>SETTINGS (.env):</b> %s</li>`, esc(strings.Join(ds.Env, ", ")))
	}
	if len(ds.Services) > 0 {
		fmt.Fprintf(&gn, `<li><b>OUTSIDE SERVICES AND ENGINES:</b> %s</li>`, esc(strings.Join(ds.Services, ", ")))
	}
	for _, t := range ds.Tests {
		tag := ""
		if clouded(ch, "notes", t.File) != nil {
			tag = `<span class="dtag">△1</span> `
		}
		fmt.Fprintf(&gn, `<li>%s<b>TESTS:</b> %s, %d test(s)</li>`, tag, esc(t.File), t.Cases)
	}
	for _, r := range m.Rules {
		fmt.Fprintf(&gn, `<li><b>RULE:</b> %s</li>`, esc(r))
	}
	gn.WriteString(`<li>This set is read from the code by localplace, without AI. It is a map, not a proof: what it can't place is left out, not guessed.</li></ol>`)
	b.WriteString(sheet("D-401", "GENERAL NOTES", ds, m, gn.String()))
	b.WriteString(`</body></html>`)
	return b.Bytes()
}

func callCkt(ds *drawSet, call string) int {
	m, p, _ := strings.Cut(call, " ")
	for i, r := range ds.Routes {
		if (r.Method == m || r.Method == "ALL" || r.Method == "ANY") && routeMatches(r.Path, p) {
			return i + 1
		}
	}
	return 0
}

func sheetName(s string) string {
	return map[string]string{"plans": "Plans", "panel": "Panel schedule", "riser": "Riser", "notes": "Notes"}[s]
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
body{margin:0;padding:24px;background:#8a8f96;font:13px/1.45 "Helvetica Neue",Arial,sans-serif;color:#111}
.sheet{background:#fff;border:3px solid #111;margin:0 auto 28px;max-width:1280px;box-shadow:0 6px 24px rgba(0,0,0,.35);display:flex;flex-direction:column}
.draw{padding:26px 30px;overflow-x:auto;flex:1}
.tb{border-collapse:collapse;border-top:2px solid #111;width:100%;font-size:11.5px;text-transform:uppercase}
.tb td{border:1px solid #111;padding:5px 9px}
.tbk{width:90px;font-weight:700;background:#f2f2f2}
.sno{font-size:20px;font-weight:800;letter-spacing:.04em}
h1{margin:0;font-size:34px;letter-spacing:.06em}
h3{margin:22px 0 8px;font-size:13px;letter-spacing:.08em}
.big{font-size:15px;font-weight:700;letter-spacing:.08em;margin:4px 0 12px}
.sched{border-collapse:collapse;width:100%;font-size:12.5px}
.sched th{background:#111;color:#fff;text-align:left;padding:6px 8px;font-size:11px;letter-spacing:.06em}
.sched td{border:1px solid #444;padding:6px 8px;vertical-align:top}
.sched tr.rev td{background:#fff3f3;border-top:2px solid #d0202a;border-bottom:2px solid #d0202a}
.sched tr.rev td:first-child{border-left:2px solid #d0202a}
.sched tr.rev td:last-child{border-right:2px solid #d0202a}
code{font:12px ui-monospace,Menlo,Consolas,monospace}
.dtag{display:inline-block;color:#d0202a;font-weight:800}
.revnote{color:#d0202a;font-size:12px;margin-top:3px}
.warn{color:#9a5b00}
.notes li{margin:5px 0}
.plans{display:grid;grid-template-columns:repeat(auto-fill,minmax(270px,1fr));gap:22px}
.room{border:2px solid #111;padding:10px 12px}
.room.rev{border:12px solid transparent;border-image:url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='36' height='36'%3E%3Ccircle cx='18' cy='18' r='13' fill='none' stroke='%23d0202a' stroke-width='3'/%3E%3C/svg%3E") 12 round;padding:4px 6px}
.room h3{margin:0 0 8px;font-size:14px}.room h3 small{font-weight:400;color:#555}
.room h4{margin:10px 0 4px;font-size:10.5px;letter-spacing:.08em;color:#333}
.room ol,.room ul{margin:0;padding-left:20px}.room .none{color:#777;list-style:none;margin-left:-20px}
.shot{width:100%;max-width:240px;border:1px solid #111;display:block;margin:4px 0 6px}
svg.oneline{display:block;font-family:"Helvetica Neue",Arial,sans-serif}
.colhead{font-size:11px;font-weight:700;letter-spacing:.08em}
.node{fill:#fff;stroke:#111;stroke-width:1.6}.node.svc{stroke-dasharray:5 3}
.nl{font:600 13px ui-monospace,Menlo,monospace}.ns{font-size:10.5px;fill:#555}
.wire{fill:none;stroke:#111;stroke-width:1.4}.wire.read{stroke-dasharray:5 4}
.tick{fill:#111}
.cloud{fill:none;stroke:#d0202a;stroke-width:2.2}
.delta path{fill:#fff;stroke:#d0202a;stroke-width:2}.delta text{font:700 10px Arial;fill:#d0202a;text-anchor:middle}
.legend text{font-size:11px}
a{color:inherit}
`
