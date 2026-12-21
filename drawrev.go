package main

// Changes and the text form of the project map (what agents read).

import (
	"fmt"
	"sort"
	"strings"
)

// drawChange is one change: something a version added, removed or changed
// in one part of the map.
type drawChange struct {
	Sheet  string `json:"sheet"` // "pages", "routes", "database", "setup"
	Kind   string `json:"kind"`  // added, removed, changed
	Item   string `json:"item"`  // "GET /api/orders", "/orders.html", "products"
	Detail string `json:"detail,omitempty"`
}

// compareSets lists what changed from base to cur, part by part.
func compareSets(base, cur *drawSet) []drawChange {
	var out []drawChange
	add := func(sheet, kind, item, detail string) {
		out = append(out, drawChange{sheet, kind, item, detail})
	}
	diffList := func(label string, a, b []string) string {
		plus, minus := minusList(b, a), minusList(a, b)
		var bits []string
		if len(plus) > 0 {
			bits = append(bits, label+" +"+strings.Join(plus, ", +"))
		}
		if len(minus) > 0 {
			bits = append(bits, label+" -"+strings.Join(minus, ", -"))
		}
		return strings.Join(bits, "; ")
	}

	// Plans.
	bp := map[string]drawPage{}
	for _, p := range base.Pages {
		bp[p.Path] = p
	}
	cp := map[string]bool{}
	for _, p := range cur.Pages {
		cp[p.Path] = true
		o, ok := bp[p.Path]
		if !ok {
			add("pages", "added", p.Path, p.File)
			continue
		}
		var d []string
		for _, s := range []string{diffList("calls", o.Calls, p.Calls), diffList("controls", o.Controls, p.Controls), diffList("links", o.Links, p.Links)} {
			if s != "" {
				d = append(d, s)
			}
		}
		if len(d) == 0 && o.Sum != p.Sum {
			d = append(d, "code edited")
		}
		if len(d) > 0 {
			add("pages", "changed", p.Path, strings.Join(d, "; "))
		}
	}
	for _, p := range base.Pages {
		if !cp[p.Path] {
			add("pages", "removed", p.Path, p.File)
		}
	}

	// Panel schedule.
	key := func(r drawRoute) string { return r.Method + " " + r.Path }
	br := map[string]drawRoute{}
	for _, r := range base.Routes {
		br[key(r)] = r
	}
	cr := map[string]bool{}
	for _, r := range cur.Routes {
		cr[key(r)] = true
		o, ok := br[key(r)]
		if !ok {
			add("routes", "added", key(r), fmt.Sprintf("%s:%d", r.File, r.Line))
			continue
		}
		var d []string
		for _, s := range []string{diffList("reads", o.Reads, r.Reads), diffList("writes", o.Writes, r.Writes),
			diffList("called by", o.Pages, r.Pages), diffList("tests", o.Tests, r.Tests)} {
			if s != "" {
				d = append(d, s)
			}
		}
		if o.File != r.File {
			d = append(d, "moved to "+r.File)
		}
		if len(d) == 0 && o.Sum != r.Sum {
			d = append(d, "code edited")
		}
		if len(d) > 0 {
			add("routes", "changed", key(r), strings.Join(d, "; "))
		}
	}
	for _, r := range base.Routes {
		if !cr[key(r)] {
			add("routes", "removed", key(r), "")
		}
	}

	// Riser.
	bt := map[string]drawTable{}
	for _, t := range base.Tables {
		bt[strings.ToLower(t.Name)] = t
	}
	ct := map[string]bool{}
	for _, t := range cur.Tables {
		ct[strings.ToLower(t.Name)] = true
		o, ok := bt[strings.ToLower(t.Name)]
		if !ok {
			add("database", "added", t.Name, strings.Join(t.Columns, ", "))
		} else if d := diffList("columns", o.Columns, t.Columns); d != "" {
			add("database", "changed", t.Name, d)
		}
	}
	for _, t := range base.Tables {
		if !ct[strings.ToLower(t.Name)] {
			add("database", "removed", t.Name, "")
		}
	}

	// General notes: tests, services, settings, scripts.
	btests := map[string]int{}
	for _, t := range base.Tests {
		btests[t.File] = t.Cases
	}
	for _, t := range cur.Tests {
		if o, ok := btests[t.File]; !ok {
			add("setup", "added", t.File, fmt.Sprintf("%d tests", t.Cases))
		} else if o != t.Cases {
			add("setup", "changed", t.File, fmt.Sprintf("tests %d → %d", o, t.Cases))
		}
		delete(btests, t.File)
	}
	for f := range btests {
		add("setup", "removed", f, "")
	}
	if d := diffList("services", base.Services, cur.Services); d != "" {
		add("setup", "changed", "outside services", d)
	}
	if d := diffList("settings", base.Env, cur.Env); d != "" {
		add("setup", "changed", "settings", d)
	}
	bs, cs := scriptList(base), scriptList(cur)
	if d := diffList("scripts", bs, cs); d != "" {
		add("setup", "changed", "scripts", d)
	}
	sort.SliceStable(out, func(i, j int) bool { return sheetOrder(out[i].Sheet) < sheetOrder(out[j].Sheet) })
	return out
}

func scriptList(ds *drawSet) []string {
	var s []string
	for _, x := range ds.Scripts {
		s = append(s, x.Name+": "+x.Cmd)
	}
	return s
}

