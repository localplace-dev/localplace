package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// Know it works before you merge: the "All lanes" tab in privvy puts every
// lane side by side (tests, page checks, notes, votes, changes) and lets the
// person merge the one they pick, or open a pull request for it. Merging is
// the person's decision: there is no agent tool for it.

// compareTab is the workspace tab name; lane names can't contain spaces,
// so it never collides with a lane.
const compareTab = "All lanes"

// mergeState is what the merge side needs to know about one lane.
type mergeState struct {
	Lane     string `json:"lane"`
	Branch   string `json:"branch"`
	Target   string `json:"target"`
	Ahead    int    `json:"ahead"`
	CanMerge bool   `json:"canMerge"`
	CanPR    bool   `json:"canPR"`
	Why      string `json:"why"`
	Merged   string `json:"merged"` // what happened, once merged or a PR is open
}

// mergeCheck says whether a lane's branch can be merged into the branch the
// main checkout is on, and if not, why (in words for the person).
func (l *lane) mergeCheck() mergeState {
	st := mergeState{Lane: l.Name, Branch: l.Branch}
	l.mu.Lock()
	st.Merged = l.merged
	l.mu.Unlock()
	if l.Branch == "" || l.worktree == "" || l.repo == "" {
		st.Why = "This lane isn't on a branch of its own, so there's nothing to merge. Start it with a branch."
		return st
	}
	target, err := git(l.repo, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil || target == "" {
		st.Why = "Your main checkout isn't on a branch (detached HEAD). Check out the branch to merge into."
		return st
	}
	st.Target = target
	if target == l.Branch {
		st.Why = "Your main checkout is on this lane's own branch."
		return st
	}
	if n, err := git(l.repo, "rev-list", "--count", target+".."+l.Branch); err == nil {
		fmt.Sscan(n, &st.Ahead)
	}
	_, ghErr := exec.LookPath("gh")
	_, remoteErr := git(l.repo, "remote", "get-url", "origin")
	switch {
	case l.dirty():
		st.Why = "It has changes that aren't committed yet. Ask the agent to commit them (lane_commit) first."
	case st.Ahead == 0:
		st.Why = "Nothing to merge yet: the branch has no commits that " + target + " doesn't have."
	default:
		st.CanPR = ghErr == nil && remoteErr == nil
		if files := mergeConflicts(l.repo, target, l.Branch); files != "" {
			st.Why = "It conflicts with " + target + " in " + files + ". Ask the agent to bring the lane up to date with " + target + " first."
		} else if out, _ := git(l.repo, "status", "--porcelain", "--untracked-files=no"); out != "" {
			st.Why = "Your main checkout has changes that aren't committed. Commit or stash them to merge here."
		} else {
			st.CanMerge = true
		}
	}
	return st
}

// mergeConflicts tries the merge without touching anything (git 2.38+) and
// returns the files that would conflict. Older git: "" (the real merge
// still stops safely on conflicts).
func mergeConflicts(repo, target, branch string) string {
	out, err := runQuiet(repo, 20*time.Second, "git", "merge-tree", "--write-tree", "--name-only", target, branch)
	if err == nil {
		return ""
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		return ""
	}
	lines := strings.Split(out, "\n")
	var files []string
	for _, ln := range lines[1:] { // first line is the tree
		if strings.TrimSpace(ln) == "" {
			break
		}
		files = append(files, strings.TrimSpace(ln))
	}
	return strings.Join(files, ", ")
}

// mergeMessage is the merge commit (or pull request) text: what was tested.
func (l *lane) mergeMessage() (title, body string) {
	title = fmt.Sprintf("Merge lane %s (%s)", l.Name, l.Branch)
	body = "Picked and merged in the privvy workspace.\n"
	if s := l.checksMessage(); s != "" {
		body += "\n" + s
	}
	if s := l.commitSummary(); s != "" {
		body += "\n" + s
	}
	if p, n := l.tally(); p+n > 0 {
		body += fmt.Sprintf("\nTesters: %s\n", tallyText(p, n))
	}
	return title, body
}

// merge merges the lane's branch into the main checkout's branch (no
// fast-forward, so the merge is visible). On conflicts nothing changes.
func (b *lab) merge(l *lane) (string, error) {
	st := l.mergeCheck()
	if !st.CanMerge {
		return "", fmt.Errorf("%s", st.Why)
	}
	title, body := l.mergeMessage()
	if r := b.redactor(); r != nil {
		body = r.Replace(body)
	}
	if _, err := git(l.repo, "merge", "--no-ff", "-m", title, "-m", body, l.Branch); err != nil {
		conflicts, _ := git(l.repo, "diff", "--name-only", "--diff-filter=U")
		if _, e := git(l.repo, "rev-parse", "-q", "--verify", "MERGE_HEAD"); e == nil {
			git(l.repo, "merge", "--abort")
		}
		if conflicts != "" {
			return "", fmt.Errorf("it conflicts with %s in: %s. Nothing was changed. Ask the agent to bring the lane up to date with %s, then try again", st.Target, strings.ReplaceAll(conflicts, "\n", ", "), st.Target)
		}
		return "", fmt.Errorf("git couldn't merge it: %v. Nothing was changed", err)
	}
	sha, _ := git(l.repo, "rev-parse", "--short", "HEAD")
	done := fmt.Sprintf("merged into %s (%s)", st.Target, sha)
	l.mu.Lock()
	l.merged = done
	l.mu.Unlock()
	l.add(iteration{Kind: "merge", What: done, OK: true, By: "you"})
	b.tell(fmt.Sprintf("merged lane %s (branch %s) into %s as %s. The other lanes are still running: stop them when you're done with them", l.Name, l.Branch, st.Target, sha))
	return done, nil
}

// pullRequest pushes the lane's branch and opens a pull request with the
// person's own git and gh. Nothing is merged on this computer.
func (b *lab) pullRequest(l *lane) (string, error) {
	st := l.mergeCheck()
	if !st.CanPR {
		if st.Why != "" {
			return "", fmt.Errorf("%s", st.Why)
		}
		return "", fmt.Errorf("opening a pull request needs the GitHub CLI (gh) and a remote called origin")
	}
	title, body := l.mergeMessage()
	title = fmt.Sprintf("%s (tested in localplace)", l.Branch)
	body = strings.Replace(body, "Picked and merged in the privvy workspace.", "Picked in the privvy workspace.", 1)
	if r := b.redactor(); r != nil {
		body = r.Replace(body)
	}
	if out, err := runQuiet(l.repo, 2*time.Minute, "git", "push", "-u", "origin", l.Branch); err != nil {
		return "", fmt.Errorf("pushing %s failed: %s", l.Branch, lastLine(out, err))
	}
	out, err := runQuiet(l.repo, 2*time.Minute, "gh", "pr", "create", "--base", st.Target, "--head", l.Branch, "--title", title, "--body", body)
	if err != nil {
		return "", fmt.Errorf("gh couldn't open the pull request: %s", lastLine(out, err))
	}
	url := lastLine(out, nil)
	done := "pull request opened: " + url
	if run := l.currentRun(); run != nil {
		if err := postStatus(l.repo, run); err != nil {
			done += " (" + err.Error() + ")"
		} else {
			done += " with local checks as " + checksContext
		}
	}
	l.mu.Lock()
	l.merged = done
	l.mu.Unlock()
	l.add(iteration{Kind: "merge", What: done, OK: true, By: "you"})
	b.tell(fmt.Sprintf("opened a pull request for lane %s (branch %s) into %s: %s", l.Name, l.Branch, st.Target, url))
	return done, nil
}

// runQuiet runs a command that must never wait for a password prompt.
func runQuiet(dir string, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	c.Stdin = nil
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func lastLine(out string, err error) string {
	out = strings.TrimSpace(out)
	if i := strings.LastIndex(out, "\n"); i >= 0 {
		out = out[i+1:]
	}
	if out == "" && err != nil {
		return err.Error()
	}
	return out
}

// compareLane is one column of the comparison.
type compareLane struct {
	mergeState
	Running bool            `json:"running"`
	Change  string          `json:"change"`
	Pass    int             `json:"pass"`
	Fail    int             `json:"fail"`
	Verdict string          `json:"verdict"`
	Tally   string          `json:"tally"`
	Notes   []string        `json:"notes"` // newest last, who: text
	Tests   map[string]cell `json:"tests"`
	Shot    int             `json:"shot"` // latest screenshot step, 0 if none
	Port    int             `json:"port"`
	Checks  checksState     `json:"checks"`
}

type cell struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	When   int64  `json:"when"`
}

func (w *workspace) compareData(rw http.ResponseWriter) {
	lanes := []compareLane{}
	rows := []string{}
	seen := map[string]bool{}
	for _, l := range w.lab.laneList() {
		rec := l.record()
		c := compareLane{mergeState: l.mergeCheck(), Running: l.running(), Change: l.diffSize(), Verdict: l.verdict(),
			Tally: tallyText(l.tally()), Tests: map[string]cell{}, Notes: []string{}, Port: l.Port, Checks: l.checksState()}
		for _, it := range latest(rec) {
			k := it.Kind + " " + it.What
			c.Tests[k] = cell{OK: it.OK, Detail: clip(it.Detail, 200), When: it.When.UnixMilli()}
			if it.OK {
				c.Pass++
			} else {
				c.Fail++
			}
			if !seen[k] {
				seen[k] = true
				rows = append(rows, k)
			}
		}
		for _, it := range rec {
			switch {
			case it.Kind == "note":
				who := "agent"
				if it.Device != "" {
					who = it.By
				} else if it.By == "you" {
					who = "you"
				}
				c.Notes = append(c.Notes, who+": "+clip(it.What, 240))
			case it.Shot:
				c.Shot = it.N
			}
		}
		if len(c.Notes) > 4 {
			c.Notes = c.Notes[len(c.Notes)-4:]
		}
		lanes = append(lanes, c)
	}
	sort.Strings(rows)
	out := map[string]any{"lanes": lanes, "rows": rows}
	if r := w.lab.redactor(); r != nil { // test names can hold commands
		b, _ := json.Marshal(out)
		rw.Header().Set("Content-Type", "application/json")
		io.WriteString(rw, r.Replace(string(b)))
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	json.NewEncoder(rw).Encode(out)
}

// compareAct is the merge side's buttons: merge, or open a pull request.
func (w *workspace) compareAct(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.Header.Get("X-Localplace") != "1" {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	var a struct{ Action, Lane string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&a); err != nil {
		http.Error(rw, "bad request", http.StatusBadRequest)
		return
	}
	l := w.lab.lane(a.Lane)
	if l == nil {
		http.Error(rw, "That lane has stopped.", http.StatusNotFound)
		return
	}
	var done string
	var err error
	switch a.Action {
	case "merge":
		done, err = w.lab.merge(l)
	case "pr":
		done, err = w.lab.pullRequest(l)
	case "checks":
		if st := l.checksState(); st.Running {
			err = fmt.Errorf("they're already running")
		} else if _, e := readChecks(l.checkDir()); e != nil {
			err = e
		} else if !st.Has {
			err = fmt.Errorf("this lane has no %s file. Run \"localplace checks init\" in your project, or ask the agent to suggest one", checksFile)
		} else {
			go func() {
				if run, err := l.runChecks(); err == nil {
					w.lab.tellEvent(fmt.Sprintf("the user ran lane %s's checks: %s", l.Name, run.summary()))
				}
			}()
			done = "checks started on " + l.Name
		}
	default:
		http.Error(rw, "unknown action", http.StatusBadRequest)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	if err != nil {
		rw.WriteHeader(http.StatusConflict)
		json.NewEncoder(rw).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(rw).Encode(map[string]string{"done": done})
}

// serveCompare answers /ws/compare...: the table, the merge side, their data.
func (w *workspace) serveCompare(rw http.ResponseWriter, r *http.Request, p string) {
	page := func(html string) {
		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'")
		io.WriteString(rw, themedHTML(strings.ReplaceAll(html, "TOKEN", w.token)))
	}
	switch p {
	case "/ws/compare":
		page(compareHTML)
	case "/ws/compare/merge":
		page(mergeHTML)
	case "/ws/compare/data":
		w.compareData(rw)
	case "/ws/compare/act":
		w.compareAct(rw, r)
	case "/ws/compare.js":
		rw.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(rw, compareJS)
	case "/ws/compare.css":
		rw.Header().Set("Content-Type", "text/css; charset=utf-8")
		io.WriteString(rw, panelCSS+compareCSS+panelSpaceCSS+panelClassicCSS)
	default:
		http.NotFound(rw, r)
	}
}

func (w *workspace) compareTabEntry() wsTab {
	addr := w.ln.Addr().String()
	return wsTab{Name: compareTab, Running: true,
		URL:   fmt.Sprintf("http://%s/ws/compare?t=%s", addr, w.token),
		Panel: fmt.Sprintf("http://%s/ws/compare/merge?t=%s", addr, w.token),
		Path:  "Every lane side by side. Merge the one you pick."}
}

const compareHTML = `<!doctype html><html><head><meta charset="utf-8"><title>All lanes</title>
<link rel="stylesheet" href="/ws/compare.css?t=TOKEN"></head>
<body class="cmp" data-view="table">
<header><div class="row"><b>All lanes</b><span id="count" class="muted small"></span></div>
<div class="muted small">Passing tests only mean nothing broke. Compare how each version actually does, then merge the best one.</div></header>
<main><div class="scroll"><table id="t"></table></div><p id="empty" class="muted" hidden>No lanes yet. Ask your agent to start some (lane_start), each on its own branch.</p></main>
<script src="/ws/compare.js?t=TOKEN"></script></body></html>`

const mergeHTML = `<!doctype html><html><head><meta charset="utf-8"><title>Merge</title>
<link rel="stylesheet" href="/ws/compare.css?t=TOKEN"></head>
<body class="cmp" data-view="merge">
<header><div class="row"><b>Merge</b></div><div id="into" class="muted small"></div></header>
<section><p class="small muted">You decide what gets merged. The agent can't merge: it hears what you chose on its next step.</p><div id="cards"></div><div id="said" class="small" role="status"></div></section>
<p class="foot muted small">Merges here use your own git. A pull request uses your own gh and remote.</p>
<script src="/ws/compare.js?t=TOKEN"></script></body></html>`

const compareCSS = `
.cmp main{padding:12px 14px}.scroll{overflow:auto}
table{border-collapse:collapse;min-width:100%;font-size:12.5px}
th,td{border:1px solid var(--line);padding:7px 9px;text-align:left;vertical-align:top}
th{position:sticky;top:0;background:var(--card);font:600 12.5px ui-monospace,Menlo,Consolas,monospace}
td.k{color:var(--muted);white-space:nowrap;font-size:12px;max-width:260px;overflow:hidden;text-overflow:ellipsis}
td.sec{background:var(--card);font-size:11px;letter-spacing:.08em;text-transform:uppercase;color:var(--acc);font-weight:600}
.c-ok{color:var(--ok);font-weight:700}.c-bad{color:var(--bad);font-weight:700}.c-none{color:var(--muted)}
td small{display:block;color:var(--muted);font-size:11px;margin-top:2px;word-break:break-word}
td img{display:block;width:220px;max-width:100%;border-radius:6px;border:1px solid var(--line)}
ul.notes{margin:0;padding-left:14px}ul.notes li{margin:2px 0}
.card{border:1px solid var(--line);border-radius:10px;padding:10px;margin:10px 0;background:var(--card)}
.card .row b{font-size:13px}.card p{margin:6px 0 0}
.card .actions button{flex:1}.go{background:var(--acc);border-color:var(--acc);color:#0b0f17}
.confirm{background:var(--ok);border-color:var(--ok);color:#0b0f17}
.done{color:var(--ok);font-weight:600}.err{color:var(--bad)}
@media (prefers-color-scheme:light){.go,.confirm{color:#fff}}`

const compareJS = `(function(){
var t=new URLSearchParams(location.search).get('t'),q='?t='+encodeURIComponent(t),view=document.body.dataset.view,$=function(i){return document.getElementById(i)};
var last='',armed='',busy=false;
function el(tag,cls,text){var e=document.createElement(tag);if(cls)e.className=cls;if(text!=null)e.textContent=text;return e}
function ago(ms){var s=Math.max(0,Math.round((Date.now()-ms)/1000));return s<60?s+'s ago':s<3600?Math.floor(s/60)+'m ago':Math.floor(s/3600)+'h ago'}
function table(d){var tb=$('t');tb.textContent='';$('empty').hidden=d.lanes.length>0;$('count').textContent=d.lanes.length?d.lanes.length+(d.lanes.length===1?' lane':' lanes'):'';
if(!d.lanes.length)return;
var hr=el('tr');hr.append(el('th','',''));d.lanes.forEach(function(l){hr.append(el('th','',l.lane))});tb.append(hr);
function sec(name){var tr=el('tr');var td=el('td','sec',name);td.colSpan=d.lanes.length+1;tr.append(td);tb.append(tr)}
function row(k,f){var tr=el('tr');tr.append(el('td','k',k));d.lanes.forEach(function(l){var td=el('td');f(td,l);tr.append(td)});tb.append(tr)}
sec('Where it stands');
row('branch',function(td,l){td.textContent=l.branch||'(no branch)';if(!l.running)td.append(el('small','','stopped'))});
row('tests',function(td,l){if(l.pass+l.fail===0){td.append(el('span','c-none','not tested'))}else if(l.fail){td.append(el('span','c-bad',l.fail+' failing'));td.append(el('small','',l.pass+' passing'))}else{td.append(el('span','c-ok',l.pass+' passing'))}});
row('local checks',function(td,l){var c=l.checks;if(!c.has&&c.summary==='not run'){td.append(el('span','c-none','no checks file'));return}td.append(el('span',c.running?'c-none':c.passed?'c-ok':c.current?'c-bad':'c-none',c.running?'running…':c.passed?'passed':c.current?'failing':'not run on this code'));td.append(el('small','',c.summary+(c.sha?' · '+c.sha:'')))});
row('changes',function(td,l){td.textContent=l.change||'—';if(l.ahead)td.append(el('small','',l.ahead+(l.ahead===1?' commit':' commits')+' ahead of '+(l.target||'base')))});
row('your call',function(td,l){if(l.verdict)td.append(el('span',l.verdict==='picked'?'c-ok':'c-bad',l.verdict==='picked'?'picked':'needs work'));else td.append(el('span','c-none','—'));if(l.tally)td.append(el('small','',l.tally));if(l.merged)td.append(el('small','done',l.merged))});
if(d.rows.length){sec('Every test, side by side');d.rows.forEach(function(k){row(k,function(td,l){var c=l.tests[k];if(!c){td.append(el('span','c-none','—'));return}td.append(el('span',c.ok?'c-ok':'c-bad',c.ok?'✓':'✗'));var s=el('small','',(c.detail?c.detail+' · ':'')+ago(c.when));td.append(s)})})}
sec('What people said');
row('notes',function(td,l){if(!l.notes.length){td.append(el('span','c-none','—'));return}var ul=el('ul','notes');l.notes.forEach(function(n){ul.append(el('li','',n))});td.append(ul)});
row('last look',function(td,l){if(!l.shot){td.append(el('span','c-none','no screenshot yet'));return}var i=el('img');i.alt='Latest screenshot of '+l.lane;i.src='/ws/panel/'+encodeURIComponent(l.lane)+'/shot/'+l.shot+q;td.append(i)})}
function cards(d){var box=$('cards');box.textContent='';var tg=d.lanes.map(function(l){return l.target}).filter(Boolean);$('into').textContent=tg.length?'Into '+tg[0]+', the branch your main checkout is on':'';
if(!d.lanes.length){box.append(el('p','muted small','No lanes yet.'));return}
if(/^Running .*checks/.test($('said').textContent)&&!d.lanes.some(function(l){return l.checks.running}))$('said').textContent='';
d.lanes.forEach(function(l){var c=el('div','card');var h=el('div','row');h.append(el('b','',l.lane));
var st=el('span','pill '+(l.fail?'bad':l.pass?'ok':''),l.pass+l.fail===0?'not tested':l.fail?l.fail+' failing':l.pass+' passing');h.append(st);c.append(h);
c.append(el('p','small muted',(l.branch||'no branch')+(l.change?' · '+l.change:'')));
if(l.checks.has||l.checks.summary!=='not run'){var cl=el('p','small '+(l.checks.passed?'done':l.checks.current&&!l.checks.running?'err':'muted'),'Local checks: '+l.checks.summary+(l.checks.sha?' on '+l.checks.sha:''));c.append(cl)}
if(l.merged){c.append(el('p','small done',l.merged));box.append(c);return}
if(!l.canMerge&&!l.canPR){c.append(el('p','small muted',l.why));box.append(c);return}
var warn=[];if(l.fail)warn.push(l.fail+' failing');if(l.pass+l.fail===0)warn.push('not tested');if(l.verdict==='needs work')warn.push('marked needs work');if(l.checks.has&&!l.checks.current&&!l.checks.running)warn.push('local checks not run on this commit');
if(warn.length)c.append(el('p','small err','Heads up: '+warn.join(', ')+'.'));
if(l.why)c.append(el('p','small muted',l.why));
var a=el('div','actions');
function btn(action,label){var key=action+':'+l.lane;var b=el('button',armed===key?'confirm':'go',armed===key?(action==='merge'?'Confirm: merge into '+l.target:'Confirm: push and open PR'):label);b.type='button';
b.onclick=function(){if(busy)return;if(armed!==key){armed=key;last='';tick();return}busy=true;b.disabled=true;$('said').textContent=action==='merge'?'Merging…':'Pushing and opening the pull request…';
fetch('/ws/compare/act'+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:action,lane:l.lane})}).then(function(r){return r.json()}).then(function(res){busy=false;armed='';last='';
var s=$('said');s.className='small '+(res.error?'err':'done');s.textContent=res.error?'Not merged: '+res.error:'Done: '+res.done+'. The agent hears it on its next step.';tick()},function(){busy=false;armed='';$('said').textContent='Couldn\'t reach localplace.'})};return b}
if(l.checks.has&&!l.checks.running&&!l.checks.passed){var rc=el('button','','Run checks');rc.type='button';rc.onclick=function(){if(busy)return;busy=true;$('said').className='small';$('said').textContent='Running '+l.lane+'\'s checks on this computer. Results show above when they finish.';fetch('/ws/compare/act'+q,{method:'POST',headers:{'Content-Type':'application/json','X-Localplace':'1'},body:JSON.stringify({action:'checks',lane:l.lane})}).then(function(r){return r.json()}).then(function(res){busy=false;last='';if(res.error){$('said').className='small err';$('said').textContent=res.error}tick()},function(){busy=false})};a.append(rc)}
if(l.canMerge)a.append(btn('merge','Merge this one'));if(l.canPR)a.append(btn('pr','Open a pull request'));c.append(a);
if(armed&&armed.split(':')[1]===l.lane){var x=el('button','','Cancel');x.type='button';x.onclick=function(){armed='';last='';tick()};a.append(x)}
box.append(c)})}
function tick(){fetch('/ws/compare/data'+q).then(function(r){if(!r.ok)throw 0;return r.json()}).then(function(d){var sig=JSON.stringify(d)+armed;if(sig===last)return;last=sig;if(view==='table')table(d);else cards(d)}).catch(function(){})}
tick();setInterval(tick,1500)})();`
