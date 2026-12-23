package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A lane is one version of your app running side by side with others: a
// git branch or commit checked out in its own worktree (or a folder as is),
// started with its own dev command on its own port, and shared like any
// app. Agents start lanes and test them against each other.

// maxLanes is how many lanes can run at once; 0 means no limit. The free
// version runs 2 on this computer; localplace Pro sets 0.
var maxLanes = 2

// maxPrivvyAtOnce is how many apps open_privvy opens in one go; 0 means no
// limit. Free: 1. localplace Pro: several at once (0).
var maxPrivvyAtOnce = 1

// proUnlimited reports whether a Pro license is active; Pro fills it in.
// Until it says yes the free limits apply, in the Pro app too, so one app
// can serve everyone: free until you sign in.
var proUnlimited = func() bool { return false }

func laneLimit() int {
	if proUnlimited() {
		return 0
	}
	return maxLanes
}

func privvyLimit() int {
	if proUnlimited() {
		return 0
	}
	return maxPrivvyAtOnce
}

func lookLimit() int {
	if proUnlimited() {
		return 0
	}
	return maxLookTargets
}

// (maxLookTargets, for the look tool, is in look.go.)

// laneRemote runs a lane on another computer on your network (Pro: see
// localplace machines). The checkout stays here, where the agent edits and
// commits; the other computer gets the files, runs setup, the app and
// commands, and the app answers on the lane's port here through a tunnel.
type laneRemote interface {
	start(l *lane) error // copy the files over, run setup and the app; l.Port tunnels to it
	run(l *lane, command string, timeout time.Duration) runResult
	alive() bool
	stop()
	where() string // the machine's name, for replies
}

// machinesText lists the paired machines for the machines tool. Pro only.
var machinesText func() string

// remoteLaneFor finds a paired machine by name. Pro only.
var remoteLaneFor func(machine string) (laneRemote, error)

type laneOptions struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Ref     string   `json:"ref"`
	Branch  string   `json:"branch"` // new branch for this lane (commits stay on it after the lane stops)
	Dir     string   `json:"dir"`
	Setup   string   `json:"setup"`
	Port    int      `json:"port"`
	Machine string   `json:"machine"`
	EnvFile string   `json:"env_file"` // KEY=VALUE file for the lane's processes; values hidden from the agent
	Copy    []string `json:"copy"`     // files or folders copied from the project into the lane (its own data)
}

type lane struct {
	laneOptions
	workdir    string
	worktree   string // created by us; removed on stop
	repo       string
	base       string // commit the lane started from (for lane_diff)
	cmd        *exec.Cmd
	logs       *ringBuf
	share      *share
	kept       string // checkout left in place because it had uncommitted changes
	mu         sync.Mutex
	lastRun    *runResult
	rec        []iteration // test record: memory only (record.go)
	shots      map[int][]byte
	env        []string           // from EnvFile, added to the lane's processes
	watchStop  func()             // lane_watch, while on
	secrets    map[string]string  // value -> name: hidden in everything the agent gets
	people     map[string]*tester // co-testers by device id (cotest.go)
	teamLink   string             // the team relay link while it's open (Pro, Company)
	joinCode   string             // the end-to-end join code while it's open (Pro, Company)
	merged     string             // set once the person merged it or opened a PR (merge.go)
	checks     *checkRun          // the last run of the project's checks (checks.go)
	ask        string             // the ask this version answers (asks.go), from lane_ready
	ruleChecks []string           // how the agent says it meets the project's rules (lane_ready)
	remote     laneRemote         // set when it runs on another computer
	seq        int
	started    time.Time
	exited     chan struct{}
	exitErr    error
}

// lab is everything an MCP session started: lanes, and shares of apps the
// agent asked to show on the phone. All of it stops when the session ends.
type lab struct {
	mu     sync.Mutex
	lanes  map[string]*lane
	shares map[int]*share
	ws     *workspace    // started by workspace_open
	wsOpen chan struct{} // closed when the privvy workspace window closes
	inbox  []string      // what the person said in the panel, for the agent's next reply
	team   []string      // what co-testers said: delivered apart, labelled as feedback
	events []string      // what happened in lanes (lane_watch), for the agent
}

// tellTeam queues a co-tester's words for the agent.
func (b *lab) tellTeam(msg string) {
	b.mu.Lock()
	b.team = append(b.team, msg)
	b.mu.Unlock()
}

func (b *lab) takeTeam() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.team
	b.team = nil
	return m
}

