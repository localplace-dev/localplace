package main

// Your apps: every dev server on this computer, which project folder it runs
// from, and whether it's up. localplace finds them by looking at what's
// listening; nothing has to be set up first. An app it has seen stays on the
// list after it stops, and once you've confirmed how it starts, localplace
// can start, stop and restart it, keep its log, and keep it running.
//
// An app localplace starts is its own process group writing to its own log
// file, so it carries on when localplace is updated or quits; the next
// localplace picks it up again by pid and start time.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	appSeenFor   = 30 * 24 * time.Hour // an app you never confirmed is forgotten after this
	appStarting  = 2 * time.Minute     // how long "starting" lasts before "not answering"
	appLogMax    = 5 << 20
	keepTries    = 5 // restarts of a crashing app...
	keepWindow   = 10 * time.Minute
	leftoverAge  = time.Hour
	appCacheFor  = 2 * time.Second
	appGitFor    = 15 * time.Second
	appSeenEvery = 30 * time.Second
	appSettled   = time.Minute // up this long before it is remembered
)

// appRec is one remembered app, in apps.json.
type appRec struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Dir       string `json:"dir"` // where the command runs
	Command   string `json:"command"`
	Port      int    `json:"port"`
	Confirmed bool   `json:"confirmed"` // you said this is how it starts
	Keep      bool   `json:"keep"`      // start it again if it stops
	Want      bool   `json:"want"`      // started and not stopped by you
	PID       int    `json:"pid,omitempty"`
	PIDStart  string `json:"pidStart,omitempty"` // tells a reused pid apart
	Started   int64  `json:"started,omitempty"`  // Unix ms
	Exit      string `json:"exit,omitempty"`     // how it last ended by itself
	Seen      int64  `json:"seen,omitempty"`
}

// appInfo is an app as the page and the agents see it.
type appInfo struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Dir       string   `json:"dir"`
	Command   string   `json:"command"`
	Port      int      `json:"port"`
	Also      []int    `json:"also"`   // other ports the same app listens on
	Status    string   `json:"status"` // up, starting, silent, crashed, blocked, off
	Ours      bool     `json:"ours"`   // localplace started it
	Confirmed bool     `json:"confirmed"`
	Keep      bool     `json:"keep"`
	GaveUp    bool     `json:"gaveUp"`
	Service   bool     `json:"service"`  // a database or the like: nothing to open
	Leftover  bool     `json:"leftover"` // from a temporary folder, long after
	Open      bool     `json:"open"`     // listens on every address, not just this computer
	Since     int64    `json:"since"`
	Branch    string   `json:"branch"`
	Changed   int      `json:"changed"` // files with uncommitted changes
	Exit      string   `json:"exit"`
	Blocker   string   `json:"blocker"` // what holds its port
	HasLog    bool     `json:"hasLog"`
	LastLines []string `json:"lastLines"` // when it crashed
	PageErrs  int      `json:"pageErrs"`  // things wrong in its page, last time it was open in privvy
	Fix       string   `json:"fix"`       // a fix asked for: open or taken

	root  string
	chain []proc
}

func appID(dir string, port int) string {
	h := sha256.Sum256([]byte(filepath.Clean(dir) + "\x00" + strconv.Itoa(port)))
	return hex.EncodeToString(h[:5])
}

// ---------------------------------------------------------------- the file

func appsPath() string            { return filepath.Join(configDir(), "apps.json") }
func appLogPath(id string) string { return filepath.Join(configDir(), "app-logs", id+".log") }

var appsMu sync.Mutex

