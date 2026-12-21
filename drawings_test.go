package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A small app with a version that adds a page, a route, a column and a
// test: the project map finds each and marks exactly those as changed.
func TestDrawings(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command(args[0], args[1:]...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	write := func(name, body string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
	}
	write("package.json", `{"scripts":{"dev":"node server.js","test":"node --test"},"dependencies":{"express":"4","stripe":"1"}}`)
	write(".env.example", "SESSION_SECRET=x\nDB_PATH=data/shop.db\n")
	write("db/001.sql", "CREATE TABLE products (id INTEGER PRIMARY KEY, name TEXT, price_cents INTEGER);\nCREATE TABLE orders (id INTEGER PRIMARY KEY, placed_at TEXT);")
	write("app.js", `import express from "express";
export function createApp(db) {
  const app = express();
  app.get("/api/products", (req, res) => {
    res.json(db.prepare("SELECT id, name FROM products").all());
  });
  app.post("/api/orders", (req, res) => {
    res.json(saveOrder(db));
  });
  return app;
}
function saveOrder(db) { return db.prepare("INSERT INTO orders (placed_at) VALUES (?)").run(Date.now()); }
`)
	write("index.html", `<html><body><nav><a href="/">Shop</a></nav><ul id="p"></ul><script type="module" src="/src/main.js"></script></body></html>`)
	write("src/main.js", `import { money } from "./money.js";
const r = await fetch("/api/products");
document.body.insertAdjacentHTML("beforeend", "<button type=\"button\">Buy</button>");
document.querySelector("button").onclick = () => fetch("/api/orders", { method: "POST" });
`)
	write("src/money.js", `export const money = (c) => "$" + (c / 100).toFixed(2);`)
	write("tests/api.test.js", `test("lists products", async () => { await get("/api/products"); });`)
	write("node_modules/x/index.js", `app.get("/api/ignored", () => {});`)
	run("git", "init", "-q", "-b", "main")
	run("git", "add", "-A")
	run("git", "commit", "-qm", "site")

	base, err := newGitSource(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	bs := readDrawSet("shop", "main", base)
	if len(bs.Routes) != 2 || len(bs.Pages) != 1 || len(bs.Tables) != 2 {
		t.Fatalf("set: %d routes, %d pages, %d tables\n%s", len(bs.Routes), len(bs.Pages), len(bs.Tables), bs.text(nil, ""))
	}
	post := bs.Routes[1]
	if post.Method != "POST" || len(post.Writes) != 1 || post.Writes[0] != "orders" {
		t.Fatalf("POST /api/orders should write orders through saveOrder: %+v", post)
	}
	if p := bs.Pages[0]; strings.Join(p.Calls, ",") != "GET /api/products,POST /api/orders" || len(p.Controls) == 0 {
		t.Fatalf("page: %+v", p)
	}
	if len(bs.Routes[0].Tests) != 1 || len(bs.Routes[1].Tests) != 0 {
		t.Fatalf("tests: %+v %+v", bs.Routes[0].Tests, bs.Routes[1].Tests)
	}
	if !containsFold(bs.Services, "Stripe (payments)") || len(bs.Env) != 2 {
		t.Fatalf("notes: %v %v", bs.Services, bs.Env)
	}

	// The version.
	run("git", "checkout", "-qb", "history")
	write("db/002.sql", "ALTER TABLE products ADD COLUMN stock INTEGER;")
	write("app.js", strings.Replace(string(must(os.ReadFile(filepath.Join(dir, "app.js")))), "  return app;", `  app.get("/api/orders", (req, res) => {
    res.json(db.prepare("SELECT * FROM orders").all());
  });
  return app;`, 1))
	write("history.html", `<html><body><a href="/">Back</a><script type="module" src="/src/history.js"></script></body></html>`)
	write("src/history.js", `const o = await (await fetch("/api/orders")).json();`)
	write("tests/orders.test.js", `test("lists orders", async () => { await get("/api/orders"); });`)
	write("server.js", `// HMR on the app's own port`)
	run("git", "add", "-A")
	run("git", "commit", "-qm", "history")
	run("git", "checkout", "-q", "main")

	res, err := drawJob{root: dir, rev: "history", base: mergeBase(dir, "history")}.run()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, c := range res.changes {
		got[c.Sheet+" "+c.Kind+" "+c.Item] = true
	}
	for _, want := range []string{"pages added /history.html", "routes added GET /api/orders", "database changed products", "setup added tests/orders.test.js"} {
		if !got[want] {
			t.Errorf("missing %q in %v", want, res.changes)
		}
	}
	if len(res.changes) != 4 {
		t.Errorf("only those four should be clouded: %v", res.changes)
	}
	if strings.Join(res.other, ",") != "server.js" {
		t.Errorf("server.js is on no sheet: %v", res.other)
	}
	txt := res.text()
	for _, want := range []string{"Δ GET /api/orders", "Δ /history.html", "POST /api/orders", "writes orders", "Also changed, not in the map: server.js"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text lacks %q:\n%s", want, txt)
		}
	}
	html := string(renderDrawings(res.cur, res.changes, drawMeta{Version: "history", Base: res.baseName}, nil))
	if strings.Count(html, `class="node changed"`) < 3 || !strings.Contains(html, "API routes") || strings.Contains(html, "<script") {
		t.Error("map: changes marked, the routes table, and no scripts")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