// tell queues a message from the person for the agent.
func (b *lab) tell(msg string) {
	b.mu.Lock()
	b.inbox = append(b.inbox, msg)
	b.mu.Unlock()
}

// takeInbox returns and clears the queued messages.
func (b *lab) takeInbox() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.inbox
	b.inbox = nil
	return m
}

func newLab() *lab { return &lab{lanes: map[string]*lane{}, shares: map[int]*share{}} }

var laneName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

func (b *lab) startLane(o laneOptions) (*lane, error) {
	if !laneName.MatchString(o.Name) {
		return nil, fmt.Errorf("lane name %q: use lowercase letters, digits and dashes (max 32), e.g. main or new-checkout", o.Name)
	}
	if strings.TrimSpace(o.Command) == "" {
		return nil, errors.New("command is required: how to start the app, e.g. \"npm run dev -- --port {port}\" ({port} and $PORT are the lane's port)")
	}
	b.mu.Lock()
	if _, dup := b.lanes[o.Name]; dup {
		b.mu.Unlock()
		return nil, fmt.Errorf("a lane called %q is already running (lane_stop it first)", o.Name)
	}
	if maxLanes := laneLimit(); maxLanes > 0 && len(b.lanes) >= maxLanes {
		b.mu.Unlock()
		return nil, fmt.Errorf("the free version runs %d lanes at once. Stop one, or get localplace Pro for unlimited lanes: https://localplace.dev/pro/", maxLanes)
	}
	l := &lane{laneOptions: o, logs: &ringBuf{max: 64 << 10}, exited: make(chan struct{}), started: time.Now()}
	b.lanes[o.Name] = l // reserve the name while starting
	b.mu.Unlock()
	if o.Machine != "" {
		var err error
		if remoteLaneFor == nil {
			err = errors.New("lanes on other computers need localplace Pro (localplace machines): https://localplace.dev/pro/")
		} else {
			l.remote, err = remoteLaneFor(o.Machine)
		}
		if err != nil {
			b.mu.Lock()
			delete(b.lanes, o.Name)
			b.mu.Unlock()
			return nil, err
		}
	}

	if err := l.prepare(); err != nil {
		l.stop(false)
		b.mu.Lock()
		delete(b.lanes, o.Name)
		b.mu.Unlock()
		return nil, err
	}
	if err := l.run(); err != nil {
		b.drop(l)
		return nil, err
	}
	// Fresh: lanes come and go on random ports, so nothing is saved for them.
	so := defaultShareOptions()
	so.fresh = true
	so.cotest = func(w http.ResponseWriter, r *http.Request, d *device) { b.serveCotest(w, r, l, d) }
	s, err := startShare(target{scheme: "http", host: "localhost", port: l.Port}, so)
	if err != nil {
		b.drop(l)
		return nil, err
	}
	l.share = s
	return l, nil
}

func (b *lab) drop(l *lane) {
	l.stop(true)
	b.mu.Lock()
	delete(b.lanes, l.Name)
	b.mu.Unlock()
}

// stopLane stops a lane. Uncommitted changes in its checkout block it
// unless discard is set (they'd be deleted with the checkout).
func (b *lab) stopLane(name string, discard bool) (kept string, err error) {
	b.mu.Lock()
	l := b.lanes[name]
	b.mu.Unlock()
	if l == nil {
		return "", fmt.Errorf("no lane called %q", name)
	}
	if !discard && l.dirty() {
		return "", fmt.Errorf("lane %s has uncommitted changes in %s. Commit them (lane_commit), or stop with discard: true to delete them", name, l.workdir)
	}
	l.stop(!discard)
	b.mu.Lock()
	delete(b.lanes, l.Name)
	b.mu.Unlock()
	return l.kept, nil
}

// dirty reports uncommitted changes in a lane's own checkout.
func (l *lane) dirty() bool {
	if l.worktree == "" {
		return false
	}
	out, err := git(l.worktree, "status", "--porcelain")
	return err == nil && out != ""
}

func (b *lab) lane(name string) *lane {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lanes[name]
}