// withApps changes apps.json. The app and every agent session may do this, so
// a lock file keeps them apart.
func withApps(fn func(m map[string]*appRec) error) error {
	appsMu.Lock()
	defer appsMu.Unlock()
	os.MkdirAll(configDir(), 0o700)
	lock := appsPath() + ".lock"
	for i := 0; ; i++ {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			f.Close()
			break
		}
		if fi, err := os.Stat(lock); err == nil && time.Since(fi.ModTime()) > 10*time.Second {
			os.Remove(lock) // its owner is gone: changes take milliseconds
			continue
		}
		if i > 100 {
			return errors.New("another localplace is busy with your apps: try again")
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer os.Remove(lock)
	m, err := readApps()
	if err != nil {
		return err // never overwrite a file we couldn't read
	}
	if err := fn(m); err != nil {
		return err
	}
	list := make([]*appRec, 0, len(m))
	for _, r := range m {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	b, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	tmp := appsPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	defer dropAppCache()
	return os.Rename(tmp, appsPath())
}

func readApps() (map[string]*appRec, error) {
	m := map[string]*appRec{}
	b, err := os.ReadFile(appsPath())
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var list []*appRec
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("%s can't be read: %v", appsPath(), err)
	}
	for _, r := range list {
		m[r.ID] = r
	}
	return m, nil
}

// ---------------------------------------------------------------- finding them

// proc is one running program.
type proc struct {
	pid, ppid, pgid int
	start           string
	cmd             string
	cwd             string
}

// listener is one program listening on a port.
type listener struct {
	pid  int
	port int
	open bool // reachable from other devices, not just this computer
}

var (
	serviceRe = regexp.MustCompile(`(?i)(^|/)(postgres|redis-server|mysqld|mariadbd|mongod|memcached|valkey-server)( |$|:)`)
	// Not dev servers: this program, privvy and the agents themselves.
	notAppRe = regexp.MustCompile(`(?i)(^|/)(localplace|privvy|claude|codex|cursor|code helper[^/]*)( |$)|^/Applications/|/Applications/[^/]+\.app/|/System/|^/usr/libexec/`)
	// An agent's or terminal's own shell, which only passes a command on.
	shellRe     = regexp.MustCompile(`^-?(\S*/)?(ba|z|fi|da)?sh( -[il]+)*$|shell-snapshots| -[a-z]*c `)
	secretArgRe = regexp.MustCompile(`(?i)(token|secret|passw(or)?d|api[-_]?key|credential)s?[= ]\S|://[^/\s:]+:[^@\s]+@`)
	pyFrameRe   = regexp.MustCompile(`^/\S*/Python\.app/Contents/MacOS/Python\b`)
	markers     = []string{"package.json", "go.mod", "pyproject.toml", "requirements.txt", "manage.py", "Cargo.toml", "Gemfile", "composer.json", "deno.json", "pom.xml", "build.gradle", "index.html", "Procfile", "Makefile"}
)

// projectOf is the project a folder belongs to: the nearest folder up that
// looks like one. "" when it's just somewhere on the computer.
func projectOf(dir string) string {
	if !folderReady(dir) {
		return dir // can't look yet: the folder it runs in is close enough
	}
	home, _ := os.UserHomeDir()
	d := filepath.Clean(dir)
	for d != home && filepath.Dir(d) != d {
		if b := filepath.Base(d); filepath.Dir(d) == home && (b == "Desktop" || b == "Documents" || b == "Downloads" || b == "Library") {
			return ""
		}
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(d, m)); err == nil {
				return d
			}
		}
		d = filepath.Dir(d)
	}
	return ""
}

