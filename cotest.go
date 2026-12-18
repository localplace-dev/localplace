package main

// Co-testing: people the host lets in (by pairing with a lane's QR code) open
// /__localplace/test on that lane's address, see how the lane is doing, and
// leave notes and votes. Their words land in the lane's test record and reach
// the agent labelled as feedback, apart from the host's. They see the app and
// the test results, never server output, diffs, paths or commands' output,
// and they can't run anything. All of it is memory only.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTesterName = 40
	maxNote       = 1000
	actsPerMinute = 10
)

// teamInvite is filled in by Pro (Company): it opens the lane on the team
// relay and returns a link for people off your network. teamStop closes it.
var (
	teamInvite func(l *lane) (string, error)
	teamStop   func(l *lane)
	// memberInvite opens the lane end to end to people on your Company plan
	// (they run `localplace join <code>`); memberStop closes it.
	memberInvite func(l *lane) (string, error)
	memberStop   func(l *lane)
)

// relayHeader marks requests that came through the team relay (set by Pro's
// relay client, stripped from anything a browser sends).
const relayHeader = "X-Localplace-Relay"

// tester is one co-tester (a paired device) in one lane.
type tester struct {
	Name string
	Kind string // what the device is: "iPhone", "Mac"
	Seen time.Time
	acts []time.Time
}

// person returns the device's tester entry, making one on first visit.
func (l *lane) person(d *device) *tester {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.people == nil {
		l.people = map[string]*tester{}
	}
	p := l.people[d.ID]
	if p == nil {
		p = &tester{Kind: d.Name}
		l.people[d.ID] = p
	}
	p.Seen = time.Now()
	return p
}

// label is how a co-tester shows up: "Alex (iPhone)", or just "iPhone".
func (p *tester) label() string {
	if p.Name == "" {
		return p.Kind
	}
	return p.Name + " (" + p.Kind + ")"
}

// allow is the rate limit: actsPerMinute per device. l.mu must not be held.
func (l *lane) allow(p *tester) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	kept := p.acts[:0]
	for _, t := range p.acts {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	p.acts = kept
	if len(p.acts) >= actsPerMinute {
		return false
	}
	p.acts = append(p.acts, now)
	return true
}

type presence struct {
	Name string `json:"name"`
	When int64  `json:"when"` // unix ms, last seen
}