func (b *lab) laneList() []*lane {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*lane, 0, len(b.lanes))
	for _, l := range b.lanes {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (b *lab) stopAll() {
	for _, l := range b.laneList() {
		b.drop(l)
	}
	b.mu.Lock()
	ws := b.ws
	b.ws = nil
	b.mu.Unlock()
	if ws != nil {
		ws.close()
	}
	b.mu.Lock()
	shares := b.shares
	b.shares = map[int]*share{}
	b.mu.Unlock()
	for _, s := range shares {
		s.Stop()
	}
}

// laneFolder names a lane's checkout. Two projects can share a folder name
// (~/work/app and ~/old/app), so the whole path counts.
func laneFolder(repo, name string) string {
	h := sha256.Sum256([]byte(filepath.Clean(repo)))
	return filepath.Base(repo) + "-" + hex.EncodeToString(h[:3]) + "-" + name
}

// prepare picks the folder (a new worktree for a ref), the port, and runs setup.
func (l *lane) prepare() error {
	dir := l.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("folder %s doesn't exist", dir)
	}
	l.workdir = dir
	if l.Branch != "" && l.Ref == "" {
		l.Ref = "HEAD" // a new branch starts from what's checked out now
	}
	if l.Ref != "" {
		root, err := git(dir, "rev-parse", "--show-toplevel")
		if err != nil {
			return fmt.Errorf("ref %q needs a git repository: %v", l.Ref, err)
		}
		l.repo = filepath.Clean(root)
		// Compare real paths: git reports them with symlinks resolved
		// (macOS: /var → /private/var).
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			realDir = dir
		}
		if r, err := filepath.EvalSymlinks(l.repo); err == nil {
			l.repo = r
		}
		sub, err := filepath.Rel(l.repo, realDir)
		if err != nil || sub == ".." || strings.HasPrefix(sub, ".."+string(filepath.Separator)) {
			sub = "." // never step outside the lane's own checkout
		}
		wt := filepath.Join(os.TempDir(), "localplace-lanes", laneFolder(l.repo, l.Name))
		if _, err := os.Stat(wt); err == nil {
			git(l.repo, "worktree", "remove", "--force", wt) // left over from a crash
			os.RemoveAll(wt)
		}
		base, err := git(l.repo, "rev-parse", "--verify", l.Ref+"^{commit}")
		if err != nil {
			return fmt.Errorf("%q isn't a branch, tag or commit here", l.Ref)
		}
		l.base = base
		addArgs := []string{"worktree", "add", "--detach", wt, base}
		if l.Branch != "" {
			if _, err := git(l.repo, "rev-parse", "--verify", "refs/heads/"+l.Branch); err == nil {
				addArgs = []string{"worktree", "add", wt, l.Branch} // continue an existing lane branch
			} else {
				addArgs = []string{"worktree", "add", "-b", l.Branch, wt, base}
			}
		}
		if _, err := git(l.repo, addArgs...); err != nil {
			return fmt.Errorf("checking out %q: %v", l.Ref, err)
		}
		l.worktree = wt
		l.workdir = filepath.Join(wt, sub)
	}
	if l.Port == 0 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		l.Port = ln.Addr().(*net.TCPAddr).Port
		ln.Close()
	}
	if err := l.bringIn(dir); err != nil {
		return err
	}
	if s := strings.TrimSpace(l.Setup); s != "" && l.remote == nil { // a remote lane runs setup there
		fmt.Fprintf(l.logs, "$ %s\n", s)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		c := l.shell(ctx, s)
		c.Stdout, c.Stderr = l.logs, l.logs
		if err := c.Run(); err != nil {
			return fmt.Errorf("setup %q failed: %v\n%s", s, err, l.logs.tail(20))
		}
	}
	return nil
}

func (l *lane) shell(ctx context.Context, command string) *exec.Cmd {
	command = strings.ReplaceAll(command, "{port}", strconv.Itoa(l.Port))
	c := shellCommand(ctx, command)
	c.Dir = l.workdir
	c.Env = append(append(os.Environ(), l.env...), "PORT="+strconv.Itoa(l.Port), "LOCALPLACE_LANE="+l.Name)
	return c
}

// run starts the dev command and waits until something answers on the port.
func (l *lane) run() error {
	if l.remote != nil {
		return l.remote.start(l)
	}
	fmt.Fprintf(l.logs, "$ %s   (port %d)\n", strings.ReplaceAll(l.Command, "{port}", strconv.Itoa(l.Port)), l.Port)
	l.cmd = l.shell(context.Background(), l.Command)
	l.cmd.Stdout, l.cmd.Stderr = l.logs, l.logs
	setProcessGroup(l.cmd)
	if err := l.cmd.Start(); err != nil {
		return fmt.Errorf("couldn't start %q: %v", l.Command, err)
	}
	go func() {
		l.exitErr = l.cmd.Wait()
		close(l.exited)
	}()
	t := target{scheme: "http", host: "localhost", port: l.Port}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-l.exited:
			return fmt.Errorf("the app exited before it started listening (%v). Last output:\n%s", l.exitErr, l.logs.tail(25))
		case <-time.After(400 * time.Millisecond):
		}
		if t.up() {
			l.writeProcNote() // so the app can stop it if this process dies first
			return nil
		}
	}
	return fmt.Errorf("nothing answered on port %d after 2 minutes. If the app ignores $PORT, put {port} in the command (e.g. --port {port}). Last output:\n%s", l.Port, l.logs.tail(25))
}