func sheetOrder(s string) int {
	return map[string]int{"pages": 1, "routes": 2, "database": 3, "setup": 4}[s]
}

func minusList(a, b []string) []string {
	m := map[string]bool{}
	for _, x := range b {
		m[x] = true
	}
	var out []string
	for _, x := range a {
		if !m[x] {
			out = append(out, x)
		}
	}
	return out
}

// clouded reports whether an item is one of the version's changes.
func clouded(changes []drawChange, sheet, item string) *drawChange {
	for i := range changes {
		if changes[i].Sheet == sheet && changes[i].Item == item && changes[i].Kind != "removed" {
			return &changes[i]
		}
	}
	return nil
}

// text is the project map as an agent reads it: every part, compact, with
// Δ on what the version changed.
func (ds *drawSet) text(changes []drawChange, baseRev string) string {
	var b strings.Builder
	mark := func(sheet, item string) string {
		if clouded(changes, sheet, item) != nil {
			return "Δ "
		}
		return "  "
	}
	fmt.Fprintf(&b, "PROJECT MAP: %s @ %s (made by localplace from the code, no AI; a map, not a proof)\n", ds.Project, ds.Rev)
	if baseRev != "" {
		fmt.Fprintf(&b, "Changes against %s: %d, marked Δ.\n", baseRev, len(changes))
	}
	db := "database"
	if len(ds.Tables) == 0 {
		db = "no tables found"
	}
	fmt.Fprintf(&b, "\nOVERVIEW  %d page(s) → %d route(s) → %s (%d table(s))", len(ds.Pages), len(ds.Routes), db, len(ds.Tables))
	if len(ds.Services) > 0 {
		fmt.Fprintf(&b, "; services: %s", strings.Join(ds.Services, ", "))
	}
	b.WriteString("\n\nPAGES\n")
	for _, p := range ds.Pages {
		fmt.Fprintf(&b, "%s%s  [%s]", mark("pages", p.Path), p.Path, p.File)
		if len(p.Code) > 0 {
			fmt.Fprintf(&b, " code: %s", strings.Join(p.Code, ", "))
		}
		b.WriteString("\n")
		if len(p.Calls) > 0 {
			fmt.Fprintf(&b, "      calls: %s\n", strings.Join(p.Calls, ", "))
		}
		if len(p.Controls) > 0 {
			fmt.Fprintf(&b, "      controls: %s\n", strings.Join(p.Controls, ", "))
		}
		if len(p.Links) > 0 {
			fmt.Fprintf(&b, "      links: %s\n", strings.Join(p.Links, ", "))
		}
	}
	b.WriteString("\nAPI ROUTES\n")
	for _, r := range ds.Routes {
		fmt.Fprintf(&b, "%s%s %s  %s:%d", mark("routes", r.Method+" "+r.Path), r.Method, r.Path, r.File, r.Line)
		if len(r.Reads) > 0 {
			fmt.Fprintf(&b, "  reads %s", strings.Join(r.Reads, ","))
		}
		if len(r.Writes) > 0 {
			fmt.Fprintf(&b, "  writes %s", strings.Join(r.Writes, ","))
		}
		if len(r.Pages) > 0 {
			fmt.Fprintf(&b, "  ← %s", strings.Join(r.Pages, ","))
		}
		if len(r.Tests) > 0 {
			fmt.Fprintf(&b, "  tests: %s", strings.Join(r.Tests, ","))
		} else {
			b.WriteString("  (no test found)")
		}
		b.WriteString("\n")
		if len(r.Uses) > 0 {
			fmt.Fprintf(&b, "      uses %s\n", strings.Join(r.Uses, " · "))
		}
	}
	b.WriteString("\nDATABASE\n")
	for _, t := range ds.Tables {
		var rs, ws []string
		for _, r := range ds.Routes {
			if containsFold(r.Reads, t.Name) {
				rs = append(rs, r.Method+" "+r.Path)
			}
			if containsFold(r.Writes, t.Name) {
				ws = append(ws, r.Method+" "+r.Path)
			}
		}
		fmt.Fprintf(&b, "%s%s(%s)  [%s]", mark("database", t.Name), t.Name, strings.Join(t.Columns, ", "), t.File)
		if len(rs) > 0 {
			fmt.Fprintf(&b, "  read by %s", strings.Join(rs, ", "))
		}
		if len(ws) > 0 {
			fmt.Fprintf(&b, "  written by %s", strings.Join(ws, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\nSETUP AND TESTS\n")
	for _, s := range ds.Scripts {
		fmt.Fprintf(&b, "  %s: %s\n", s.Name, s.Cmd)
	}
	if len(ds.Env) > 0 {
		fmt.Fprintf(&b, "  settings (.env): %s\n", strings.Join(ds.Env, ", "))
	}
	for _, t := range ds.Tests {
		fmt.Fprintf(&b, "%s%s: %d test(s)\n", mark("setup", t.File), t.File, t.Cases)
	}
	if baseRev != "" && len(changes) > 0 {
		fmt.Fprintf(&b, "\nCHANGED vs %s\n", baseRev)
		for _, c := range changes {
			fmt.Fprintf(&b, "  %s %s %s", c.Sheet, c.Kind, c.Item)
			if c.Detail != "" {
				fmt.Fprintf(&b, ": %s", c.Detail)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}
