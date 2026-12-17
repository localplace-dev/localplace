package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// The workspace: privvy shows one tab per lane (the app, plus a live panel
// with the lane's branch, git status, last command and server logs). This
// small server, on 127.0.0.1 with a random token, tells privvy what tabs
// exist and which one the agent wants in front.

type workspace struct {
	lab   *lab
	token string
	ln    net.Listener
	srv   *http.Server

	mu       sync.Mutex
	focus    string
	focusSeq int
}

func (b *lab) workspace() (*workspace, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ws != nil {
		return b.ws, nil
	}
	tok := make([]byte, 24)
	if _, err := rand.Read(tok); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	w := &workspace{lab: b, token: hex.EncodeToString(tok), ln: ln}
	w.srv = &http.Server{Handler: w, ReadHeaderTimeout: 10 * time.Second}
	go w.srv.Serve(ln)
	b.ws = w
	return w, nil
}

func (w *workspace) close() { w.srv.Close() }

// URL is what privvy --workspace opens.
func (w *workspace) URL() string {
	return fmt.Sprintf("http://%s/ws/state?t=%s", w.ln.Addr(), w.token)
}

// DashURL is what the localplace dashboard reads (one request for all lanes).
func (w *workspace) DashURL() string {
	return fmt.Sprintf("http://%s/ws/dash?t=%s", w.ln.Addr(), w.token)
}

// dashLane is one lane as the dashboard shows it.
type dashLane struct {
	Name    string           `json:"name"`
	Branch  string           `json:"branch"`
	Port    int              `json:"port"`
	Running bool             `json:"running"`
	Path    string           `json:"path"`
	Change  string           `json:"change"`
	Pass    int              `json:"pass"`
	Fail    int              `json:"fail"`
	Steps   int              `json:"steps"`
	Record  []map[string]any `json:"record"`
}

func (w *workspace) dash(rw http.ResponseWriter) {
	lanes := []dashLane{}
	for _, l := range w.lab.laneList() {
		rec := l.record()
		d := dashLane{Name: l.Name, Branch: l.Branch, Port: l.Port, Running: l.running(), Path: l.workdir, Change: l.diffSize(), Steps: len(rec), Record: []map[string]any{}}
		for _, it := range latest(rec) {
			if it.OK {
				d.Pass++
			} else {
				d.Fail++
			}
		}
		for i := len(rec) - 1; i >= 0 && len(d.Record) < 40; i-- {
			it := rec[i]
			d.Record = append(d.Record, map[string]any{"n": it.N, "kind": it.Kind, "what": it.What, "ok": it.OK,
				"detail": it.Detail, "rev": it.Rev, "when": it.When.UnixMilli()})
		}
		lanes = append(lanes, d)
	}
	w.lab.mu.Lock()
	open := w.lab.wsOpen != nil && !isClosed(w.lab.wsOpen)
	w.lab.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(map[string]any{"lanes": lanes, "privvyOpen": open})
}

func (w *workspace) setFocus(name string) {
	w.mu.Lock()
	w.focus = name
	w.focusSeq++
	w.mu.Unlock()
}

func (w *workspace) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("t")), []byte(w.token)) != 1 {
		http.Error(rw, "forbidden", http.StatusForbidden)
		return
	}
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	p := r.URL.Path
	switch {
	case p == "/ws/state":
		w.state(rw)
	case p == "/ws/dash":
		w.dash(rw)
	case p == "/ws/panel.js":
		rw.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		fmt.Fprint(rw, panelJS)
	case p == "/ws/panel.css":
		rw.Header().Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(rw, panelCSS)
	case strings.HasPrefix(p, "/ws/panel/") && strings.HasSuffix(p, "/data"):
		w.panelData(rw, strings.TrimSuffix(strings.TrimPrefix(p, "/ws/panel/"), "/data"))
	case strings.HasPrefix(p, "/ws/panel/"):
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'")
		name := strings.TrimPrefix(p, "/ws/panel/")
		if !laneName.MatchString(name) {
			http.NotFound(rw, r)
			return
		}
		fmt.Fprint(rw, strings.ReplaceAll(fmt.Sprintf(panelHTML, name), "TOKEN", w.token))
	default:
		http.NotFound(rw, r)
	}
}

type wsTab struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Panel   string `json:"panel"`
	Branch  string `json:"branch"`
	Path    string `json:"path"`
	Running bool   `json:"running"`
}

func (w *workspace) state(rw http.ResponseWriter) {
	tabs := []wsTab{}
	for _, l := range w.lab.laneList() {
		tabs = append(tabs, wsTab{
			Name: l.Name, URL: fmt.Sprintf("http://localhost:%d/", l.Port),
			Panel:  fmt.Sprintf("http://%s/ws/panel/%s?t=%s", w.ln.Addr(), l.Name, w.token),
			Branch: l.Branch, Path: l.workdir, Running: l.running(),
		})
	}
	w.mu.Lock()
	out := map[string]any{"tabs": tabs, "focus": w.focus, "focusSeq": w.focusSeq}
	w.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(out)
}