func inTemp(dir string) bool {
	if !folderReady(dir) {
		return false // it's in Desktop, Documents or Downloads
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	d := real(dir) + string(filepath.Separator)
	for _, t := range []string{os.TempDir(), "/tmp"} {
		if strings.HasPrefix(d, real(t)+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// chainOf is the programs that make up an app, from the one that was asked
// for (npm run dev, a start script) down to the one listening.
func chainOf(pid int, all map[int]*proc, project string) []proc {
	p := all[pid]
	if p == nil {
		return nil
	}
	chain := []proc{*p}
	for {
		up := all[p.ppid]
		if up == nil || up.pgid != p.pgid || shellRe.MatchString(up.cmd) || notAppRe.MatchString(up.cmd) {
			return chain
		}
		if up.cwd != "" && project != "" && up.cwd != project && !strings.HasPrefix(up.cwd, project+string(filepath.Separator)) {
			return chain
		}
		chain = append([]proc{*up}, chain...)
		p = up
	}
}

// startCommand turns what was running into something to run again. It's a
// suggestion: you confirm it before localplace uses it.
func startCommand(top proc, dir string) string {
	c := top.cmd
	if secretArgRe.MatchString(c) {
		return "" // never write a password down
	}
	py := "python3"
	for _, v := range []string{".venv", "venv"} {
		if _, err := os.Stat(filepath.Join(dir, v, "bin", "python")); err == nil {
			py = v + "/bin/python"
			break
		}
	}
	c = pyFrameRe.ReplaceAllString(c, py)
	if s := suggestCommand(dir, 0); s.Command != "" && (strings.HasPrefix(c, "npm") || strings.HasPrefix(c, "node ")) {
		return s.Command
	}
	return c
}

// foundApps groups what's listening into apps.
func foundApps(now time.Time) []*appInfo {
	ls, all := scanListeners()
	skip := map[int]bool{} // versions agents are running have their own place
	for _, a := range agents() {
		for _, l := range a.Lanes {
			skip[l.Port] = true
		}
	}
	byTop := map[int]*appInfo{}
	var out []*appInfo
	for _, l := range ls {
		p := all[l.pid]
		if p == nil || p.pid == os.Getpid() || p.cwd == "" || skip[l.port] || notAppRe.MatchString(p.cmd) {
			continue
		}
		temp := inTemp(p.cwd)
		root := projectOf(p.cwd)
		started, _ := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(strings.Fields(p.start), " "), time.Local)
		if temp && now.Sub(started) < leftoverAge {
			continue // something at work right now, such as a test
		}
		if root == "" {
			if !temp {
				continue
			}
			root = p.cwd
		}
		chain := chainOf(l.pid, all, root)
		top := chain[0]
		if a := byTop[top.pid]; a != nil {
			a.Also = append(a.Also, l.port)
			a.Open = a.Open || l.open
			continue
		}
		dir := top.cwd
		if dir == "" {
			dir = p.cwd
		}
		a := &appInfo{Dir: dir, Port: l.port, Status: "up", Open: l.open, Leftover: temp, Service: serviceRe.MatchString(p.cmd),
			Also: []int{}, root: root, chain: chain, Name: filepath.Base(root)}
		if !started.IsZero() {
			a.Since = started.UnixMilli()
		}
		a.Command = startCommand(top, dir)
		byTop[top.pid] = a
		out = append(out, a)
	}
	usual := map[int]bool{}
	for _, p := range commonPorts {
		usual[p] = true
	}
	for _, a := range out {
		// Its main port: a usual dev port if it has one, else the lowest.
		ports := append([]int{a.Port}, a.Also...)
		sort.Slice(ports, func(i, j int) bool {
			if usual[ports[i]] != usual[ports[j]] {
				return usual[ports[i]]
			}
			return ports[i] < ports[j]
		})
		a.Port, a.Also = ports[0], ports[1:]
		a.ID = appID(a.Dir, a.Port)
	}
	return out
}

// ---------------------------------------------------------------- the list

var appCache struct {
	sync.Mutex
	at   time.Time
	list []*appInfo
}

func dropAppCache() {
	appCache.Lock()
	appCache.at = time.Time{}
	appCache.Unlock()
}

// listApps is every app: running, remembered and left over.
func listApps() []*appInfo {
	appCache.Lock()
	defer appCache.Unlock()
	if time.Since(appCache.at) > appCacheFor {
		appCache.list = buildApps(time.Now())
		appCache.at = time.Now()
	}
	return appCache.list
}

func buildApps(now time.Time) []*appInfo {
	recs, _ := readApps()
	found := foundApps(now)
	out := []*appInfo{}
	used := map[*appInfo]bool{}
	for _, r := range recs {
		a := &appInfo{ID: r.ID, Name: r.Name, Dir: r.Dir, Command: r.Command, Port: r.Port, Also: []int{}, Confirmed: r.Confirmed, Keep: r.Keep,
			Exit: r.Exit, Status: "off", root: rootOr(r.Dir)}
		if fi, err := os.Stat(appLogPath(r.ID)); err == nil && fi.Size() > 0 {
			a.HasLog = true
		}
		a.Ours = r.alive()
		var holder *appInfo
		for _, f := range found {
			if f.Port == r.Port || containsInt(f.Also, r.Port) {
				holder = f
			}
		}
		listening := holder != nil || portBusy(r.Port)
		switch {
		case a.Ours && listening:
			a.Status, a.Since = "up", r.Started
		case a.Ours && now.Sub(time.UnixMilli(r.Started)) < appStarting:
			a.Status, a.Since = "starting", r.Started
		case a.Ours:
			a.Status, a.Since = "silent", r.Started
		case holder != nil && holder.root == a.root:
			a.Status, a.Since = "up", holder.Since // started somewhere else, same app
		case listening && r.Want:
			a.Status, a.Blocker = "blocked", "another program"
			if holder != nil {
				a.Blocker = holder.Name + " (" + holder.Dir + ")"
			}
		case r.Want:
			a.Status = "crashed"
			a.GaveUp = r.Keep && keeper.gaveUp(r.ID)
			a.LastLines = lastLines(appLogText(r.ID, 200), 6)
		}
		if holder != nil && (a.Ours || holder.root == a.root) {
			used[holder] = true
			a.Open, a.Also, a.Service, a.chain = holder.Open, holder.Also, holder.Service, holder.chain
		}
		out = append(out, a)
	}
	for _, f := range found {
		if !used[f] {
			out = append(out, f)
		}
	}
	var wg sync.WaitGroup
	for _, a := range out {
		wg.Add(1)
		go func(a *appInfo) {
			defer wg.Done()
			a.Branch, a.Changed = gitBrief(a.root)
			if a.Status == "up" {
				a.PageErrs = len(pageErrs(a.ID))
			}
			if k := openAskFor(a); k != nil {
				a.Fix = k.Status
			}
		}(a)
	}
	wg.Wait()
	rank := func(a *appInfo) int {
		switch {
		case a.Leftover:
			return 4
		case a.Service:
			return 2
		case a.Status == "crashed" || a.Status == "blocked" || a.Status == "silent":
			return 0
		case a.Status == "off":
			return 3
		}
		return 1
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := rank(out[i]), rank(out[j]); a != b {
			return a < b
		}
		if out[i].Name != out[j].Name {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].Port < out[j].Port
	})
	return out
}

func rootOr(dir string) string {
	if r := projectOf(dir); r != "" {
		return r
	}
	return dir
}

func containsInt(s []int, n int) bool {
	for _, x := range s {
		if x == n {
			return true
		}
	}
	return false
}

func portBusy(port int) bool { return (target{scheme: "http", host: "localhost", port: port}).up() }

type gitInfo struct {
	at      time.Time
	branch  string
	changed int
}

var gitCache sync.Map

func gitBrief(root string) (string, int) {
	if v, ok := gitCache.Load(root); ok && time.Since(v.(gitInfo).at) < appGitFor {
		return v.(gitInfo).branch, v.(gitInfo).changed
	}
	if !folderReady(root) {
		return "", 0
	}
	g := gitInfo{at: time.Now()}
	if out, err := runQuiet(root, 4*time.Second, "git", "--no-optional-locks", "status", "--porcelain", "--branch"); err == nil {
		lines := strings.Split(out, "\n")
		b := strings.TrimPrefix(lines[0], "## ")
		b = strings.TrimPrefix(b, "No commits yet on ")
		b, _, _ = strings.Cut(b, "...")
		if strings.HasPrefix(b, "HEAD (") {
			b = "no branch"
		}
		g.branch, g.changed = b, len(lines)-1
	}
	gitCache.Store(root, g)
	return g.branch, g.changed
}

// rememberApps keeps what's running now on the list for when it stops.
func rememberApps() {
	now := time.Now()
	var add []*appInfo
	up := map[string]bool{}
	recs, err := readApps()
	if err != nil {
		return
	}
	stale := false
	apps := listApps()
	if waiting, _ := folderNews(); len(waiting) > 0 {
		return // half known: remember them once their folders can be read
	}
	for _, a := range apps {
		if a.Leftover || a.Service || a.Status != "up" || now.UnixMilli()-a.Since < appSettled.Milliseconds() {
			continue
		}
		up[a.ID] = true
		if r := recs[a.ID]; r == nil || now.UnixMilli()-r.Seen > time.Hour.Milliseconds() {
			add = append(add, a)
		}
	}
	for _, r := range recs {
		stale = stale || r.old(now)
	}
	if len(add) == 0 && !stale {
		return
	}
	withApps(func(m map[string]*appRec) error {
		for _, a := range add {
			r := m[a.ID]
			if r == nil {
				r = &appRec{ID: a.ID, Name: a.Name, Dir: a.Dir, Port: a.Port, Command: a.Command}
				m[a.ID] = r
				// The same app on a new port each time is one app, not many.
				for id, o := range m {
					if id != a.ID && !o.Confirmed && !up[id] && o.Dir == a.Dir && o.Command == a.Command {
						delete(m, id)
					}
				}
			}
			r.Seen = now.UnixMilli()
		}
		for id, r := range m {
			if r.old(now) {
				delete(m, id)
			}
		}
		return nil
	})
}

func (r *appRec) old(now time.Time) bool {
	return !r.Confirmed && now.Sub(time.UnixMilli(r.Seen)) > appSeenFor
}

func (r *appRec) alive() bool {
	return r.PID > 0 && pidAlive(r.PID) && r.PIDStart != "" && procStart(r.PID) == r.PIDStart
}

func findApp(id string) *appInfo {
	for _, a := range listApps() {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// ---------------------------------------------------------------- running them

// saveApp confirms how an app starts. id is the app being changed, or "".
func saveApp(id, dir, command string, port int) (string, error) {
	dir, command = strings.TrimSpace(dir), strings.TrimSpace(command)
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, "~/") {
		dir = filepath.Join(home, dir[2:])
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("Type the whole folder path, starting with /.")
	}
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("There's no folder at %s.", dir)
	}
	if command == "" || len(command) > 2000 || strings.ContainsAny(command, "\x00\r\n") {
		return "", errors.New("Type the command that starts the app, on one line.")
	}
	if port < 1 || port > 65535 {
		return "", errors.New("Type the port the app answers on, e.g. 3000.")
	}
	nid := appID(dir, port)
	err := withApps(func(m map[string]*appRec) error {
		old := m[id]
		if old != nil && id != nid {
			if old.alive() {
				return errors.New("Stop the app before changing its folder or port.")
			}
			delete(m, id)
		}
		r := m[nid]
		if r == nil {
			r = &appRec{ID: nid, Dir: dir, Port: port, Name: filepath.Base(rootOr(dir))}
			if old != nil {
				r.Keep = old.Keep
			}
			m[nid] = r
		}
		r.Command, r.Confirmed, r.Seen = command, true, time.Now().UnixMilli()
		return nil
	})
	return nid, err
}

func keepApp(id string, on bool) error {
	return withApps(func(m map[string]*appRec) error {
		r := m[id]
		if r == nil || !r.Confirmed {
			return errors.New("Set how the app starts first.")
		}
		r.Keep = on
		keeper.reset(id)
		return nil
	})
}

func forgetApp(id string) error {
	return withApps(func(m map[string]*appRec) error {
		if r := m[id]; r != nil && r.alive() {
			return errors.New("Stop the app first.")
		}
		delete(m, id)
		os.Remove(appLogPath(id))
		os.Remove(pageErrPath(id))
		return nil
	})
}

// runApp runs a confirmed app. again is a restart by the keeper, not you.
func runApp(id string, again bool) error {
	return withApps(func(m map[string]*appRec) error {
		r := m[id]
		if r == nil || !r.Confirmed {
			return errors.New("localplace doesn't know how to start that app yet.")
		}
		if r.alive() {
			return nil
		}
		if again && !(r.Want && r.Keep) {
			return nil // stopped in the meantime
		}
		if portBusy(r.Port) {
			who := "another program"
			for _, f := range foundApps(time.Now()) {
				if f.Port == r.Port || containsInt(f.Also, r.Port) {
					who = f.Name + ", running from " + f.Dir
				}
			}
			return fmt.Errorf("Port %d is already in use by %s. Stop that first.", r.Port, who)
		}
		path := appLogPath(id)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if fi, err := os.Stat(path); err == nil && fi.Size() > appLogMax/2 {
			os.Rename(path, path+".old")
		}
		// Append mode: the log can be cut short while the app writes to it.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		command := strings.ReplaceAll(r.Command, "{port}", strconv.Itoa(r.Port))
		fmt.Fprintf(f, "\n── %s · %s\n", time.Now().Format("Jan 2 15:04:05"), command)
		c := appCommand(command)
		c.Dir = r.Dir
		c.Env = appEnv(r.Port)
		c.Stdout, c.Stderr = f, f
		if err := c.Start(); err != nil {
			return fmt.Errorf("Couldn't start it: %v", err)
		}
		r.PID, r.PIDStart, r.Started, r.Want, r.Exit = c.Process.Pid, procStart(c.Process.Pid), time.Now().UnixMilli(), true, ""
		if !again {
			keeper.reset(id)
		}
		go func(pid int) {
			err := c.Wait()
			withApps(func(m map[string]*appRec) error {
				if r := m[id]; r != nil && r.PID == pid {
					r.PID, r.PIDStart, r.Exit = 0, "", "it ended by itself"
					if err != nil {
						r.Exit = err.Error()
					}
				}
				return nil
			})
		}(c.Process.Pid)
		return nil
	})
}

// stopApp stops an app however it was started, and waits for it to go.
func stopApp(id string) error {
	dropAppCache()
	a := findApp(id)
	if a == nil {
		return errors.New("That app isn't running anymore.")
	}
	pid, start := 0, ""
	err := withApps(func(m map[string]*appRec) error {
		if r := m[id]; r != nil {
			if r.alive() {
				pid, start = r.PID, r.PIDStart
			}
			r.Want, r.Exit = false, ""
		}
		return nil
	})
	if err != nil {
		return err
	}
	if pid > 0 {
		killGroup(pid)
		for i := 0; i < 50 && pidAlive(pid) && procStart(pid) == start; i++ {
			time.Sleep(100 * time.Millisecond)
		}
	} else {
		// Not started here: only the app's own programs, top first so a
		// script or watcher doesn't start the server again.
		stopChain(a.chain)
	}
	for i := 0; i < 20 && portBusy(a.Port); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	dropAppCache()
	if a.Status == "up" && portBusy(a.Port) {
		return fmt.Errorf("Something is still answering on port %d. Whatever started the app may have started it again.", a.Port)
	}
	return nil
}

func stopChain(chain []proc) {
	left := func() (n int) {
		for _, p := range chain {
			if pidAlive(p.pid) && procStart(p.pid) == p.start {
				n++
			}
		}
		return n
	}
	for _, force := range []bool{false, true} {
		for _, p := range chain {
			if procStart(p.pid) == p.start {
				endProc(p.pid, force)
			}
		}
		for i := 0; i < 40 && left() > 0; i++ {
			time.Sleep(100 * time.Millisecond)
		}
		if left() == 0 {
			return
		}
	}
}

// appEnv is this program's environment without what belongs to localplace or
// an agent session, plus the port and the PATH your terminal has.
func appEnv(port int) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PATH" && devPath() != "" || k == "PORT" || k == "CLAUDECODE" || strings.HasPrefix(k, "CLAUDE_") || strings.HasPrefix(k, "LOCALPLACE_") {
			continue
		}
		env = append(env, kv)
	}
	if p := devPath(); p != "" {
		env = append(env, "PATH="+p)
	}
	return append(env, "PORT="+strconv.Itoa(port))
}

