package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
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
	Testers int              `json:"testers"`
	Tally   string           `json:"tally"`
	Record  []map[string]any `json:"record"`
	Panel   string           `json:"panel"`   // the lane sidebar (Talk and Lane), for the localplace app
	Ready   *readyInfo       `json:"ready"`   // the agent says it's ready to try, and the person hasn't decided yet
	Verdict string           `json:"verdict"` // the person's latest call: picked or needs work
	Phone   string           `json:"phone"`   // QR (SVG) that pairs a phone with this version
	Project string           `json:"project"` // the project folder's name
	Root    string           `json:"root"`    // the project folder: where its decisions are kept
	Proof   *proof           `json:"proof"`   // with a ready version: tests, files, risk, rules
	Reviews []review         `json:"reviews"` // other agents' reviews of it
	Version string           `json:"version"` // its saved-version id
}

func (w *workspace) dash(rw http.ResponseWriter) {
	lanes := w.dashLanes()
	w.lab.mu.Lock()
	open := w.lab.wsOpen != nil && !isClosed(w.lab.wsOpen)
	w.lab.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(map[string]any{"lanes": lanes, "privvyOpen": open})
}

// dashLanes summarizes every lane: the dashboard's cards and the brief.
func (w *workspace) dashLanes() []dashLane {
	lanes := []dashLane{}
	for _, l := range w.lab.laneList() {
		rec := l.record()
		d := dashLane{Name: l.Name, Branch: l.Branch, Port: l.Port, Running: l.running(), Path: l.workdir, Change: l.diffSize(), Steps: len(rec), Record: []map[string]any{},
			Testers: len(l.testers()), Tally: tallyText(l.tally()),
			Panel: fmt.Sprintf("http://%s/ws/panel/%s?t=%s", w.ln.Addr(), l.Name, w.token),
			Ready: l.readyNow(), Verdict: l.verdict(), Project: filepath.Base(l.root()), Root: l.root()}
		if d.Ready != nil {
			d.Proof = l.proofNow()
			d.Version = versionID(l.root(), l.Name)
			d.Reviews = loadReviews(d.Version)
			if d.Proof.Shot > 0 {
				d.Ready.Shot = fmt.Sprintf("http://%s/ws/panel/%s/shot/%d?t=%s", w.ln.Addr(), l.Name, d.Proof.Shot, w.token)
			}
		}
		if l.inviteLink() != "" {
			d.Phone = fmt.Sprintf("http://%s/ws/panel/%s/invite.svg?t=%s", w.ln.Addr(), l.Name, w.token)
		}
		for _, it := range latest(rec) {
			if it.OK {
				d.Pass++
			} else {
				d.Fail++
			}
		}
		for i := len(rec) - 1; i >= 0 && len(d.Record) < 40; i-- {
			it := rec[i]
			by := it.By
			if it.Device != "" {
				by = "team:" + it.By
			}
			d.Record = append(d.Record, map[string]any{"n": it.N, "kind": it.Kind, "what": it.What, "ok": it.OK, "by": by,
				"detail": it.Detail, "rev": it.Rev, "when": it.When.UnixMilli()})
		}
		lanes = append(lanes, d)
	}
	return lanes
}

