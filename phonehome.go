package main

// Your phone's own page: what's waiting for you and how your apps are doing.
// Pick a version or send it back, restart an app that died, or ask an agent
// to fix it, without going to the computer. Off until you turn it on in the
// Phone tab, and only for a phone that scanned its code.
//
// The link is plain HTTP on your network, so the phone only sends choices
// from a fixed list: nothing typed on it reaches an agent, and it can't
// merge, delete, stop, change a command or open anything new. Values from
// the projects' .env files are blanked in what it shows.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

const (
	phoneHomePort = 7700
	homeCookie    = "localplace_home" // its own name: never forwarded to an app (see stripCookie)
)

// phoneHomeTarget only names the saved pairing: nothing is ever forwarded.
var phoneHomeTarget = target{scheme: "home", host: "localhost", port: 0}

// The reasons a phone can give for sending a version back.
var phoneReasons = []string{
	"It doesn't do what I asked",
	"It looks wrong on a phone",
	"Something in it is broken",
	"It's more than I asked for",
}

func (c *center) startPhoneHome() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.home != nil {
		return nil
	}
	o := c.opts
	if o.listenPort != 0 {
		o.listenPort = phoneHomePort
	}
	o.serve = c.servePhoneHome
	s, err := startShare(phoneHomeTarget, o)
	if err != nil {
		return err
	}
	c.home = s
	go func() {
		<-s.done
		c.mu.Lock()
		if c.home == s {
			c.home = nil
		}
		c.mu.Unlock()
	}()
	return nil
}

func (c *center) stopPhoneHome() {
	c.mu.Lock()
	s := c.home
	c.home = nil
	c.mu.Unlock()
	if s != nil {
		s.Stop()
	}
}

func (c *center) switchPhoneHome(on bool) error {
	if on {
		if err := c.startPhoneHome(); err != nil {
			return err
		}
	} else {
		c.stopPhoneHome()
	}
	setPhoneHomeOn(on)
	return nil
}

type phoneVersion struct {
	ID      string   `json:"id"`
	Port    int      `json:"port,omitempty"` // running in an agent's session: decided there
	Project string   `json:"project"`
	Name    string   `json:"name"`
	Summary string   `json:"summary"`
	Try     string   `json:"try"`
	When    int64    `json:"when"`
	Pass    int      `json:"pass"`
	Fail    int      `json:"fail"`
	Change  string   `json:"change"`
	Shot    bool     `json:"shot"`
	Reviews []review `json:"reviews"`
}

type phoneAppInfo struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Port     int      `json:"port"`
	Status   string   `json:"status"`
	Since    int64    `json:"since"`
	Branch   string   `json:"branch"`
	Lines    []string `json:"lines"` // the end of its log, when it crashed
	Errors   int      `json:"errors"`
	Fix      string   `json:"fix"`
	Start    bool     `json:"start"`
	Restart  bool     `json:"restart"`
	CanAsk   bool     `json:"canAsk"`
	OpenPort int      `json:"openPort,omitempty"` // where this phone opens it, when it's switched on for phones
}

type phoneHomeInfo struct {
	Versions []phoneVersion `json:"versions"`
	Apps     []phoneAppInfo `json:"apps"`
	Asks     int            `json:"asks"` // open or being worked on
	Reasons  []string       `json:"reasons"`
}

// waitingVersions is the inbox: versions in running agent sessions first,
// then the ones kept after theirs ended.
func waitingVersions() []phoneVersion {
	out := []phoneVersion{}
	hasShot := func(id string) bool {
		_, err := os.Stat(versionPath(id) + ".png")
		return validVersionID(id) && err == nil
	}
	live := agents()
	for _, a := range live {
		for _, l := range a.Lanes {
			if l.Ready == nil {
				continue
			}
			id := versionID(l.Root, l.Name)
			out = append(out, phoneVersion{ID: id, Port: l.Port, Project: l.Project, Name: l.Name, Summary: l.Ready.Summary, Try: l.Ready.Try,
				When: l.Ready.When, Pass: l.Pass, Fail: l.Fail, Change: l.Change, Shot: hasShot(id), Reviews: reviewsOrNone(l.Reviews)})
		}
	}
	for _, v := range inboxSaved(live) {
		out = append(out, phoneVersion{ID: v.ID, Project: v.Project, Name: v.Name, Summary: v.Ready.Summary, Try: v.Ready.Try,
			When: v.Ready.When, Pass: v.Pass, Fail: v.Fail, Change: v.Change, Shot: hasShot(v.ID), Reviews: reviewsOrNone(v.Reviews)})
	}
	return out
}