func (w *workspace) panelData(rw http.ResponseWriter, name string) {
	l := w.lab.lane(name)
	if l == nil {
		http.Error(rw, `{"error":"lane stopped"}`, http.StatusNotFound)
		return
	}
	status := ""
	if l.worktree != "" {
		status, _ = git(l.worktree, "status", "--short", "--branch")
	}
	d := map[string]any{
		"name": l.Name, "branch": l.Branch, "ref": l.Ref, "path": l.workdir, "port": l.Port,
		"running": l.running(), "git": status, "logs": l.logs.tail(80),
		"up": time.Since(l.started).Round(time.Second).String(),
	}
	rec := l.record()
	if len(rec) > 60 {
		rec = rec[len(rec)-60:]
	}
	items := make([]map[string]any, 0, len(rec))
	for i := len(rec) - 1; i >= 0; i-- { // newest first
		it := rec[i]
		items = append(items, map[string]any{"n": it.N, "kind": it.Kind, "what": it.What, "ok": it.OK,
			"detail": it.Detail, "rev": it.Rev, "ago": time.Since(it.When).Round(time.Second).String()})
	}
	d["record"] = items
	d["change"] = l.diffSize()
	l.mu.Lock()
	if r := l.lastRun; r != nil {
		d["lastRun"] = map[string]any{"command": r.Command, "exit": r.ExitCode, "timedOut": r.TimedOut,
			"took": r.Duration.String(), "ago": time.Since(r.When).Round(time.Second).String(), "output": tailLines(r.Output, 40)}
	}
	l.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(d)
}

const panelHTML = `<!doctype html><html><head><meta charset="utf-8"><title>%[1]s</title>
<link rel="stylesheet" href="/ws/panel.css?t=TOKEN"></head>
<body data-lane="%[1]s"><header><b id="name">%[1]s</b> <span id="state" class="pill">…</span></header>
<section><h2>Branch</h2><div id="branch" class="mono"></div><div id="path" class="mono muted small"></div></section>
<section><h2>Changes <span id="change" class="muted small"></span></h2><pre id="git"></pre></section>
<section><h2>Test record</h2><div class="muted small">Kept here only. Gone when the lane stops.</div><ol id="rec"></ol></section>
<section><h2>Last command</h2><div id="runhead" class="small"></div><pre id="run"></pre></section>
<section><h2>Server output</h2><pre id="logs"></pre></section>
<script src="/ws/panel.js?t=TOKEN"></script></body></html>`

const panelCSS = `:root{color-scheme:light dark;--fg:#e9edf5;--muted:#8a93a6;--bg:#12151d;--line:#232838;--ok:#3ddc84;--bad:#ff6b6b;--acc:#5b9bff}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:13px/1.45 -apple-system,system-ui,Segoe UI,sans-serif}
header{position:sticky;top:0;background:var(--bg);padding:12px 14px;border-bottom:1px solid var(--line);display:flex;gap:8px;align-items:center}
header b{font-size:15px}section{padding:10px 14px;border-bottom:1px solid var(--line)}h2{margin:0 0 6px;font-size:11px;letter-spacing:.08em;text-transform:uppercase;color:var(--acc)}
pre{margin:0;white-space:pre-wrap;word-break:break-word;font:11.5px/1.45 ui-monospace,Menlo,Consolas,monospace;color:#cfd6e4;max-height:260px;overflow:auto}
.mono{font-family:ui-monospace,Menlo,Consolas,monospace}.muted{color:var(--muted)}.small{font-size:11.5px}
ol{margin:6px 0 0;padding:0;list-style:none;max-height:300px;overflow:auto}ol li{padding:4px 0;border-top:1px solid var(--line);font-size:11.5px}ol li .k{display:inline-block;min-width:46px;color:var(--muted)}ol li .d{display:block;color:var(--muted);word-break:break-word}
.pill{font-size:11px;padding:1px 8px;border-radius:999px;border:1px solid var(--line)}.ok{color:var(--ok);border-color:var(--ok)}.bad{color:var(--bad);border-color:var(--bad)}`

const panelJS = `(function(){var lane=document.body.dataset.lane,t=new URLSearchParams(location.search).get('t'),$=function(i){return document.getElementById(i)};
function show(d){$('state').textContent=d.running?'running · up '+d.up:'stopped';$('state').className='pill '+(d.running?'ok':'bad');
$('branch').textContent=d.branch||(d.ref?d.ref+' (read-only)':'folder as is');$('path').textContent=d.path+'  ·  localhost:'+d.port;
$('git').textContent=d.git||'(not a checkout of its own)';$('change').textContent=d.change?'· '+d.change:'';
var ol=$('rec');ol.textContent='';(d.record||[]).forEach(function(it){var li=document.createElement('li'),k=document.createElement('span'),m=document.createElement('b'),w=document.createElement('span'),dd=document.createElement('span');
k.className='k';k.textContent='#'+it.n+' '+it.kind;m.textContent=it.kind==='note'||it.kind==='commit'?'':(it.ok?'✓ ':'✗ ');m.className=it.ok?'ok':'bad';w.textContent=it.what;dd.className='d';dd.textContent=(it.detail?it.detail+' · ':'')+(it.rev?'@'+it.rev+' · ':'')+it.ago+' ago';
li.append(k,m,w,dd);ol.append(li)});if(!(d.record||[]).length){var e=document.createElement('li');e.className='muted';e.textContent='Nothing tested yet';ol.append(e)}
if(d.lastRun){var r=d.lastRun;$('runhead').textContent=r.command+' · '+(r.timedOut?'timed out':r.exit===0?'passed':'exit '+r.exit)+' · '+r.took+' · '+r.ago+' ago';$('runhead').className='small '+(r.exit===0?'ok':'bad');$('run').textContent=r.output}
else{$('runhead').textContent='Nothing run yet';$('run').textContent=''}
var lg=$('logs'),atEnd=lg.scrollTop+lg.clientHeight>=lg.scrollHeight-4;lg.textContent=d.logs;if(atEnd)lg.scrollTop=lg.scrollHeight}
function tick(){fetch('/ws/panel/'+encodeURIComponent(lane)+'/data?t='+encodeURIComponent(t)).then(function(r){if(!r.ok)throw 0;return r.json()}).then(show).catch(function(){$('state').textContent='stopped';$('state').className='pill bad'})}
tick();setInterval(tick,1000)})();`
