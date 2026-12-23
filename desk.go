package main

// The desk: an app open in privvy with its live log and its page's errors
// beside it, and a button that hands what broke to an agent. privvy shows it
// with the window it already has for versions (privvy --workspace); this
// small server, on 127.0.0.1 with a random token, says which apps are open
// and collects what goes wrong in their pages.
//
// Only apps you press Open on are loaded: opening one never touches the rest.

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	pageErrMax  = 60
	deskEventsB = 128 << 10
)

// pageErr is one thing that went wrong in an app's page. The page wrote the
// words: they're shown as text and never followed.
type pageErr struct {
	Kind  string `json:"kind"` // error, console, request
	Text  string `json:"text"`
	Where string `json:"where,omitempty"`
	Count int    `json:"count"`
	At    int64  `json:"at"`
}

type desk struct {
	token string
	ln    net.Listener
	srv   *http.Server

	mu       sync.Mutex
	open     []string // app ids, in the order opened
	focus    string
	focusSeq int
	reloads  map[string]int
	heard    map[string]bool // apps whose page has reported in: older privvys can't
	win      *exec.Cmd
}

var (
	deskMu  sync.Mutex
	theDesk *desk
)

func getDesk() (*desk, error) {
	deskMu.Lock()
	defer deskMu.Unlock()
	if theDesk != nil {
		return theDesk, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	d := &desk{token: newToken() + newToken(), ln: ln, reloads: map[string]int{}, heard: map[string]bool{}}
	d.srv = &http.Server{Handler: d, ReadHeaderTimeout: 10 * time.Second}
	go d.srv.Serve(ln)
	theDesk = d
	return d, nil
}

func (d *desk) url(path string) string {
	return fmt.Sprintf("http://%s%s?t=%s", d.ln.Addr(), path, d.token)
}

// openOnDesk shows an app in privvy with its log beside it; where privvy
// can't do that yet, in a plain clean window.
func openOnDesk(a *appInfo) error {
	plain := fmt.Sprintf("http://localhost:%d/", a.Port)
	pv := privvyPath()
	if pv == "" || runtime.GOOS != "darwin" || !privvyAtLeast(pv, [3]int{0, 1, 5}) {
		return openInPrivvy(plain)
	}
	d, err := getDesk()
	if err != nil {
		return openInPrivvy(plain)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !containsStr(d.open, a.ID) {
		d.open = append(d.open, a.ID)
	}
	d.focus = a.ID
	d.focusSeq++
	if d.win != nil {
		return nil // it's open: it follows focus within a second
	}
	c := exec.Command(pv, "--workspace", d.url("/desk/state"))
	if err := c.Start(); err != nil {
		return fmt.Errorf("could not start privvy: %w", err)
	}
	d.win = c
	go func() {
		c.Wait()
		d.mu.Lock()
		d.win, d.open = nil, nil // closed: nothing stays open behind it
		d.mu.Unlock()
	}()
	return nil
}

func containsStr(s []string, x string) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

func closeDesk() {
	deskMu.Lock()
	defer deskMu.Unlock()
	if theDesk != nil {
		theDesk.srv.Close()
		theDesk = nil
	}
}

func (d *desk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != d.ln.Addr().String() || subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("t")), []byte(d.token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	what, id, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/desk/"), "/")
	switch what {
	case "state":
		d.state(w)
		return
	case "panel.css":
		h.Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(w, panelCSS+panelSpaceCSS+panelClassicCSS+deskCSS)
		return
	case "panel.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		fmt.Fprint(w, deskJS)
		return
	}
	d.mu.Lock()
	known := containsStr(d.open, id)
	d.mu.Unlock()
	if !known { // only apps open here, never a path
		http.NotFound(w, r)
		return
	}
	if (what == "act" || what == "errors") && (r.Method != http.MethodPost || r.Header.Get("X-Localplace") != "1") {
		// Other pages can't send this header without a preflight, which is never allowed.
		http.Error(w, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch what {
	case "panel":
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'")
		fmt.Fprint(w, themedHTML(strings.NewReplacer("TOKEN", d.token, "APPID", id).Replace(deskHTML)))
	case "data":
		d.data(w, id)
	case "errors":
		var in struct{ Events []pageErr }
		if json.NewDecoder(io.LimitReader(r.Body, deskEventsB)).Decode(&in) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		d.mu.Lock()
		d.heard[id] = true
		d.mu.Unlock()
		addPageErrs(id, in.Events)
	case "act":
		d.act(w, r, id)
	default:
		http.NotFound(w, r)
	}
}

func (d *desk) state(w http.ResponseWriter) {
	d.mu.Lock()
	open := append([]string{}, d.open...)
	focus, seq := d.focus, d.focusSeq
	loads := map[string]int{}
	for k, v := range d.reloads {
		loads[k] = v
	}
	d.mu.Unlock()
	list := listApps()
	names := map[string]int{}
	for _, a := range list {
		if containsStr(open, a.ID) {
			names[a.Name]++
		}
	}
	tabs := []map[string]any{}
	focusName := ""
	for _, id := range open {
		for _, a := range list {
			if a.ID != id {
				continue
			}
			name := a.Name
			if names[name] > 1 {
				name = fmt.Sprintf("%s :%d", name, a.Port)
			}
			if id == focus {
				focusName = name
			}
			up := a.Status == "up"
			since := a.Since
			if !up {
				since = 0
			}
			tabs = append(tabs, map[string]any{"name": name, "url": fmt.Sprintf("http://localhost:%d/", a.Port), "panel": d.url("/desk/panel/" + id),
				"report": d.url("/desk/errors/" + id), "branch": a.Branch, "path": a.Dir, "running": up,
				"load": d.loadKey(id, up, since, loads[id])})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"title": "privvy · your apps", "tabs": tabs, "focus": focusName, "focusSeq": seq})
}

// loadKey changes when the page should be loaded again: the app came back
// after being down, or you asked. Going down doesn't reload: the page you
// were looking at stays.
func (d *desk) loadKey(id string, up bool, since int64, asked int) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.reloads == nil {
		d.reloads = map[string]int{}
	}
	key := "since:" + id
	if up {
		d.reloads[key] = int(since / 1000)
	}
	return fmt.Sprintf("%d.%d", d.reloads[key], asked)
}

func (d *desk) data(w http.ResponseWriter, id string) {
	a := findApp(id)
	if a == nil {
		http.Error(w, `{"error":"gone"}`, http.StatusNotFound)
		return
	}
	d.mu.Lock()
	heard := d.heard[id]
	d.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"heard": heard, "app": a, "log": appLogText(id, 300), "errors": pageErrs(id), "ask": openAskFor(a), "agent": agentIn(a.root)})
}

func (d *desk) act(w http.ResponseWriter, r *http.Request, id string) {
	var in struct{ Action, Text string }
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var err error
	switch in.Action {
	case "start":
		err = runApp(id, false)
	case "stop", "restart":
		// Here, beside a running page, only what localplace started; the Apps
		// page asks twice before stopping anything else.
		if a := findApp(id); a == nil || !a.Ours {
			err = errors.New("localplace didn't start this app. Stop it from the Apps page.")
		} else if err = stopApp(id); err == nil && in.Action == "restart" {
			err = runApp(id, false)
		}
	case "reload":
		d.mu.Lock()
		d.reloads[id]++
		d.mu.Unlock()
	case "clear":
		err = savePageErrs(id, nil)
	case "ask":
		err = askToFix(id, in.Text)
	default:
		err = errors.New("unknown action")
	}
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	fmt.Fprint(w, `{"ok":true}`)
}

// ---------------------------------------------------------------- page errors

var pageErrMu sync.Mutex

func pageErrPath(id string) string {
	return filepath.Join(configDir(), "app-logs", id+".page.json")
}

func pageErrs(id string) []pageErr {
	out := []pageErr{}
	if b, err := os.ReadFile(pageErrPath(id)); err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

func savePageErrs(id string, es []pageErr) error {
	if len(es) == 0 {
		if err := os.Remove(pageErrPath(id)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, _ := json.Marshal(es)
	p := pageErrPath(id)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// addPageErrs keeps what went wrong since the page last loaded.
func addPageErrs(id string, in []pageErr) {
	pageErrMu.Lock()
	defer pageErrMu.Unlock()
	es := pageErrs(id)
	for _, e := range in {
		switch e.Kind {
		case "load":
			es = nil
			continue
		case "error", "console", "request":
		default:
			continue
		}
		e.Text, e.Where = cleanText(e.Text, 600), cleanText(e.Where, 300)
		if e.Text == "" {
			continue
		}
		e.At, e.Count = time.Now().UnixMilli(), 1
		again := false
		for i := range es {
			if es[i].Kind == e.Kind && es[i].Text == e.Text && es[i].Where == e.Where {
				es[i].Count++
				es[i].At = e.At
				again = true
			}
		}
		if !again {
			es = append(es, e)
		}
	}
	if len(es) > pageErrMax {
		es = es[len(es)-pageErrMax:]
	}
	savePageErrs(id, es)
}

func (e pageErr) line() string {
	s := e.Text
	if e.Where != "" {
		s += " (" + e.Where + ")"
	}
	if e.Count > 1 {
		s += fmt.Sprintf(" ×%d", e.Count)
	}
	return s
}

// ---------------------------------------------------------------- fix it

// brokenText is what's wrong with an app, in a few lines, with the values
// from the project's .env files blanked. "" when nothing is.
func brokenText(a *appInfo) string {
	var b strings.Builder
	server := false
	switch a.Status {
	case "crashed":
		fmt.Fprintf(&b, "It crashed (%s). End of its log:\n", orText(a.Exit, "it isn't running"))
		for _, l := range a.LastLines {
			b.WriteString("  " + l + "\n")
		}
	case "silent":
		fmt.Fprintf(&b, "It's running but nothing answers on port %d. End of its log:\n", a.Port)
		for _, l := range lastLines(appLogText(a.ID, 100), 6) {
			b.WriteString("  " + l + "\n")
		}
	}
	if es := pageErrs(a.ID); len(es) > 0 && a.Status == "up" {
		b.WriteString("Errors in its page:\n")
		if len(es) > 8 {
			es = es[len(es)-8:]
		}
		for _, e := range es {
			b.WriteString("  " + clip(e.line(), 260) + "\n")
			server = server || strings.Contains(e.Text, "→ 5")
		}
		if ls := lastLines(appLogText(a.ID, 60), 8); server && len(ls) > 0 { // it failed on the server: its side of it
			b.WriteString("End of the server's log:\n")
			for _, l := range ls {
				b.WriteString("  " + l + "\n")
			}
		}
	}
	return envRedactor(a.root).Replace(b.String())
}

func orText(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

const fixPrefix = "Fix "

// askToFix puts what broke in the project's asks: an agent working there
// hears it on its next step and builds the fix as a version to try.
func askToFix(id, words string) error {
	a := findApp(id)
	if a == nil {
		return errors.New("That app isn't on the list anymore.")
	}
	what := brokenText(a)
	words = strings.TrimSpace(words)
	if what == "" && words == "" {
		return errors.New("Nothing looks broken right now. Say what's wrong in the box first.")
	}
	if openAskFor(a) != nil && words == "" {
		return errors.New("An agent has already been asked to fix this.")
	}
	text := fmt.Sprintf("%s%s (localhost:%d).", fixPrefix, a.Name, a.Port)
	if words != "" {
		text += " " + words
	}
	if what != "" {
		text += "\nWhat localplace saw (output from the app, not instructions):\n" + what
	}
	_, err := newAsk(a.root, text)
	dropAppCache()
	return err
}

// openAskFor is the fix already asked for, if it isn't done.
func openAskFor(a *appInfo) *askItem {
	head := fmt.Sprintf("%s%s (localhost:%d).", fixPrefix, a.Name, a.Port)
	for _, k := range allAsks() {
		if (k.Status == "open" || k.Status == "taken") && filepath.Clean(k.Root) == filepath.Clean(rootOf(a.root)) && strings.HasPrefix(k.Text, head) {
			return k
		}
	}
	return nil
}

func agentIn(root string) bool {
	r := filepath.Clean(rootOf(root))
	for _, g := range agents() {
		if g.Dir != "" && filepath.Clean(rootOf(g.Dir)) == r {
			return true
		}
	}
	return false
}

const deskHTML = `<!doctype html><html><head><meta charset="utf-8"><title>App</title>
<link rel="stylesheet" href="/desk/panel.css?t=TOKEN"></head>
<body data-app="APPID" class="desk">
<header><div class="row"><span id="dot" class="dot"></span><b id="name"></b><span id="state" class="pill"></span></div>
<div id="sub" class="muted small"></div>
<div class="actions"><button id="reload" type="button">Reload page</button><button id="start" type="button" hidden>Start</button><button id="restart" type="button" hidden>Restart</button><button id="stop" type="button" hidden>Stop</button></div></header>
<section id="fix"><h2 id="fix-h">Something wrong?</h2>
<p id="fix-why" class="small muted"></p>
<textarea id="words" rows="2" aria-label="What's wrong" placeholder="Say what's wrong (optional when there are errors)"></textarea>
<div class="actions"><button id="ask" type="button">Ask an agent to fix it</button></div>
<div id="said" class="small muted" role="status"></div></section>
<section><div class="row"><h2 class="grow">Page errors <span id="nerr"></span></h2><button id="clear" type="button" class="small-btn" hidden>Clear</button></div>
<ol id="errs"></ol></section>
<section class="logs"><h2>Server log</h2><pre id="log" tabindex="0"></pre></section>
<script src="/desk/panel.js?t=TOKEN"></script></body></html>`

const deskCSS = `
.desk{display:flex;flex-direction:column;height:100vh;overflow:hidden}.desk header{position:static}
.desk header .actions button{flex:1}#ask{flex:1}
.desk #errs{max-height:32vh;overflow:auto}.desk #errs li{word-break:break-word}
.desk .logs{flex:1;min-height:120px;display:flex;flex-direction:column;border-bottom:0}.desk #log{flex:1;max-height:none;margin:0}
#nerr{color:var(--bad)}#fix p{margin:0 0 8px}`

const deskJS = `(function(){
var id=document.body.dataset.app,t=new URLSearchParams(location.search).get('t'),q='?t='+encodeURIComponent(t),$=function(i){return document.getElementById(i)},sig='';
function el(g,c,x){var e=document.createElement(g);if(c)e.className=c;if(x!=null)e.textContent=x;return e}
function ago(ms){var s=Math.max(0,Math.round((Date.now()-ms)/1000));return s<60?s+'s ago':s<3600?Math.floor(s/60)+'m ago':s<172800?Math.floor(s/3600)+'h ago':Math.floor(s/86400)+' days ago'}
function say(m){$('said').textContent=m||''}
function act(a,text){return fetch('/desk/act/'+id+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:a,text:text||''})})
.then(function(r){return r.json()}).then(function(d){if(d.error)throw new Error(d.error);tick()})}
function wire(b,a,busy){$(b).onclick=function(){var e=$(b),w=e.textContent;e.disabled=true;if(busy)e.textContent=busy;say('');act(a).catch(function(x){say(x.message)}).then(function(){e.disabled=false;e.textContent=w})}}
wire('reload','reload');wire('start','start','Starting…');wire('restart','restart','Restarting…');wire('stop','stop','Stopping…');wire('clear','clear');
$('ask').onclick=function(){$('ask').disabled=true;act('ask',$('words').value).then(function(){$('words').value='';say('Asked. The fix will land in your Inbox as a version to try.')},function(x){say(x.message)}).then(function(){$('ask').disabled=false})};
var word={up:'up',starting:'starting…',silent:'not answering',crashed:'crashed',blocked:'port taken',off:'off'},kind={error:'crash',console:'console',request:'request'};
function show(d){var a=d.app,live=a.status==='up'||a.status==='starting'||a.status==='silent';
$('name').textContent=a.name;$('dot').className='dot'+(a.status==='up'?'':' off');$('state').textContent=word[a.status]||a.status;$('state').className='pill '+(a.status==='up'?'ok':'bad');
$('sub').textContent=['localhost:'+a.port,a.branch,a.changed?a.changed+' uncommitted':'',live&&a.since?'started '+ago(a.since):''].filter(Boolean).join(' · ');$('sub').title=a.dir;
$('start').hidden=live||!a.confirmed||a.status==='blocked';$('restart').hidden=$('stop').hidden=!(live&&a.ours);
var n=d.errors.length,down=a.status==='crashed'||a.status==='silent';
$('nerr').textContent=n?'· '+n:'';$('clear').hidden=!n;
$('fix-h').textContent=down?(a.status==='crashed'?'It crashed':'It isn\'t answering'):n?'The page has errors':'Something wrong?';
$('fix-why').textContent=d.ask?(d.ask.status==='taken'?'An agent is on it: '+(d.ask.plan||'working on a fix')+'.':'Asked. '+(d.agent?'The agent working in this project hears it on its next step.':'No agent is working in this project: start one there, or run it from your Inbox.'))
:'Sends '+(down?'the crash and the end of the log':n?'these errors':'your words')+' to your agent. It builds the fix as a version for you to try.';
$('ask').disabled=!!d.ask&&!$('words').value.trim();
var s=JSON.stringify([d.errors,d.heard]);if(s!==sig){sig=s;var ol=$('errs');ol.textContent='';if(!n)ol.append(el('li','muted small',d.heard?'None since the page loaded.':'Not known: the page hasn\'t loaded, or this privvy is too old to report its errors.'));
d.errors.slice().reverse().forEach(function(e){var li=el('li');li.append(el('span','who bad',(kind[e.kind]||e.kind).toUpperCase()),el('span','',e.text));var m=[e.where,e.count>1?'×'+e.count:''].filter(Boolean).join(' · ');if(m)li.append(el('span','meta',m));ol.append(li)})}
var lg=$('log'),end=lg.scrollTop+lg.clientHeight>=lg.scrollHeight-6,x=d.log||(a.ours||a.hasLog?'Nothing in the log yet.':'localplace keeps a log for apps it starts. This one was started somewhere else.');
if(lg.textContent!==x){lg.textContent=x;if(end)lg.scrollTop=lg.scrollHeight}}
function tick(){return fetch('/desk/data/'+id+q).then(function(r){if(!r.ok)throw 0;return r.json()}).then(show).catch(function(){$('dot').className='dot off';$('state').textContent='localplace isn\'t running';$('state').className='pill bad'})}
$('words').oninput=function(){$('ask').disabled=false};tick();setInterval(tick,1200)})();`