func reviewsOrNone(r []review) []review {
	if r == nil {
		return []review{}
	}
	return r
}

func (c *center) phoneHomeInfo() phoneHomeInfo {
	out := phoneHomeInfo{Versions: waitingVersions(), Apps: []phoneAppInfo{}, Reasons: phoneReasons}
	for _, k := range allAsks() {
		if k.Status == "open" || k.Status == "taken" {
			out.Asks++
		}
	}
	links := map[int]int{}
	c.mu.Lock()
	for p, s := range c.shares {
		links[p] = s.a.port
	}
	c.mu.Unlock()
	for _, a := range listApps() {
		if a.Leftover || a.Service {
			continue
		}
		live := a.Status == "up" || a.Status == "starting" || a.Status == "silent"
		broken := a.Status == "crashed" || a.Status == "silent" || a.PageErrs > 0
		p := phoneAppInfo{ID: a.ID, Name: a.Name, Port: a.Port, Status: a.Status, Since: a.Since, Branch: a.Branch, Lines: []string{}, Errors: a.PageErrs, Fix: a.Fix,
			Start: a.Confirmed && !live && a.Status != "blocked", Restart: a.Confirmed && a.Ours && live, CanAsk: broken && a.Fix == ""}
		if a.Status == "crashed" && len(a.LastLines) > 0 {
			hide := envRedactor(a.root)
			for _, l := range a.LastLines {
				p.Lines = append(p.Lines, hide.Replace(l))
			}
		}
		if a.Status == "up" {
			p.OpenPort = links[a.Port]
		}
		out.Apps = append(out.Apps, p)
	}
	return out
}

func (c *center) servePhoneHome(w http.ResponseWriter, r *http.Request, _ *device) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	if r.Method == http.MethodPost {
		// Other pages, an app on another port here included, can't send this
		// header without a preflight, which is never allowed.
		if r.URL.Path != "/act" || r.Header.Get("X-Localplace") != "1" {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		var in struct {
			ID, Act string
			Why     int
		}
		in.Why = -1
		if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
			apiError(w, "That didn't come through. Try again.")
			return
		}
		if err := phoneHomeAct(in.ID, in.Act, in.Why); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.phoneHomeInfo())
		return
	}
	switch r.URL.Path {
	case "/":
		h.Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, phoneHomeHTML)
	case "/home.css":
		h.Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(w, phoneHomeCSS)
	case "/home.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		fmt.Fprint(w, phoneHomeJS)
	case "/state":
		writeJSON(w, c.phoneHomeInfo())
	case "/shot":
		id := r.URL.Query().Get("id")
		if !validVersionID(id) {
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(versionPath(id) + ".png")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "image/png")
		w.Write(b)
	default:
		http.NotFound(w, r)
	}
}

// phoneHomeAct does one of the few things the phone may ask for.
func phoneHomeAct(id, act string, why int) error {
	switch act {
	case "pick", "needs-work":
		reason := ""
		if act == "needs-work" {
			if why < 0 || why >= len(phoneReasons) {
				return errors.New("Choose what's wrong with it.")
			}
			reason = phoneReasons[why]
		}
		for _, v := range waitingVersions() {
			if v.ID != id {
				continue
			}
			if v.Port != 0 {
				return laneAct(v.Port, act, reason, false)
			}
			return decideSaved(id, act == "pick", reason)
		}
		return errors.New("That version isn't waiting anymore.")
	case "start", "restart", "fix":
		a := findApp(id)
		if a == nil {
			return errors.New("That app isn't on the list anymore.")
		}
		if act == "fix" {
			if brokenText(a) == "" {
				return errors.New("Nothing looks broken right now.")
			}
			return askToFix(id, "")
		}
		if !a.Confirmed || (act == "restart" && !a.Ours) {
			return errors.New("Set up how this app starts on your computer first.")
		}
		if act == "restart" {
			if err := stopApp(id); err != nil {
				return err
			}
		}
		return runApp(id, false)
	}
	return errors.New("The phone can't do that.")
}

// phoneHomeShare is the Phone tab's card for it.
func (c *center) phoneHomeShare() *shareInfo {
	c.mu.Lock()
	s := c.home
	c.mu.Unlock()
	if s == nil {
		return nil
	}
	links := s.links()
	out := &shareInfo{Target: "Your Inbox and apps", Links: links, QR: qrSVG(links[0]), AppUp: true, Limit: s.a.h.hooks.maxDevices, Notes: []string{}, Devices: []deviceInfo{}}
	for _, d := range s.a.state.devices() {
		out.Devices = append(out.Devices, deviceInfo{ID: d.ID, Name: d.Name, IP: d.IP, LastSeen: d.LastSeen.Format("Jan 2 15:04")})
	}
	return out
}