// ---------------------------------------------------------------- keeping them up

type appKeeper struct {
	mu    sync.Mutex
	tries map[string][]time.Time
}

var keeper = &appKeeper{tries: map[string][]time.Time{}}

func (k *appKeeper) reset(id string) {
	k.mu.Lock()
	delete(k.tries, id)
	k.mu.Unlock()
}

func (k *appKeeper) recent(id string) []time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	var keep []time.Time
	for _, t := range k.tries[id] {
		if time.Since(t) < keepWindow {
			keep = append(keep, t)
		}
	}
	k.tries[id] = keep
	return keep
}

func (k *appKeeper) gaveUp(id string) bool { return len(k.recent(id)) >= keepTries }

// due waits longer after each restart: 0, 2, 4, 8, 16 seconds.
func (k *appKeeper) due(id string) bool {
	t := k.recent(id)
	if len(t) == 0 {
		return true
	}
	return len(t) < keepTries && time.Since(t[len(t)-1]) >= time.Duration(1<<len(t))*time.Second
}

// watchApps, in the app only: starts kept apps again, remembers new ones and
// keeps logs from growing without end.
func watchApps(quit <-chan struct{}) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var lastSeen time.Time
	for {
		recs, _ := readApps()
		for id, r := range recs {
			if fi, err := os.Stat(appLogPath(id)); err == nil && fi.Size() > appLogMax {
				os.Truncate(appLogPath(id), 0)
			}
			if !r.Keep || !r.Want || r.alive() || !keeper.due(id) || portBusy(r.Port) {
				continue
			}
			keeper.mu.Lock()
			keeper.tries[id] = append(keeper.tries[id], time.Now())
			keeper.mu.Unlock()
			if err := runApp(id, true); err != nil {
				warn("could not restart %s: %v", r.Name, err)
			}
		}
		if time.Since(lastSeen) > appSeenEvery {
			lastSeen = time.Now()
			rememberApps()
		}
		select {
		case <-quit:
			return
		case <-t.C:
		}
	}
}