// testers lists who's in the lane, most recent first.
func (l *lane) testers() []presence {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []presence{}
	for _, p := range l.people {
		out = append(out, presence{Name: p.label(), When: p.Seen.UnixMilli()})
	}
	for i := 1; i < len(out); i++ { // tiny list: insertion sort by recency
		for j := i; j > 0 && out[j].When > out[j-1].When; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func cleanText(s string, max int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

// serveCotest answers everything under /__localplace/test for a paired device.
func (b *lab) serveCotest(w http.ResponseWriter, r *http.Request, l *lane, d *device) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	p := l.person(d)
	rest := strings.TrimPrefix(r.URL.Path, cotestPath)
	switch {
	case rest == "" || rest == "/":
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		fmt.Fprintf(w, cotestHTML, l.Name)
	case rest == "/app.js":
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		fmt.Fprint(w, cotestJS)
	case rest == "/app.css":
		h.Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(w, cotestCSS+cotestSpaceCSS)
	case rest == "/data":
		b.cotestData(w, l, p, r.Header.Get(relayHeader) == "1")
	case strings.HasPrefix(rest, "/shot/"):
		n, err := strconv.Atoi(strings.TrimPrefix(rest, "/shot/"))
		png := l.shot(n)
		if err != nil || png == nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", "image/png")
		w.Write(png)
	case rest == "/act":
		b.cotestAct(w, r, l, d, p)
	default:
		http.NotFound(w, r)
	}
}

// cotestData is what a co-tester sees: no server output, diffs, paths or
// commands' output.
func (b *lab) cotestData(w http.ResponseWriter, l *lane, p *tester, relayed bool) {
	rec := l.record()
	pass, fail := 0, 0
	for _, it := range latest(rec) {
		if it.OK {
			pass++
		} else {
			fail++
		}
	}
	if len(rec) > 50 {
		rec = rec[len(rec)-50:]
	}
	items := []map[string]any{}
	myVote := ""
	l.mu.Lock()
	for _, it := range l.rec {
		if it.Kind == "vote" && l.people[it.Device] == p {
			myVote = it.What
		}
	}
	l.mu.Unlock()
	for i := len(rec) - 1; i >= 0; i-- {
		it := rec[i]
		e := map[string]any{"n": it.N, "kind": it.Kind, "what": it.What, "ok": it.OK, "when": it.When.UnixMilli(), "shot": it.Shot}
		switch it.Kind {
		case "run":
			// The command and its output can hold anything (API_KEY=… npm test):
			// host only. Co-testers see that a test ran and how it went.
			e["what"], e["detail"] = "a test", ""
		case "commit":
			continue
		default:
			e["detail"] = it.Detail
		}
		switch {
		case it.By == "you":
			e["by"] = "host"
		case it.By == "agent":
			e["by"] = "agent"
		case it.By != "":
			e["by"] = it.By
		}
		items = append(items, e)
	}
	if r := b.redactor(); r != nil { // co-testers never see secrets either
		for _, e := range items {
			for _, k := range []string{"what", "detail"} {
				if v, ok := e[k].(string); ok {
					e[k] = r.Replace(v)
				}
			}
		}
	}
	picked, needs := l.tally()
	out := map[string]any{
		"lane": l.Name, "running": l.running(), "pass": pass, "fail": fail,
		"host": l.verdict(), "picked": picked, "needsWork": needs,
		"me":     map[string]string{"name": p.Name, "kind": p.Kind, "vote": myVote},
		"record": items, "relayed": relayed,
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (b *lab) cotestAct(w http.ResponseWriter, r *http.Request, l *lane, d *device, p *tester) {
	// Forged posts from other sites: they can't set this header without a
	// CORS preflight (never allowed), and their Origin won't be this address.
	if r.Method != http.MethodPost || r.Header.Get("X-Localplace") != "1" ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host && o != "https://"+r.Host {
		http.Error(w, "not allowed", http.StatusForbidden)
		return
	}
	var a struct{ Action, Text string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<10)).Decode(&a); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !l.allow(p) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}
	switch a.Action {
	case "name":
		name := cleanText(a.Text, maxTesterName)
		l.mu.Lock()
		p.Name = name
		l.mu.Unlock()
	case "note":
		text := cleanText(a.Text, maxNote)
		if text == "" {
			http.Error(w, "empty note", http.StatusBadRequest)
			return
		}
		l.add(iteration{Kind: "note", What: text, OK: true, By: p.label(), Device: d.ID})
		b.tellTeam(fmt.Sprintf("%s on lane %s: %q", p.label(), l.Name, text))
		fmt.Printf("  %s  %s left a note on lane %s\n", time.Now().Format("15:04:05"), p.label(), l.Name)
	case "pick", "needs-work":
		v := "picked"
		if a.Action == "needs-work" {
			v = "needs work"
		}
		l.add(iteration{Kind: "vote", What: v, OK: v == "picked", By: p.label(), Device: d.ID})
		b.tellTeam(fmt.Sprintf("%s voted %q on lane %s", p.label(), v, l.Name))
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{"ok":true}`)
}

// The co-test page, for phones first. Built with textContent only.
const cotestHTML = `<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<title>Testing %[1]s</title><link rel="stylesheet" href="/__localplace/test/app.css"></head>
<body><main>
<header><p class="eyebrow">Testing with localplace</p><h1>%[1]s</h1><p id="status" class="muted"></p>
<p id="relay" class="small note" hidden>You're connected through localplace's relay: encrypted on the way, but not end-to-end. The relay keeps nothing.</p>
<a class="btn" href="/" target="_blank" rel="noopener">Open the app</a></header>
<section id="who"><label for="name">Your name, so the team knows who said what</label>
<div class="row"><input id="name" maxlength="40" autocomplete="nickname" placeholder="Alex"><button id="save" type="button">Save</button></div></section>
<section><label for="note">Tell the agent what you found</label>
<textarea id="note" rows="3" maxlength="1000" placeholder="The + buttons are hard to hit on my phone"></textarea>
<div class="row"><button id="send" class="primary" type="button">Send note</button></div>
<p class="muted small">Your vote on this version</p>
<div class="row"><button id="pick" type="button">Looks good</button><button id="nope" type="button">Needs work</button></div>
<p id="said" class="small" role="status"></p></section>
<section><h2>What's been tested</h2><ol id="rec"></ol></section>
<p class="muted small foot">Only people paired with this lane can open this page. Nothing here is saved; it's gone when the lane stops.</p>
</main><script src="/__localplace/test/app.js"></script></body></html>`

const cotestCSS = `:root{--bg:#f7f8fa;--card:#fff;--fg:#16181d;--muted:#5f6672;--line:#e2e5ea;--acc:#1f6feb;--ok:#1a7f37;--bad:#cf222e;--host:#8250df}
@media (prefers-color-scheme:dark){:root{--bg:#111214;--card:#17181b;--fg:#e6e7ea;--muted:#9aa0aa;--line:#26282d;--acc:#4c8dff;--ok:#3fb950;--bad:#f85149;--host:#c792ff}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.5 -apple-system,system-ui,Segoe UI,Roboto,sans-serif}
main{max-width:560px;margin:0 auto;padding:16px}
header,section{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:16px;margin:0 0 12px}
.eyebrow{margin:0;color:var(--acc);font:600 12px ui-monospace,Menlo,monospace}
h1{margin:2px 0 4px;font:700 24px ui-monospace,Menlo,monospace}h2{font-size:15px;margin:0 0 8px}
label{display:block;font-weight:600;font-size:14px;margin-bottom:8px}
.row{display:flex;gap:8px;margin-top:8px}.row>*{flex:1}
input,textarea{width:100%;font:16px inherit;font-family:inherit;color:var(--fg);background:var(--bg);border:1px solid var(--line);border-radius:10px;padding:10px 12px}
textarea{resize:vertical}
button,.btn{display:inline-flex;align-items:center;justify-content:center;min-height:44px;font:600 15px inherit;font-family:inherit;border-radius:10px;border:1px solid var(--line);background:var(--card);color:var(--fg);cursor:pointer;padding:0 14px;text-decoration:none}
.btn{margin-top:10px}.primary{background:var(--acc);border-color:var(--acc);color:#fff}
#pick.on{border-color:var(--ok);color:var(--ok)}#nope.on{border-color:var(--bad);color:var(--bad)}
input:focus,textarea:focus,button:focus-visible,.btn:focus-visible{outline:2px solid var(--acc);outline-offset:1px}
ol{list-style:none;margin:0;padding:0}li{padding:10px 0;border-top:1px solid var(--line);font-size:15px}li:first-child{border-top:0}
.who{font-size:12px;font-weight:700;margin-right:6px}.who.host{color:var(--host)}.who.agent{color:var(--acc)}.who.team{color:var(--muted)}
.ok{color:var(--ok)}.bad{color:var(--bad)}.mark{font-weight:700;margin-right:4px}
.meta{display:block;color:var(--muted);font-size:13px;margin-top:2px;word-break:break-word}.meta a{color:var(--acc);cursor:pointer}
li img{display:block;width:100%;margin-top:8px;border-radius:8px;border:1px solid var(--line)}
.note{border:1px solid var(--line);border-radius:10px;padding:8px 10px;margin:8px 0 0}.muted{color:var(--muted)}.small{font-size:13px}.foot{text-align:center;margin:14px 0}#said{min-height:18px;margin:8px 0 0}`

const cotestJS = `(function(){
var $=function(i){return document.getElementById(i)},base='/__localplace/test',lastRec='',shown={},nameSet=false;
function el(t,c,x){var e=document.createElement(t);if(c)e.className=c;if(x!=null)e.textContent=x;return e}
function ago(ms){var s=Math.max(0,Math.round((Date.now()-ms)/1000));return s<60?s+'s ago':s<3600?Math.floor(s/60)+'m ago':Math.floor(s/3600)+'h ago'}
function say(m,bad){$('said').textContent=m;$('said').className='small'+(bad?' bad':'')}
function act(action,text){return fetch(base+'/act',{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:action,text:text||''})})
.then(function(r){if(r.status===429)throw 'Too many at once. Wait a minute.';if(!r.ok)throw 'Couldn\'t send. The lane may have stopped.';tick()})}
$('save').onclick=function(){var v=$('name').value.trim();if(!v){say('Type your name first.',1);$('name').focus();return}act('name',v).then(function(){say('Thanks, '+v+'.')},function(e){say(e,1)})};
$('send').onclick=function(){var v=$('note').value.trim();if(!v){say('Write what you found first.',1);$('note').focus();return}
act('note',v).then(function(){$('note').value='';say('Sent. The agent sees it on its next step.')},function(e){say(e,1)})};
$('pick').onclick=function(){act('pick').then(function(){say('Voted: looks good.')},function(e){say(e,1)})};
$('nope').onclick=function(){act('needs-work').then(function(){say('Voted: needs work. A note saying why helps.');$('note').focus()},function(e){say(e,1)})};
$('note').addEventListener('input',function(){say('')});$('name').addEventListener('input',function(){say('')});
function rec(d){var sig=JSON.stringify(d.record);if(sig===lastRec){document.querySelectorAll('.ago').forEach(function(e){e.textContent=ago(+e.dataset.when)});return}
lastRec=sig;var ol=$('rec');ol.textContent='';if(!d.record.length){ol.append(el('li','muted','Nothing tested yet.'));return}
d.record.forEach(function(it){var li=el('li');
if(it.kind==='note'||it.kind==='vote'||it.kind==='verdict'){var who=it.by==='host'?'HOST':it.by==='agent'?'AGENT':it.by;li.append(el('span','who '+(it.by==='host'?'host':it.by==='agent'?'agent':'team'),who));
li.append(el('span',it.kind==='note'?'':(it.ok?'ok':'bad'),it.kind==='note'?it.what:(it.kind==='verdict'?'Host '+(it.what==='picked'?'picked this version':'marked: needs work'):'voted: '+(it.what==='picked'?'looks good':'needs work'))))}
else{li.append(el('span','mark '+(it.ok?'ok':'bad'),it.ok?'✓':'✗'),el('span','',it.kind==='run'?'test run':it.kind+' '+it.what))}
var m=el('span','meta');if(it.detail)m.append(it.detail+' · ');var a=el('span','ago',ago(it.when));a.dataset.when=it.when;m.append(a);
if(it.shot){m.append(' · ');var s=el('a','',shown[it.n]?'hide screenshot':'see screenshot');s.onclick=function(){shown[it.n]=!shown[it.n];lastRec='';tick()};m.append(s)}
li.append(m);if(it.shot&&shown[it.n]){var img=el('img');img.alt='The page as the agent checked it';img.src=base+'/shot/'+it.n;li.append(img)}ol.append(li)})}
function show(d){var bits=[];bits.push(d.pass+d.fail?(d.fail?d.fail+' failing':d.pass+' passing'):'not tested yet');
if(d.host)bits.push('host: '+(d.host==='picked'?'picked':'needs work'));if(d.picked+d.needsWork)bits.push(d.picked+' looks good · '+d.needsWork+' needs work');
$('status').textContent=bits.join(' · ');$('relay').hidden=!d.relayed;
if(!nameSet){nameSet=true;if(d.me.name)$('name').value=d.me.name;$('name').placeholder=d.me.kind?'Alex (your '+d.me.kind+')':'Alex'}
$('pick').className=d.me.vote==='picked'?'on':'';$('nope').className=d.me.vote==='needs work'?'on':'';rec(d)}
function tick(){fetch(base+'/data').then(function(r){if(!r.ok)throw 0;return r.json()}).then(show).catch(function(){$('status').textContent='This lane has stopped.'})}
tick();setInterval(tick,2000)})();`