// forgetPhoneHome unpairs a phone from it.
func (c *center) forgetPhoneHome(id string) {
	c.mu.Lock()
	s := c.home
	c.mu.Unlock()
	if s != nil {
		s.a.state.forget(id)
	}
}

func setPhoneHomeOn(on bool) {
	phoneOnMu.Lock()
	defer phoneOnMu.Unlock()
	f := loadPhoneOn()
	f.Home = on
	savePhoneOn(f)
}

func phoneHomeOn() bool {
	phoneOnMu.Lock()
	defer phoneOnMu.Unlock()
	return loadPhoneOn().Home
}

func savePhoneOn(f phoneOnFile) {
	if f.Ports == nil {
		f.Ports = []int{}
	}
	b, _ := json.Marshal(f)
	os.MkdirAll(filepath.Dir(phoneOnPath()), 0o700)
	os.WriteFile(phoneOnPath(), b, 0o600)
}

const phoneHomeHTML = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover"><meta name="color-scheme" content="light dark">
<title>localplace</title><link rel="stylesheet" href="/home.css"></head>
<body><main><header><h1>localplace</h1><p id="status" class="muted" role="status">Loading…</p></header>
<p id="msg" class="msg" role="alert" hidden></p>
<section><h2>Waiting for you</h2><div id="versions"></div></section>
<section><h2>Your apps</h2><div id="apps"></div></section>
<p class="muted small">Picking a version doesn't merge it: that stays on your computer.</p></main>
<script src="/home.js"></script></body></html>`

const phoneHomeCSS = `:root{--bg:#f7f8fa;--card:#fff;--fg:#16181d;--muted:#5f6672;--line:#d5d9e0;--acc:#1f6feb;--ok:#1a7f37;--bad:#cf222e}
@media (prefers-color-scheme:dark){:root{--bg:#111214;--card:#17181b;--fg:#e6e7ea;--muted:#9aa0aa;--line:#33363d;--acc:#2f6fe0;--ok:#3fb950;--bad:#f85149}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.45 -apple-system,system-ui,Segoe UI,Roboto,sans-serif}
main{max-width:640px;margin:0 auto;padding:max(16px,env(safe-area-inset-top)) 16px 40px}
h1{font-size:22px;margin:0}h2{font-size:17px;margin:26px 0 10px}h3{font-size:16px;margin:0}p{margin:6px 0}
.muted{color:var(--muted)}.small{font-size:14px}.bad{color:var(--bad)}.ok{color:var(--ok)}
.card{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:14px;margin-bottom:12px;overflow-wrap:anywhere}
.card img{display:block;width:100%;max-height:340px;object-fit:cover;object-position:top;border:1px solid var(--line);border-radius:8px;margin:10px 0}
.row{display:flex;flex-wrap:wrap;gap:8px;margin-top:12px}.head{display:flex;justify-content:space-between;gap:10px;align-items:baseline}
button,.btn{flex:1 1 130px;min-height:46px;padding:10px 12px;border:1px solid var(--line);border-radius:10px;background:var(--card);color:var(--fg);font:inherit;font-weight:600;text-align:center;text-decoration:none}
button.main{background:var(--acc);border-color:var(--acc);color:#fff}button:disabled{opacity:.55}.why button{flex-basis:100%;text-align:left;font-weight:400}
pre{font:12.5px/1.45 ui-monospace,Menlo,monospace;white-space:pre-wrap;overflow-wrap:anywhere;background:var(--bg);border-radius:8px;padding:10px;margin:10px 0 0}
.msg{border:1px solid var(--bad);border-radius:10px;padding:10px 12px}`

const phoneHomeJS = `(function(){
var $=function(i){return document.getElementById(i)},last='',asking='',busy=false;
function el(g,c,x){var e=document.createElement(g);if(c)e.className=c;if(x!=null)e.textContent=x;return e}
function ago(ms){var s=Math.max(0,Math.round((Date.now()-ms)/1000));return s<60?'just now':s<3600?Math.floor(s/60)+' min ago':s<172800?Math.floor(s/3600)+' h ago':Math.floor(s/86400)+' days ago'}
function msg(m){$('msg').textContent=m||'';$('msg').hidden=!m}
function act(id,a,why){if(busy)return;busy=true;msg('');document.querySelectorAll('button').forEach(function(b){b.disabled=true});
var body={id:id,act:a};if(why!=null)body.why=why;
fetch('/act',{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify(body)}).then(function(r){return r.json()})
.then(function(d){if(d.error)throw new Error(d.error);asking='';last='';show(d)}).catch(function(e){msg(e.message||'Could not reach your computer.');last='';return load()}).then(function(){busy=false;document.querySelectorAll('button').forEach(function(b){b.disabled=false})})}
function btn(t,c,f){var b=el('button',c,t);b.type='button';b.onclick=f;return b}
function version(v,d){var c=el('article','card'),h=el('div','head');h.append(el('h3','',v.project+' · '+v.name),el('span','muted small',ago(v.when)));c.append(h,el('p','',v.summary));
if(v.shot){var i=el('img');i.src='/shot?id='+encodeURIComponent(v.id);i.alt='Screenshot of '+v.name;i.loading='lazy';c.append(i)}
if(v.try)c.append(el('p','small','Try: '+v.try));
var f=[];if(v.pass||v.fail)f.push(v.pass+' passed'+(v.fail?', '+v.fail+' failed':''));if(v.change)f.push(v.change);if(f.length)c.append(el('p','small '+(v.fail?'bad':'muted'),f.join(' · ')));
v.reviews.forEach(function(r){c.append(el('p','small '+(r.verdict==='good'?'ok':'bad'),(r.verdict==='good'?'Review: good. ':'Review: concern. ')+r.notes))});
var row=el('div','row');if(asking===v.id){row.classList.add('why');row.append(el('p','small','What\'s wrong with it?'));d.reasons.forEach(function(t,n){row.append(btn(t,'',function(){act(v.id,'needs-work',n)}))});row.append(btn('Never mind','',function(){asking='';last='';show(d)}))}
else row.append(btn('Pick this one','main',function(){act(v.id,'pick')}),btn('Needs work','',function(){asking=v.id;last='';show(d)}));c.append(row);return c}
var word={up:'up',starting:'starting…',silent:'not answering',crashed:'crashed',blocked:'port taken',off:'off'};
function app(a){var c=el('article','card'),h=el('div','head'),bad=['crashed','silent','blocked'].indexOf(a.status)>=0;h.append(el('h3','',a.name),el('span','small '+(bad?'bad':a.status==='up'?'ok':'muted'),word[a.status]||a.status));c.append(h);
c.append(el('p','muted small',['port '+a.port,a.branch,a.status==='up'&&a.since?'started '+ago(a.since):''].filter(Boolean).join(' · ')));
if(a.errors)c.append(el('p','small bad',a.errors+' page error'+(a.errors===1?'':'s')));if(a.lines.length)c.append(el('pre','',a.lines.join('\n')));
if(a.fix)c.append(el('p','small muted',a.fix==='taken'?'An agent is working on a fix.':'Asked an agent to fix it.'));
var row=el('div','row');if(a.canAsk)row.append(btn('Ask for a fix','main',function(){act(a.id,'fix')}));if(a.start)row.append(btn('Start','',function(){act(a.id,'start')}));if(a.restart)row.append(btn('Restart','',function(){act(a.id,'restart')}));
if(a.openPort&&/^\d+\.\d+\.\d+\.\d+$/.test(location.hostname)){var l=el('a','btn','Open');l.href=location.protocol+'//'+location.hostname+':'+a.openPort+'/';l.target='_blank';l.rel='noopener noreferrer';row.append(l)}
if(row.childNodes.length)c.append(row);return c}
function show(d){var n=d.versions.length;$('status').textContent=(n?n+' version'+(n===1?'':'s')+' to look at':'Nothing waiting')+(d.asks?' · '+d.asks+' ask'+(d.asks===1?'':'s')+' with your agents':'');
var s=JSON.stringify(d)+Math.floor(Date.now()/60000);if(s===last)return;last=s;
$('versions').replaceChildren.apply($('versions'),n?d.versions.map(function(v){return version(v,d)}):[el('p','muted','When an agent finishes a version, it shows up here.')]);
$('apps').replaceChildren.apply($('apps'),d.apps.length?d.apps.map(app):[el('p','muted','No apps on the list yet.')])}
function load(){return fetch('/state').then(function(r){if(r.status===401)throw new Error('This phone isn\'t paired anymore. Scan the code in the Phone tab on your computer.');if(!r.ok)throw new Error('');return r.json()}).then(show,function(e){$('status').textContent=(e.message&&!/fetch|load|network/i.test(e.message))?e.message:'Can\'t reach your computer. Is it awake and on this Wi-Fi?'})}
load();setInterval(function(){if(!busy&&!document.hidden)load()},4000);document.addEventListener('visibilitychange',function(){if(!document.hidden&&!busy)load()})})();`