// ---------------------------------------------------------------- logs

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07]*\x07")

// appLogText is the end of an app's log, without colour codes.
func appLogText(id string, lines int) string {
	f, err := os.Open(appLogPath(id))
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > 256<<10 {
		f.Seek(-256<<10, 2)
	}
	b := make([]byte, 256<<10)
	n := 0
	for n < len(b) {
		k, err := f.Read(b[n:])
		n += k
		if err != nil {
			break
		}
	}
	s := strings.ReplaceAll(ansiRe.ReplaceAllString(string(b[:n]), ""), "\r", "")
	return tailLines(strings.TrimRight(strings.ToValidUTF8(s, ""), "\n"), lines)
}

// Lines that say where, not what: stack frames, carets, npm's sign-off.
var stackRe = regexp.MustCompile(`^(── |at .+[:)]|\^+$|~+$|node:internal|Node\.js v|npm (ERR!|error) (A complete log|/)|goroutine \d+|exit status \d+$)`)

// lastLines is the end of a log worth showing: what went wrong.
func lastLines(s string, n int) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" && !stackRe.MatchString(l) {
			out = append(out, clip(l, 220))
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// ---------------------------------------------------------------- suggestions

// appGuess is how a folder's app probably starts.
type appGuess struct {
	Command string `json:"command"`
	Port    int    `json:"port"`
}