func (l *lane) running() bool {
	if l.remote != nil {
		return l.remote.alive()
	}
	select {
	case <-l.exited:
		return false
	default:
		return l.cmd != nil
	}
}

// stop ends the lane. With keepDirty, a checkout holding uncommitted changes
// is left in place (its path in l.kept) instead of being deleted.
func (l *lane) stop(keepDirty bool) {
	defer l.dropProcNote()
	if l.share != nil {
		l.share.Stop()
	}
	if l.remote != nil {
		l.remote.stop()
	}
	if l.cmd != nil && l.cmd.Process != nil && l.running() {
		killTree(l.cmd)
		select {
		case <-l.exited:
		case <-time.After(5 * time.Second):
		}
	}
	if l.worktree != "" {
		if keepDirty && l.dirty() {
			l.kept = l.worktree
			return
		}
		git(l.repo, "worktree", "remove", "--force", l.worktree)
		os.RemoveAll(l.worktree)
		git(l.repo, "worktree", "prune")
	}
}

func git(dir string, args ...string) (string, error) {
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// ringBuf keeps the last max bytes written to it.
type ringBuf struct {
	mu    sync.Mutex
	b     []byte
	max   int
	total int64 // bytes ever written
}

func (r *ringBuf) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.b = append(r.b, p...)
	r.total += int64(len(p))
	if len(r.b) > r.max {
		r.b = append([]byte(nil), r.b[len(r.b)-r.max:]...)
	}
	return len(p), nil
}

func (r *ringBuf) size() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.total
}

// held returns how much is in the buffer now.
func (r *ringBuf) held() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.b)
}

func (r *ringBuf) tail(lines int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ls := strings.Split(strings.TrimRight(string(r.b), "\n"), "\n")
	if len(ls) > lines {
		ls = ls[len(ls)-lines:]
	}
	return strings.Join(ls, "\n")
}

// runResult is one command run in a lane's checkout.
type runResult struct {
	Command  string
	ExitCode int
	Duration time.Duration
	Output   string // last lines
	Bytes    int64  // size of the whole output
	TimedOut bool
	When     time.Time
}

// runIn runs command in the lane's checkout (as the user, with the lane's
// PORT) and returns its exit code and the end of its output.
func (l *lane) runIn(command string, timeout time.Duration) runResult {
	if timeout <= 0 || timeout > 30*time.Minute {
		timeout = 10 * time.Minute
	}
	if l.remote != nil {
		return l.finishRun(l.remote.run(l, command, timeout))
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out := &ringBuf{max: 48 << 10}
	c := l.shell(ctx, command)
	c.Stdout, c.Stderr = out, out
	setProcessGroup(c)
	c.Cancel = func() error { killTree(c); return nil } // stop what the command started, too
	start := time.Now()
	err := c.Run()
	r := runResult{Command: command, Duration: time.Since(start).Round(10 * time.Millisecond), Output: out.tail(120), Bytes: out.size(), When: start}
	if ctx.Err() == context.DeadlineExceeded {
		r.TimedOut, r.ExitCode = true, -1
	} else if c.ProcessState != nil {
		r.ExitCode = c.ProcessState.ExitCode()
	} else if err != nil {
		r.ExitCode, r.Output = -1, err.Error()
	}
	return l.finishRun(r)
}

// finishRun records a run in the lane's test record.
func (l *lane) finishRun(r runResult) runResult {
	command := r.Command
	st := fmt.Sprintf("exit %d", r.ExitCode)
	if r.TimedOut {
		st = "timed out"
	} else if r.ExitCode == 0 {
		st = ""
	}
	if r.ExitCode != 0 {
		if last := strings.TrimSpace(tailLines(r.Output, 1)); last != "" {
			st += ", " + clip(last, 120)
		}
	}
	l.note("run", "`"+clip(command, 80)+"`", r.ExitCode == 0 && !r.TimedOut, r.Duration, st)
	l.mu.Lock()
	l.lastRun = &r
	l.mu.Unlock()
	return r
}