// talk shows Messages in the lane panel (read along, join in): the same
// as the command center's, through this server's token.
func (w *workspace) talk(rw http.ResponseWriter, r *http.Request, p string) {
	if p == "/ws/talk" {
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/api/talk"
		talkAPI(rw, r2, "", "", "", "", "")
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("X-Localplace") != "1" {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	var a struct{ Room, Text, Lane string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 40<<10)).Decode(&a); err != nil {
		http.Error(rw, "bad request", http.StatusBadRequest)
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/api/talk/say"
	talkAPI(rw, r2, "", a.Room, a.Text, "", a.Lane)
}

// act is what the person does in a lane's panel: a note for the agent, a
// pick, "needs work", or running the last command again.
func (w *workspace) act(rw http.ResponseWriter, r *http.Request, name string) {
	// Only the panel's own script: other pages can't send this header
	// without a CORS preflight, which we never allow.
	if r.Method != http.MethodPost || r.Header.Get("X-Localplace") != "1" {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	l := w.lab.lane(name)
	if l == nil {
		http.Error(rw, `{"error":"lane stopped"}`, http.StatusNotFound)
		return
	}
	var a struct{ Action, Text string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&a); err != nil {
		http.Error(rw, "bad request", http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(a.Text)
	switch a.Action {
	case "note":
		if text == "" {
			http.Error(rw, "empty note", http.StatusBadRequest)
			return
		}
		l.add(iteration{Kind: "note", What: text, OK: true, By: "you"})
		w.lab.tell(fmt.Sprintf("on lane %s: %q", name, text))
	case "pick", "needs-work": // text, if any, is why: it goes into the project's decisions
		w.lab.decide(l, a.Action == "pick", text)
	case "team-invite":
		if teamInvite == nil {
			http.Error(rw, "Inviting people off your network is part of localplace Pro Company plans.", http.StatusPaymentRequired)
			return
		}
		link, err := teamInvite(l)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		l.mu.Lock()
		l.teamLink = link
		l.mu.Unlock()
	case "member-invite":
		if memberInvite == nil {
			http.Error(rw, "Inviting Company members end to end is part of localplace Pro Company plans.", http.StatusPaymentRequired)
			return
		}
		code, err := memberInvite(l)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		l.mu.Lock()
		l.joinCode = code
		l.mu.Unlock()
	case "member-stop":
		if memberStop != nil {
			memberStop(l)
		}
		l.mu.Lock()
		l.joinCode = ""
		l.mu.Unlock()
	case "team-stop":
		if teamStop != nil {
			teamStop(l)
		}
		l.mu.Lock()
		l.teamLink = ""
		l.mu.Unlock()
	case "rerun":
		l.mu.Lock()
		last := l.lastRun
		l.mu.Unlock()
		if last == nil {
			http.Error(rw, "nothing to run again", http.StatusBadRequest)
			return
		}
		go func() { // runIn records the result; the panel shows it
			r := l.runIn(last.Command, 0)
			st := "passed"
			if r.ExitCode != 0 {
				st = fmt.Sprintf("failed (exit %d)", r.ExitCode)
			}
			w.lab.tell(fmt.Sprintf("ran `%s` again in lane %s: %s", last.Command, name, st))
		}()
	default:
		http.Error(rw, "unknown action", http.StatusBadRequest)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	fmt.Fprint(rw, `{"ok":true}`)
}

// serveShot sends a screenshot a look step kept: "<lane>/shot/<n>".
func (w *workspace) serveShot(rw http.ResponseWriter, rest string) {
	name, num, _ := strings.Cut(rest, "/shot/")
	n, err := strconv.Atoi(num)
	l := w.lab.lane(name)
	if err != nil || l == nil {
		http.NotFound(rw, nil)
		return
	}
	png := l.shot(n)
	if png == nil {
		http.NotFound(rw, nil)
		return
	}
	rw.Header().Set("Content-Type", "image/png")
	rw.Write(png)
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
	case p == "/ws/compare" || strings.HasPrefix(p, "/ws/compare/") || p == "/ws/compare.js" || p == "/ws/compare.css":
		w.serveCompare(rw, r, p)
	case p == "/ws/talk" || p == "/ws/talk/say":
		w.talk(rw, r, p)
	case p == "/ws/panel.js":
		rw.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		fmt.Fprint(rw, panelJS)
	case p == "/ws/panel.css":
		rw.Header().Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(rw, panelCSS+panelSpaceCSS+panelClassicCSS)
	case strings.HasPrefix(p, "/ws/panel/") && strings.HasSuffix(p, "/act"):
		w.act(rw, r, strings.TrimSuffix(strings.TrimPrefix(p, "/ws/panel/"), "/act"))
	case strings.HasPrefix(p, "/ws/panel/") && strings.HasSuffix(p, "/invite.svg"):
		l := w.lab.lane(strings.TrimSuffix(strings.TrimPrefix(p, "/ws/panel/"), "/invite.svg"))
		link := ""
		if l != nil {
			link = l.inviteLink()
			if r.URL.Query().Get("team") == "1" {
				l.mu.Lock()
				link = l.teamLink
				l.mu.Unlock()
			}
		}
		if link == "" {
			http.NotFound(rw, r)
			return
		}
		rw.Header().Set("Content-Type", "image/svg+xml")
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		fmt.Fprint(rw, qrSVG(link))
	case strings.HasPrefix(p, "/ws/panel/") && strings.Contains(p, "/shot/"):
		w.serveShot(rw, strings.TrimPrefix(p, "/ws/panel/"))
	case strings.HasPrefix(p, "/ws/panel/") && strings.HasSuffix(p, "/data"):
		w.panelData(rw, strings.TrimSuffix(strings.TrimPrefix(p, "/ws/panel/"), "/data"))
	case strings.HasPrefix(p, "/ws/panel/"):
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'")
		name := strings.TrimPrefix(p, "/ws/panel/")
		if !laneName.MatchString(name) {
			http.NotFound(rw, r)
			return
		}
		thread := name
		if l := w.lab.lane(name); l != nil {
			thread = laneThread(l)
		}
		page := strings.ReplaceAll(fmt.Sprintf(panelHTML, name), "TOKEN", w.token)
		fmt.Fprint(rw, themedHTML(strings.ReplaceAll(page, "THREAD", html.EscapeString(thread))))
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
	if len(w.lab.laneList()) > 0 {
		tabs = append(tabs, w.compareTabEntry()) // first: every lane side by side, and the merge
	}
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
	files := ""
	if l.worktree != "" {
		files, _ = git(l.worktree, "status", "--short")
	}
	rec := l.record()
	pass, fail := 0, 0
	for _, it := range latest(rec) {
		if it.OK {
			pass++
		} else {
			fail++
		}
	}
	if len(rec) > 60 {
		rec = rec[len(rec)-60:]
	}
	items := make([]map[string]any, 0, len(rec))
	for i := len(rec) - 1; i >= 0; i-- { // newest first
		it := rec[i]
		by := it.By
		if it.Device != "" {
			by = "team:" + it.By
		}
		items = append(items, map[string]any{"n": it.N, "kind": it.Kind, "what": it.What, "ok": it.OK, "by": by,
			"shot": it.Shot, "detail": it.Detail, "rev": it.Rev, "when": it.When.UnixMilli()})
	}
	d := map[string]any{
		"testers": l.testers(), "tally": tallyText(l.tally()), "invite": l.inviteLink(), "teamAvailable": teamInvite != nil,
		"name": l.Name, "branch": l.Branch, "ref": l.Ref, "path": l.workdir, "port": l.Port,
		"running": l.running(), "files": files, "logs": l.logs.tail(80), "change": l.diffSize(),
		"pass": pass, "fail": fail, "verdict": l.verdict(), "record": items,
	}
	l.mu.Lock()
	d["teamLink"] = l.teamLink
	d["joinCode"] = l.joinCode
	if r := l.lastRun; r != nil {
		d["lastRun"] = map[string]any{"command": r.Command, "exit": r.ExitCode, "timedOut": r.TimedOut,
			"took": r.Duration.Round(10 * time.Millisecond).String(), "when": r.When.UnixMilli(), "output": tailLines(r.Output, 40)}
	}
	l.mu.Unlock()
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(d)
}

// The lane panel: what the person sees beside each version in privvy, and
// where they talk to the agent about it. Everything is built with
// textContent; nothing from the lane is ever parsed as HTML.
const panelHTML = `<!doctype html><html><head><meta charset="utf-8"><title>%[1]s</title>
<link rel="stylesheet" href="/ws/panel.css?t=TOKEN"></head>
<body data-lane="%[1]s" data-thread="THREAD">
<header><div class="row"><span id="dot" class="dot"></span><b id="name">%[1]s</b><span id="verdict" class="pill" hidden></span><span id="tests" class="pill"></span></div>
<div id="sub" class="muted small"></div>
<div class="views" role="tablist"><button id="v-talk" type="button" role="tab">Messages</button><button id="v-lane" type="button" role="tab">Details</button></div></header>
<div id="view-talk">
<section class="talk"><label for="note" class="small muted">Tell the agent about this version</label>
<textarea id="note" rows="2" placeholder="The prices feel cramped on desktop"></textarea>
<div class="actions"><button id="send" type="button">Send note</button><button id="pick" type="button">Pick this one</button><button id="nope" type="button" title="Needs work">Needs work</button></div>
<div id="said" class="small muted" role="status"></div></section>
<section id="talkbox" hidden><div class="row"><h2 class="grow">On this version</h2><span id="talkroom" class="small muted"></span></div>
<p class="small muted">With your agents on other computers and your team. Sealed end to end.</p>
<ol id="talklog" class="talklog"></ol>
<textarea id="talknote" rows="2" placeholder="Say something to the agents"></textarea>
<div class="actions"><button id="talksend" type="button">Send</button></div><div id="talksaid" class="small muted" role="status"></div></section>
<p id="talkoff" class="small muted" hidden>Company plans add Messages: your agents on other computers and your team discuss this version here.</p>
</div>
<div id="view-lane">
<section><div class="row"><h2 class="grow">Testers</h2><span id="tally" class="small muted"></span><button id="invite" type="button" class="small-btn">Invite a tester</button></div>
<div id="inv" hidden><p class="small inv-h">On your network</p><img id="qr" alt="QR code: scan to test this lane"><p class="small muted">Scan on a phone on this network. They'll see this lane's app and test results (never your server output or files), and can leave notes and votes.</p><code id="invlink" class="small"></code>
<p class="small inv-h">People on your Company plan, end to end</p>
<button id="member" type="button" class="small-btn">Invite a Company member</button>
<div id="memberbox" hidden><p class="small muted">They run this on their computer (localplace Pro with your Company key). It opens this lane in privvy; the relay only sees sealed pieces, and nothing else on this computer is reachable.</p><code id="joincmd" class="small"></code><div class="actions"><button id="joincopy" type="button" class="small-btn">Copy</button><button id="memberstop" type="button" class="small-btn">Stop</button></div></div>
<p class="small inv-h">Anyone else, off your network</p>
<button id="team" type="button" class="small-btn">Invite someone off your network</button>
<div id="teambox" hidden><p class="small inv-h">Off your network · through localplace's relay</p><img id="tqr" alt="QR code: test this lane from anywhere"><p class="small warn">Through localplace's relay: encrypted on the way, but not end-to-end. The relay keeps nothing. Anyone with this link can pair, so share it only with people you trust.</p><code id="teamlink" class="small"></code><button id="teamstop" type="button" class="small-btn">Stop the link</button></div></div>
<ul id="people" class="small"></ul></section>

<section><h2>Test record</h2><ol id="rec"></ol></section>
<details id="d-files"><summary>Changes <span id="change" class="muted"></span></summary><pre id="files"></pre></details>
<details id="d-run"><summary>Last command <span id="runhead" class="muted"></span></summary><button id="rerun" type="button" class="small-btn">Run again</button><pre id="run"></pre></details>
<details id="d-logs"><summary>Server output</summary><pre id="logs"></pre></details>
</div>
<p class="foot muted small">Kept here only. Gone when the lane stops.</p>
<script src="/ws/panel.js?t=TOKEN"></script></body></html>`

const panelCSS = `.views{display:flex;gap:4px;margin-top:10px}.views button{flex:1;padding:6px 0;border-radius:999px;background:transparent;border:0;color:var(--muted);font:inherit;font-size:13px;cursor:pointer}
.views button.on{background:rgba(255,255,255,.09);color:var(--fg)}[hidden]{display:none!important}
.talklog{list-style:none;margin:8px 0;padding:0;max-height:260px;overflow-y:auto;display:flex;flex-direction:column;gap:8px}
.talklog li{padding:8px 10px;border-radius:10px;background:rgba(255,255,255,.05);font-size:13px}.talklog li.mine{background:rgba(120,150,255,.14)}
.talklog .ago{margin-left:6px;color:var(--muted);font-size:11px}.talktext{white-space:pre-wrap;word-break:break-word;margin-top:2px}
:root{color-scheme:light dark;--fg:#e9edf5;--muted:#8a93a6;--bg:#12151d;--card:#181c26;--line:#232838;--ok:#3ddc84;--bad:#ff6b6b;--acc:#5b9bff;--you:#c792ff}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:13px/1.45 -apple-system,system-ui,Segoe UI,sans-serif}
header{position:sticky;top:0;z-index:2;background:var(--bg);padding:12px 14px 10px;border-bottom:1px solid var(--line)}
.row{display:flex;gap:8px;align-items:center}.row b{font:600 14px ui-monospace,Menlo,Consolas,monospace;flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis}
.dot{width:8px;height:8px;border-radius:50%;background:var(--ok);flex:none}.dot.off{background:var(--bad)}
#sub{margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
section,details{padding:10px 14px;border-bottom:1px solid var(--line)}
h2{margin:0 0 6px;font-size:11px;letter-spacing:.08em;text-transform:uppercase;color:var(--acc);font-weight:600}
.talk label{display:block;margin-bottom:6px}
textarea{width:100%;resize:vertical;min-height:44px;font:13px/1.4 inherit;font-family:inherit;color:var(--fg);background:var(--card);border:1px solid var(--line);border-radius:8px;padding:8px}
textarea:focus,button:focus-visible{outline:2px solid var(--acc);outline-offset:1px}
.actions{display:flex;gap:6px;margin-top:8px}
button{font:600 12.5px/1 inherit;font-family:inherit;height:30px;padding:0 10px;border-radius:7px;border:1px solid var(--line);background:var(--card);color:var(--fg);cursor:pointer}
#send{flex:1;background:var(--acc);border-color:var(--acc);color:#0b0f17}#pick{flex:1}
#pick.on{border-color:var(--ok);color:var(--ok)}#nope.on{border-color:var(--bad);color:var(--bad)}
.small-btn{height:26px;margin:4px 0 6px}.grow{flex:1;margin:0}
#inv img{display:block;width:180px;height:180px;margin:8px auto;background:#fff;border-radius:8px;padding:6px}#inv code{display:block;word-break:break-all;color:var(--muted)}
#people{list-style:none;margin:4px 0 0;padding:0}#people li{display:flex;justify-content:space-between;padding:3px 0;color:var(--fg)}
.who.team{color:#e3b341}.inv-h{margin:10px 0 0;font-weight:700;color:var(--fg)}#team{margin-top:10px}.warn{color:#e3b341}#tqr{display:block;width:180px;height:180px;margin:8px auto;background:#fff;border-radius:8px;padding:6px}#teambox code,#memberbox code{display:block;word-break:break-all;color:var(--muted)}
#said{min-height:16px;margin-top:6px}
ol{margin:0;padding:0;list-style:none}
ol li{padding:7px 0;border-top:1px solid var(--line)}ol li:first-child{border-top:0}
.who{font-size:11px;font-weight:700;margin-right:6px;letter-spacing:.02em}.who.you{color:var(--you)}.who.agent{color:var(--acc)}
.mark{font-weight:700;margin-right:4px}.ok{color:var(--ok)}.bad{color:var(--bad)}
.meta{display:block;color:var(--muted);font-size:11.5px;margin-top:2px;word-break:break-word}
.meta a{color:var(--acc);cursor:pointer;text-decoration:none}
li img{display:block;width:100%;margin-top:6px;border-radius:6px;border:1px solid var(--line)}
summary{cursor:pointer;font-size:12px;color:var(--fg);font-weight:600}
pre{margin:6px 0 0;white-space:pre-wrap;word-break:break-word;font:11.5px/1.45 ui-monospace,Menlo,Consolas,monospace;color:#cfd6e4;max-height:240px;overflow:auto}
.pill{font-size:11px;font-weight:700;padding:1px 8px;border-radius:999px;border:1px solid var(--line);white-space:nowrap}
.pill.ok{border-color:var(--ok)}.pill.bad{border-color:var(--bad)}
.muted{color:var(--muted)}.small{font-size:11.5px}.foot{padding:8px 14px;margin:0}
@media (prefers-color-scheme:light){:root{--fg:#16181d;--muted:#5f6672;--bg:#f7f8fa;--card:#fff;--line:#e2e5ea;--ok:#1a7f37;--bad:#cf222e;--acc:#1f6feb;--you:#8250df}pre{color:#30343c}#send{color:#fff}}`

const panelJS = `(function(){
var lane=document.body.dataset.lane,t=new URLSearchParams(location.search).get('t'),$=function(i){return document.getElementById(i)};
var base='/ws/panel/'+encodeURIComponent(lane),q='?t='+encodeURIComponent(t),lastRec='',shown={},teamShown='';
function el(tag,cls,text){var e=document.createElement(tag);if(cls)e.className=cls;if(text!=null)e.textContent=text;return e}
function ago(ms){var s=Math.max(0,Math.round((Date.now()-ms)/1000));return s<60?s+'s ago':s<3600?Math.floor(s/60)+'m ago':Math.floor(s/3600)+'h ago'}
function act(action,text){return fetch(base+'/act'+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:action,text:text||''})})
.then(function(r){if(!r.ok)throw 0;tick()})}
function say(m){$('said').textContent=m}
$('send').onclick=function(){var v=$('note').value.trim();if(!v){say('Write a note first.');$('note').focus();return}
act('note',v).then(function(){$('note').value='';say('Sent. The agent sees it on its next step.')},function(){say('Couldn\'t send: the lane may have stopped.')})};
$('note').addEventListener('keydown',function(e){if(e.key==='Enter'&&(e.metaKey||e.ctrlKey)){e.preventDefault();$('send').click()}});
$('note').addEventListener('input',function(){say('')});
$('pick').onclick=function(){var w=$('note').value.trim();act('pick',w).then(function(){$('note').value='';say('Picked'+(w?', with your note as why':'')+'. The agent sees it on its next step, and it\'s kept in the project\'s decisions.')},function(){say('Couldn\'t send.')})};
$('nope').onclick=function(){var w=$('note').value.trim();if(!w){say('Say what needs work in the box above, then press Needs work.');$('note').focus();return}act('needs-work',w).then(function(){$('note').value='';say('Sent back with your note. It\'s kept in the project\'s decisions.')},function(){say('Couldn\'t send.')})};
$('invite').onclick=function(){var v=$('inv');v.hidden=!v.hidden;if(!v.hidden&&!$('qr').src)$('qr').src=base+'/invite.svg'+q;$('invite').textContent=v.hidden?'Invite a tester':'Hide'};
$('team').onclick=function(){$('team').disabled=true;fetch(base+'/act'+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:'team-invite'})})
.then(function(r){return r.ok?null:r.text()}).then(function(err){$('team').disabled=false;if(err){say(err.trim());return}teamShown='';tick()},function(){$('team').disabled=false;say('Couldn\'t open the link.')})};
$('member').onclick=function(){$('member').disabled=true;fetch(base+'/act'+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:'member-invite'})})
.then(function(r){return r.ok?null:r.text()}).then(function(err){$('member').disabled=false;if(err){say(err.trim());return}tick()},function(){$('member').disabled=false;say('Couldn\'t open it.')})};
$('memberstop').onclick=function(){act('member-stop').then(function(){say('Stopped. Members who joined are disconnected.')})};
$('joincopy').onclick=function(){var t=$('joincmd').textContent;(navigator.clipboard?navigator.clipboard.writeText(t):Promise.reject()).then(function(){say('Copied. Send it to them privately.')},function(){var r=document.createRange();r.selectNodeContents($('joincmd'));getSelection().removeAllRanges();getSelection().addRange(r);say('Selected: press Cmd+C to copy.')})};
$('teamstop').onclick=function(){act('team-stop').then(function(){say('Link stopped. People who joined through it can\'t reach this lane anymore.')})};
$('rerun').onclick=function(){act('rerun').then(function(){say('Running again…')},function(){say('Nothing to run again yet.')})};
function record(d){var sig=JSON.stringify(d.record);if(sig===lastRec){upd();return}lastRec=sig;var ol=$('rec');ol.textContent='';
if(!d.record.length){ol.append(el('li','muted','Nothing yet. Tests, page checks and notes show up here.'));return}
d.record.forEach(function(it){var li=el('li');
var team=(it.by||'').indexOf('team:')===0,tname=team?it.by.slice(5):'';
if(it.kind==='note'){li.append(el('span','who '+(team?'team':it.by==='you'?'you':'agent'),team?tname:it.by==='you'?'YOU':'AGENT'),el('span','',it.what))}
else if(it.kind==='vote'){li.append(el('span','who team',tname),el('span',it.ok?'ok':'bad','voted: '+(it.what==='picked'?'looks good':'needs work')))}
else if(it.kind==='verdict'){li.append(el('span','who you','YOU'),el('span',it.ok?'ok':'bad',it.what==='picked'?'Picked this version':'Needs work'))}
else if(it.kind==='commit'){li.append(el('span','who agent','COMMIT'),el('span','',it.what))}
else if(it.kind==='merge'){li.append(el('span','who you','YOU'),el('span','ok',it.what.charAt(0).toUpperCase()+it.what.slice(1)))}
else{li.append(el('span','mark '+(it.ok?'ok':'bad'),it.ok?'✓':'✗'),el('span','',it.kind+' '+it.what))}
var m=el('span','meta');var bits=[];if(it.detail)bits.push(it.detail);if(it.rev)bits.push('@'+it.rev);
m.append(bits.join(' · ')+(bits.length?' · ':''));var a=el('span','ago',ago(it.when));a.dataset.when=it.when;m.append(a);
if(it.shot){m.append(' · ');var s=el('a','',shown[it.n]?'hide screenshot':'see screenshot');s.onclick=function(){shown[it.n]=!shown[it.n];lastRec='';tick()};m.append(s)}
li.append(m);if(it.shot&&shown[it.n]){var img=el('img');img.alt='What the agent saw';img.src=base+'/shot/'+it.n+q;li.append(img)}
ol.append(li)})}
function upd(){document.querySelectorAll('.ago').forEach(function(e){e.textContent=ago(+e.dataset.when)})}
function show(d){$('dot').className='dot'+(d.running?'':' off');
$('tally').textContent=d.tally||'';$('invlink').textContent=d.invite||'';
$('team').hidden=!!d.teamLink;$('team').textContent=d.teamAvailable?'Invite someone off your network':'Invite someone off your network (Company)';
$('member').hidden=!!d.joinCode;$('member').textContent=d.teamAvailable?'Invite a Company member':'Invite a Company member (Company)';
$('memberbox').hidden=!d.joinCode;$('joincmd').textContent=d.joinCode?'localplace join '+d.joinCode:'';
$('teambox').hidden=!d.teamLink;$('teamlink').textContent=d.teamLink||'';if(d.teamLink&&teamShown!==d.teamLink){teamShown=d.teamLink;$('tqr').src=base+'/invite.svg'+q+'&team=1&v='+encodeURIComponent(d.teamLink.slice(-8))}
var pl=$('people');pl.textContent='';(d.testers||[]).forEach(function(p){var li=el('li');li.append(el('span','',p.name),el('span','muted',ago(p.when)));pl.append(li)});
if(!(d.testers||[]).length)pl.append(el('li','muted','No one else is testing this lane yet.'));
var tests=$('tests');if(d.pass+d.fail===0){tests.textContent='not tested';tests.className='pill'}else if(d.fail){tests.textContent=d.fail+' failing';tests.className='pill bad'}else{tests.textContent=d.pass+' passing';tests.className='pill ok'}
var v=$('verdict');v.hidden=!d.verdict;v.textContent=d.verdict==='picked'?'picked':'needs work';v.className='pill '+(d.verdict==='picked'?'ok':'bad');
$('pick').className=d.verdict==='picked'?'on':'';$('nope').className=d.verdict==='needs work'?'on':'';
$('sub').textContent=[d.branch?'branch '+d.branch:(d.ref?d.ref+' (read-only)':'folder as is'),d.change,'localhost:'+d.port].filter(Boolean).join(' · ');$('sub').title=d.path;
$('change').textContent=d.change?'· '+d.change:'';$('files').textContent=d.files||'No changes.';
if(d.lastRun){var r=d.lastRun;$('runhead').textContent='· '+r.command+' '+(r.timedOut?'timed out':r.exit===0?'passed':'exit '+r.exit)+' · '+ago(r.when);$('run').textContent=r.output;$('rerun').hidden=false}
else{$('runhead').textContent='· nothing run yet';$('run').textContent='';$('rerun').hidden=true}
var lg=$('logs'),atEnd=lg.scrollTop+lg.clientHeight>=lg.scrollHeight-4;lg.textContent=d.logs;if(atEnd)lg.scrollTop=lg.scrollHeight;
record(d)}
function tick(){fetch(base+'/data'+q).then(function(r){if(!r.ok)throw 0;return r.json()}).then(show).catch(function(){$('dot').className='dot off';$('tests').textContent='lane stopped';$('tests').className='pill bad'})}
var thread=document.body.dataset.thread||lane,talkRoom='',talkTop=-1;
function view(v){try{localStorage.setItem('lp-view',v)}catch(e){}$('view-talk').hidden=v!=='talk';$('view-lane').hidden=v!=='lane';
$('v-talk').className=v==='talk'?'on':'';$('v-lane').className=v==='lane'?'on':'';$('v-talk').setAttribute('aria-selected',v==='talk');$('v-lane').setAttribute('aria-selected',v==='lane')}
$('v-talk').onclick=function(){view('talk')};$('v-lane').onclick=function(){view('lane')};
var saved='';try{saved=localStorage.getItem('lp-view')||''}catch(e){}view(saved==='lane'?'lane':'talk');
function talk(){if(document.hidden)return;fetch('/ws/talk'+q+'&lane='+encodeURIComponent(thread)).then(function(r){return r.json()}).then(function(d){var rooms=(d&&d.available&&d.rooms)||[];
$('talkbox').hidden=!rooms.length;$('talkoff').hidden=!!(d&&d.available);if(!rooms.length)return;var rm=rooms[0];talkRoom=rm.name;
$('talkroom').textContent=thread+' · '+rm.name+(rooms.length>1?' (+'+(rooms.length-1)+' more rooms in the localplace app)':'');
var ms=(rm.msgs||[]).slice(-8),top=ms.length?ms[ms.length-1].seq:0;if(top===talkTop)return;talkTop=top;var ol=$('talklog');ol.textContent='';
if(!ms.length)ol.append(el('li','muted small','Nothing on this version yet. Agents use talk_send with lane: '+lane+'.'));
ms.forEach(function(m){var li=el('li',m.mine?'mine':'');li.append(el('span','who '+(m.kind==='human'?'you':'agent'),m.kind==='human'?m.from+' (person)':m.from+"'s agent"));
var a=el('span','ago',ago(m.at));a.dataset.when=m.at;li.append(a,el('div','talktext',m.text));ol.append(li)});ol.scrollTop=ol.scrollHeight}).catch(function(){})}
function talkSend(){var v=$('talknote').value.trim();if(!v||!talkRoom)return;fetch('/ws/talk/say'+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({room:talkRoom,text:v,lane:thread})})
.then(function(r){return r.ok?null:r.json().then(function(j){return j.error||'Couldn\'t send.'})}).then(function(err){if(err){$('talksaid').textContent=err;return}$('talknote').value='';$('talksaid').textContent='';talk()},function(){$('talksaid').textContent='Couldn\'t send.'})}
$('talksend').onclick=talkSend;$('talknote').addEventListener('keydown',function(e){if(e.key==='Enter'&&(e.metaKey||e.ctrlKey)){e.preventDefault();talkSend()}});
tick();setInterval(tick,1000);talk();setInterval(talk,4000)})();`