func suggestCommand(dir string, port int) appGuess {
	has := func(n string) bool { _, err := os.Stat(filepath.Join(dir, n)); return err == nil }
	or := func(p int) int {
		if port > 0 {
			return port
		}
		return p
	}
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg struct{ Scripts map[string]string }
		json.Unmarshal(b, &pkg)
		run := "npm run "
		switch {
		case has("pnpm-lock.yaml"):
			run = "pnpm run "
		case has("yarn.lock"):
			run = "yarn "
		case has("bun.lockb") || has("bun.lock"):
			run = "bun run "
		}
		for _, s := range []string{"dev", "start", "serve"} {
			body, ok := pkg.Scripts[s]
			if !ok {
				continue
			}
			first, _, _ := strings.Cut(strings.TrimSpace(body)+" ", " ")
			g := appGuess{run + s, or(3000)}
			if first == "vite" || first == "next" || first == "astro" {
				if g.Port = or(3000); first == "vite" {
					g.Port = or(5173)
				} else if first == "astro" {
					g.Port = or(4321)
				}
				sep := " -- "
				if run == "yarn " || run == "pnpm run " {
					sep = " "
				}
				g.Command += sep + "--port {port}"
			}
			return g
		}
	}
	switch {
	case has("manage.py"):
		return appGuess{"python3 manage.py runserver {port}", or(8000)}
	case has("go.mod") && has("main.go"):
		return appGuess{"go run .", or(8080)}
	case has("index.html"):
		return appGuess{"python3 -m http.server {port} --bind 127.0.0.1", or(8000)}
	}
	return appGuess{Port: or(3000)}
}
