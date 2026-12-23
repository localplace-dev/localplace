package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"
)

// The command center: what opens when localplace is double-clicked. A small
// control page, served on 127.0.0.1 only, lists the apps on this computer and
// switches sharing on and off. The tray / menu bar icon opens it.
//
// Only this computer can reach the page, and only with the secret in the link
// the icon opens: the page's cookie is HttpOnly and SameSite=Strict, the Host
// header must be 127.0.0.1 (no DNS rebinding), and every change needs a
// custom header, which other websites cannot send without permission.

//go:embed center
var centerFiles embed.FS

// Pro fills these in; nil in the free version.
var (
	proStatus   func() (active bool, msg string)
	proActivate func(key string) (msg string, err error)
	// Sign in with an email: a code is emailed, then the code activates the plan.
	proSignInStart  func(email string) error
	proSignInVerify func(email, code string) (msg string, err error)
	proAccount      func() (email, plan string) // who's signed in, for the header
	proSignOut      func() error
)

// accountURL is where anyone signs in to their Pro or Company plan (and
// downloads Pro, which is a separate app from the free one).
const accountURL = "https://localplace-pro.localplace.workers.dev/account"

// Ports dev servers commonly use, checked to suggest apps to share.
var commonPorts = []int{3000, 3001, 4000, 4200, 4321, 5000, 5173, 5174, 8000, 8080, 8081, 8888, 1313, 19006}

type center struct {
	token string
	port  int
	opts  shareOptions
	quit  chan struct{}

	mu     sync.Mutex
	shares map[int]*share // by the shared app's port
	home   *share         // the phone's own page, when it's on
}

const centerCookie = "localplace_center"

func newCenter() *center {
	return &center{token: newToken() + newToken(), opts: defaultShareOptions(), quit: make(chan struct{}), shares: map[int]*share{}}
}

// url is what the tray icon opens: it carries the secret once.
// open shows the command center: in its own window where there is one
// (macOS, Windows), otherwise in the browser.
func (c *center) open() { c.openAt("") }

// openAt shows the command center at a part of the page: "#signin" opens
// the sign-in box (privvy's Sign in uses it).
func (c *center) openAt(hash string) {
	if !showCenterWindow(c.url() + hash) {
		openURL(c.url() + hash)
	}
}

func (c *center) url() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?t=%s", c.port, c.token)
}

// serve listens on a free 127.0.0.1 port and serves the control page.
func (c *center) serve() (*http.Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	c.port = ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: c, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	go asker.loop(c.quit) // starts agents for new asks, if you turned that on
	return srv, nil
}

func (c *center) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data: http://127.0.0.1:*; connect-src 'self'; frame-src http://127.0.0.1:*; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")

	// Only this computer, by its address: a hostname here means DNS rebinding.
	if r.Host != fmt.Sprintf("127.0.0.1:%d", c.port) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// Lets a second launch recognise a running command center. Reveals nothing.
	if r.URL.Path == "/ping" {
		fmt.Fprint(w, "localplace command center")
		return
	}
	// A second launch asks the running one to show its window (it has the token).
	if r.URL.Path == "/show" && r.Method == http.MethodPost {
		if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("t")), []byte(c.token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Query().Get("signin") == "1" {
			c.openAt("#signin")
		} else {
			c.open()
		}
		fmt.Fprint(w, "ok")
		return
	}
	// The link from the tray icon trades its secret for a cookie, then drops it from the address bar.
	if t := r.URL.Query().Get("t"); t != "" && r.URL.Path == "/" {
		if subtle.ConstantTimeCompare([]byte(t), []byte(c.token)) == 1 {
			http.SetCookie(w, &http.Cookie{Name: centerCookie, Value: c.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if !c.authorized(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `<!doctype html><title>localplace</title><p style="font:16px system-ui;margin:3em">Open the command center from the localplace icon in your menu bar or system tray.</p>`)
		return
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		c.api(w, r)
		return
	}
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		page, _ := centerFiles.ReadFile("center/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, themedHTML(string(page)))
		return
	}
	sub, _ := fs.Sub(centerFiles, "center")
	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
}

func (c *center) authorized(r *http.Request) bool {
	ck, err := r.Cookie(centerCookie)
	return err == nil && subtle.ConstantTimeCompare([]byte(ck.Value), []byte(c.token)) == 1
}

// ---------------------------------------------------------------- API

type deviceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IP       string `json:"ip"`
	LastSeen string `json:"lastSeen"`
}

type shareInfo struct {
	Port    int          `json:"port"`
	Target  string       `json:"target"`
	Links   []string     `json:"links"`
	QR      string       `json:"qr"` // SVG
	AppUp   bool         `json:"appUp"`
	Devices []deviceInfo `json:"devices"`
	Limit   int          `json:"limit"` // paired devices allowed, 0 = no limit
	Notes   []string     `json:"notes"`
}

type stateInfo struct {
	Version      string      `json:"version"`
	Edition      string      `json:"edition"`
	ProActive    bool        `json:"proActive"`
	ProMessage   string      `json:"proMessage"`
	CanActivate  bool        `json:"canActivate"`
	CanSignIn    bool        `json:"canSignIn"`
	AccountEmail string      `json:"accountEmail"`
	AccountPlan  string      `json:"accountPlan"`
	Theme        string      `json:"theme"` // "space" or "classic" (also privvy's)
	AccountURL   string      `json:"accountURL"`
	Shares       []shareInfo `json:"shares"`
	Phone        []phoneApp  `json:"phone"`          // apps with a phone switch, on or off
	Home         *shareInfo  `json:"phoneHome"`      // the phone\'s own page, when it\'s on
	Homes        []homeInfo  `json:"homes"`          // project homes, and projects that could have one
	Power        powerInfo   `json:"power"`          // sleep, which cuts phones off
	Apps         []*appInfo  `json:"apps"`           // every app on this computer
	Waiting      []string    `json:"foldersWaiting"` // macOS is asking whether localplace may read these
	Denied       []string    `json:"foldersDenied"`  // and was told no
	Detected     []int       `json:"detected"`
	StartAtLogin bool        `json:"startAtLogin"`
	LoginSupport bool        `json:"loginSupported"`
	HasPrivvy    bool        `json:"hasPrivvy"`

	Agents    []agentInfo           `json:"agents"`
	Decisions []projectDecisions    `json:"decisions"` // the inbox's Decided list
	Saved     []*savedVersion       `json:"saved"`     // ready versions kept after their agent session
	Asks      []*askItem            `json:"asks"`      // what you asked for, newest first
	Projects  []askProject          `json:"projects"`  // where you can ask
	AskAgent  askAgentInfo          `json:"askAgent"`  // starting an agent for new asks
	Reviewing map[string]reviewInfo `json:"reviewing"` // reviewer runs localplace started, by version id
	Connect   []agentTarget         `json:"connect"`   // AI agents here and whether they have localplace
	Rules     []projectRules        `json:"rules"`     // your rules, per project
	Suggested []ruleSuggestion      `json:"suggested"` // rules agents suggested, waiting for you
	Savings   *savingsInfo          `json:"savings"`
	Devices   []pairedDevice        `json:"devices"`
	Circuit   any                   `json:"circuit"` // Pro: setup and live status
	Limits    limitsInfo            `json:"limits"`
}

func (c *center) api(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		// Other websites can't send this header without a CORS preflight, which we never allow.
		if r.Header.Get("X-Localplace") != "1" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != fmt.Sprintf("http://127.0.0.1:%d", c.port) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}
	var body struct {
		Port    int    `json:"port"`
		ID      string `json:"id"`
		On      bool   `json:"on"`
		Key     string `json:"key"`
		Email   string `json:"email"`
		Code    string `json:"code"`
		Name    string `json:"name"`
		Room    string `json:"room"`
		Text    string `json:"text"`
		Lane    string `json:"lane"`
		Act     string `json:"act"`
		Root    string `json:"root"`
		Review  *bool  `json:"review"`
		Dir     string `json:"dir"`
		Command string `json:"command"`
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 40<<10)).Decode(&body); err != nil {
			apiError(w, "bad request")
			return
		}
	}

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/state":
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/share":
		if err := c.switchPhone(body.Port, true); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/stop":
		c.switchPhone(body.Port, false)
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/phone-home":
		if err := c.switchPhoneHome(body.On); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/home":
		if err := c.homeAct(body.ID, body.Act, body.On); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/phone-home-forget":
		c.forgetPhoneHome(body.ID)
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/privvy":
		c.mu.Lock()
		sh := c.shares[body.Port]
		c.mu.Unlock()
		if sh == nil {
			apiError(w, "That app isn't shared right now.")
			return
		}
		if err := openInPrivvy(sh.cleanURL()); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/lane-privvy":
		// Only ports that belong to a running agent's lane.
		if !lanePort(body.Port) {
			apiError(w, "That lane isn't running anymore.")
			return
		}
		if err := openInPrivvy(fmt.Sprintf("http://localhost:%d/", body.Port)); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/lane-act":
		// The inbox's Pick / Needs work, passed to the agent session that runs the lane.
		if err := laneAct(body.Port, body.Act, body.Text, body.On); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/ask":
		if _, err := newAsk(body.Root, body.Text); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/rule-add":
		if !knownProject(body.Root) {
			apiError(w, "pick a project")
			return
		}
		if err := addRule(body.Root, body.Text); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/rule-remove":
		if !knownProject(body.Root) {
			apiError(w, "unknown project")
			return
		}
		if err := removeRule(body.Root, body.Text); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/rule-answer":
		if err := answerSuggestion(body.ID, body.On); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodGet && r.URL.Path == "/api/map":
		q := r.URL.Query()
		if id := q.Get("id"); id != "" && !validVersionID(id) {
			http.NotFound(w, r)
			return
		}
		page, err := drawingsPage(q.Get("lane"), q.Get("id"))
		if err != nil {
			page = []byte("<!doctype html><meta charset=utf-8><p style='font:15px Arial;padding:30px'>" + html.EscapeString(err.Error()) + "</p>")
		}
		// The map is a plain page: its own styles and pictures, no scripts.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'self'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	case r.Method == http.MethodGet && r.URL.Path == "/api/version-shot":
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
		w.Header().Set("Content-Type", "image/png")
		w.Write(b)
	case r.Method == http.MethodPost && r.URL.Path == "/api/connect":
		if _, err := connectAgent(body.Name, !body.On); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/ask-agent":
		rc := loadRunner()
		if body.Review != nil { // the reviewer switch alone
			rc.Review = *body.Review
		} else {
			rc.On, rc.Command = body.On, body.Text
		}
		if body.Act != "" {
			rc.Agent = body.Act
		}
		if err := saveRunner(rc); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/ask-run":
		if err := asker.start(body.ID); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/ask-stop":
		asker.stop(body.ID)
		writeJSON(w, c.state())
	case r.Method == http.MethodGet && r.URL.Path == "/api/review-log":
		text, err := reviewLog(r.URL.Query().Get("id"))
		if err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, map[string]string{"log": text})
	case r.Method == http.MethodPost && r.URL.Path == "/api/review-stop":
		asker.stop("review:" + body.ID)
		writeJSON(w, c.state())
	case r.Method == http.MethodGet && r.URL.Path == "/api/ask-log":
		text, err := askLog(r.URL.Query().Get("id"))
		if err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, map[string]string{"log": text})
	case r.Method == http.MethodPost && r.URL.Path == "/api/ask-cancel":
		asker.stop(body.ID)
		if _, err := updateAsk(body.ID, func(a *askItem) error {
			if a.Status != "done" {
				a.Status = "cancelled"
			}
			return nil
		}); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/version-start":
		// A saved version, started by the app in its own lane to try.
		l, err := appVersions.start(body.ID)
		if err != nil {
			apiError(w, err.Error())
			return
		}
		if body.On && privvyPath() != "" {
			openInPrivvy(fmt.Sprintf("http://localhost:%d/", l.Port))
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/version-stop":
		appVersions.stop(body.ID)
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/version-act":
		if body.Act != "pick" && body.Act != "needs-work" {
			apiError(w, "unknown action")
			return
		}
		root := ""
		if v, err := loadVersion(body.ID); err == nil {
			root = v.Root
		}
		if err := decideSaved(body.ID, body.Act == "pick", body.Text); err != nil {
			apiError(w, err.Error())
			return
		}
		if body.On && root != "" && strings.TrimSpace(body.Text) != "" {
			addRule(root, body.Text)
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/forget":
		c.forget(body.Port, body.ID)
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/login":
		if err := setStartAtLogin(body.On); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/activate":
		if proActivate == nil {
			apiError(w, "This is the free version. Download localplace Pro to activate a license.")
			return
		}
		if _, err := proActivate(body.Key); err != nil {
			apiError(w, err.Error())
			return
		}
		c.restartAll() // so running shares pick up Pro features
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/signin/start":
		if proSignInStart == nil {
			apiError(w, "This is the open-source build, without sign-in. Install the localplace app from localplace.dev/#install and sign in there.")
			return
		}
		if err := proSignInStart(body.Email); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/signin/verify":
		if proSignInVerify == nil {
			apiError(w, "This is the free version.")
			return
		}
		if _, err := proSignInVerify(body.Email, body.Code); err != nil {
			apiError(w, err.Error())
			return
		}
		c.restartAll() // so running shares pick up Pro features
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/signout":
		if proSignOut == nil {
			apiError(w, "Nothing to sign out of in this build.")
			return
		}
		if err := proSignOut(); err != nil {
			apiError(w, err.Error())
			return
		}
		c.restartAll() // running shares go back to the free limits
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/theme":
		if err := setUITheme(body.Name); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/app":
		id := body.ID
		var err error
		switch body.Act {
		case "start":
			err = runApp(id, false)
		case "stop":
			err = stopApp(id)
		case "restart":
			if err = stopApp(id); err == nil {
				err = runApp(id, false)
			}
		case "save":
			if id, err = saveApp(id, body.Dir, body.Command, body.Port); err == nil && body.On {
				err = runApp(id, false)
			}
		case "keep":
			err = keepApp(id, body.On)
		case "forget":
			err = forgetApp(id)
		default:
			err = errors.New("unknown action")
		}
		if err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/app-open":
		a := findApp(body.ID)
		if a == nil || a.Status != "up" {
			apiError(w, "That app isn't running right now.")
			return
		}
		if err := openOnDesk(a); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/app-fix":
		if err := askToFix(body.ID, body.Text); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case r.Method == http.MethodPost && r.URL.Path == "/api/app-guess":
		dir := strings.TrimSpace(body.Dir)
		if !filepath.IsAbs(dir) {
			writeJSON(w, appGuess{})
			return
		}
		writeJSON(w, suggestCommand(dir, 0))
	case r.Method == http.MethodGet && r.URL.Path == "/api/app-log":
		id := r.URL.Query().Get("id")
		if recs, err := readApps(); err != nil || recs[id] == nil { // only apps on the list, never a path
			apiError(w, "No log for that app.")
			return
		}
		writeJSON(w, map[string]string{"log": appLogText(id, 400)})
	case r.Method == http.MethodPost && r.URL.Path == "/api/sleep-seen":
		if err := dismissSleep(); err != nil {
			apiError(w, err.Error())
			return
		}
		writeJSON(w, c.state())
	case strings.HasPrefix(r.URL.Path, "/api/talk"):
		talkAPI(w, r, body.Name, body.Room, body.Text, body.Code, body.Lane)
	case r.Method == http.MethodPost && r.URL.Path == "/api/quit":
		writeJSON(w, map[string]bool{"ok": true})
		go c.shutdown()
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (c *center) start(port int) error {
	t, err := parseTarget(strconv.Itoa(port))
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.shares[port]; ok {
		return nil
	}
	if port == c.port {
		return errors.New("that's the command center's own port")
	}
	s, err := startShare(t, c.opts)
	if err != nil {
		return err
	}
	c.shares[port] = s
	go func() {
		<-s.done
		c.mu.Lock()
		if c.shares[port] == s {
			delete(c.shares, port)
		}
		c.mu.Unlock()
	}()
	return nil
}

func (c *center) stop(port int) {
	c.mu.Lock()
	s := c.shares[port]
	delete(c.shares, port)
	c.mu.Unlock()
	if s != nil {
		s.Stop()
	}
}

// restartAll stops and starts every running share. Paired devices are
// remembered, so phones reconnect on the same address.
func (c *center) restartAll() {
	c.mu.Lock()
	ports := make([]int, 0, len(c.shares))
	for p := range c.shares {
		ports = append(ports, p)
	}
	c.mu.Unlock()
	for _, p := range ports {
		c.stop(p)
		c.start(p)
	}
	c.mu.Lock()
	home := c.home != nil
	c.mu.Unlock()
	if home {
		c.stopPhoneHome()
		c.startPhoneHome()
	}
}

func (c *center) forget(port int, id string) {
	c.mu.Lock()
	s := c.shares[port]
	c.mu.Unlock()
	if id == "" {
		return
	}
	if s != nil && s.a.state != nil {
		s.a.state.forget(id) // a running share: its live state
		return
	}
	for _, st := range savedShares() { // not running: its saved file
		if st.Port == port {
			st.forget(id)
		}
	}
}

func (c *center) shutdown() {
	asker.stopAll()       // agents started for asks
	appVersions.stopAll() // saved versions the app started to try
	c.mu.Lock()
	all := make([]*share, 0, len(c.shares))
	for _, s := range c.shares {
		all = append(all, s)
	}
	c.shares = map[int]*share{}
	if c.home != nil {
		all = append(all, c.home)
		c.home = nil
	}
	c.mu.Unlock()
	for _, s := range all {
		s.Stop()
	}
	select {
	case <-c.quit:
	default:
		close(c.quit)
	}
}

// running reports how many apps are being shared, for the tray.
func (c *center) running() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.shares)
}

func (c *center) state() stateInfo {
	out := stateInfo{Version: version, Edition: edition, CanActivate: proActivate != nil, CanSignIn: proSignInStart != nil, AccountURL: accountURL,
		StartAtLogin: startAtLogin(), LoginSupport: loginSupported(), HasPrivvy: privvyPath() != ""}
	if proStatus != nil {
		out.ProActive, out.ProMessage = proStatus()
		if out.ProActive && proAccount != nil {
			out.AccountEmail, out.AccountPlan = proAccount()
		}
	}
	out.Agents, out.Savings, out.Devices = agents(), savingsSummary(), pairedDevices()
	dirs := []string{}
	for _, a := range out.Agents {
		for _, l := range a.Lanes {
			dirs = append(dirs, l.Root)
		}
		dirs = append(dirs, a.Dir)
	}
	for _, v := range savedVersions() {
		dirs = append(dirs, v.Root)
	}
	ready := []string{}
	for _, d := range dirs {
		if d == "" || folderReady(d) {
			ready = append(ready, d)
		}
	}
	dirs = ready
	out.Decisions = inboxDecisions(dirs)
	out.Saved = inboxSaved(out.Agents)
	out.Asks, out.Projects = inboxAsks(out.Agents, dirs)
	out.Connect = agentTargets()
	out.Rules = []projectRules{}
	for _, p := range out.Projects {
		out.Rules = append(out.Rules, projectRules{Project: p.Name, Root: p.Root, Rules: readRules(p.Root)})
	}
	out.Suggested = loadSuggestions()
	rc := loadRunner()
	out.AskAgent = askAgentInfo{On: rc.On, Command: rc.Command, Agent: rc.Agent, Claude: claudePath() != "", Review: rc.Review}
	out.Reviewing = reviewRunsFor()
	out.Limits = limitsInfo{Lanes: laneLimit(), Privvy: privvyLimit(), Look: lookLimit()}
	if proCircuitInfo != nil {
		out.Circuit = proCircuitInfo()
	}

	c.mu.Lock()
	shares := make([]*share, 0, len(c.shares))
	ports := make([]int, 0, len(c.shares))
	for p, s := range c.shares {
		shares = append(shares, s)
		ports = append(ports, p)
	}
	c.mu.Unlock()

	shared := map[int]bool{}
	for i, s := range shares {
		shared[ports[i]] = true
		links := s.links()
		info := shareInfo{Port: ports[i], Target: s.a.target.String(), Links: links, QR: qrSVG(links[0]),
			AppUp: s.a.target.up(), Limit: s.a.h.hooks.maxDevices, Notes: s.a.bannerExtras, Devices: []deviceInfo{}}
		if st := s.a.state; st != nil {
			for _, d := range st.devices() {
				info.Devices = append(info.Devices, deviceInfo{ID: d.ID, Name: d.Name, IP: d.IP, LastSeen: d.LastSeen.Format("Jan 2 15:04")})
			}
		}
		out.Shares = append(out.Shares, info)
	}
	out.Theme = uiTheme()
	sort.Slice(out.Shares, func(i, j int) bool {
		return out.Shares[i].Port < out.Shares[j].Port
	})

	// Suggest apps that are running but not shared yet. Skip our own ports.
	ours := map[int]bool{c.port: true}
	for _, s := range shares {
		ours[s.a.port] = true
	}
	out.Phone = c.phoneApps()
	out.Home = c.phoneHomeShare()
	out.Power = powerNow(time.Now())
	out.Apps = listApps()
	roots := []string{}
	for _, p := range out.Projects {
		roots = append(roots, p.Root)
	}
	for _, a := range out.Apps {
		if !a.Leftover && !a.Service {
			roots = append(roots, a.root)
		}
	}
	out.Homes = homesInfo(roots)
	out.Waiting, out.Denied = folderNews()
	known := map[int]bool{}
	for _, a := range out.Phone {
		known[a.Port] = true
	}
	out.Detected = []int{}
	for _, p := range detectPorts(commonPorts) {
		if !shared[p] && !ours[p] && !known[p] {
			out.Detected = append(out.Detected, p)
		}
	}
	return out
}

// detectPorts returns the ports with something listening on this computer.
func detectPorts(ports []int) []int {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var found []int
	for _, p := range ports {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			defer cancel()
			if c, err := (target{scheme: "http", host: "localhost", port: p}).dial(ctx); err == nil {
				c.Close()
				if isAirPlay(p) {
					return
				}
				mu.Lock()
				found = append(found, p)
				mu.Unlock()
			}
		}(p)
	}
	wg.Wait()
	sort.Ints(found)
	return found
}

// isAirPlay spots macOS's AirPlay Receiver, which listens on port 5000 (and
// 7000) and isn't anyone's dev server.
func isAirPlay(port int) bool {
	cl := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := cl.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		return false
	}
	resp.Body.Close()
	s := resp.Header.Get("Server")
	return strings.Contains(s, "AirTunes") || strings.Contains(s, "AirPlay")
}

// qrSVG draws a QR code as an SVG with a white quiet zone.
func qrSVG(text string) string {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	n, q := code.Size, 2
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="100%%" height="100%%" fill="#fff"/><path fill="#111" d="`, n+2*q, n+2*q)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+q, y+q)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}

// ---------------------------------------------------------------- running it

// centerInfo is saved while the command center runs, so a second launch
// opens the running one instead of starting another.
type centerInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

func centerInfoPath() string { return filepath.Join(configDir(), "command-center.json") }

// alreadyRunning opens the existing command center, if there is one.
func alreadyRunning() bool { return alreadyRunningAt("") }

func alreadyRunningAt(hash string) bool {
	b, err := os.ReadFile(centerInfoPath())
	if err != nil {
		return false
	}
	var ci centerInfo
	if json.Unmarshal(b, &ci) != nil || ci.Port == 0 {
		return false
	}
	cl := &http.Client{Timeout: time.Second}
	resp, err := cl.Get(fmt.Sprintf("http://127.0.0.1:%d/ping", ci.Port))
	if err != nil {
		return false
	}
	b, _ = io.ReadAll(io.LimitReader(resp.Body, 64))
	resp.Body.Close()
	if string(b) != "localplace command center" {
		return false
	}
	show := fmt.Sprintf("http://127.0.0.1:%d/show?t=%s", ci.Port, ci.Token)
	if hash == "#signin" {
		show += "&signin=1"
	}
	allowForeground()
	if resp, err := cl.Post(show, "text/plain", nil); err == nil && resp.StatusCode == http.StatusOK {
		resp.Body.Close()
		return true
	}
	openURL(fmt.Sprintf("http://127.0.0.1:%d/?t=%s%s", ci.Port, ci.Token, hash))
	return true
}

// runCommandCenter starts the command center and its tray icon.
func runCommandCenter(args ...string) {
	background, hash := false, ""
	for _, a := range args {
		switch a {
		case "--background", "-background":
			background = true
		case "--signin", "-signin":
			hash = "#signin"
		}
	}
	if !background && alreadyRunningAt(hash) {
		return
	}
	gateFolders.Store(true)
	c := newCenter()
	srv, err := c.serve()
	if err != nil {
		fatal("could not start the command center: %v", err)
	}
	os.MkdirAll(configDir(), 0o700)
	if b, err := json.Marshal(centerInfo{Port: c.port, Token: c.token, PID: os.Getpid()}); err == nil {
		os.WriteFile(centerInfoPath(), b, 0o600)
	}
	defer os.Remove(centerInfoPath())
	c.restorePhones() // apps you left on for your phone
	go watchSleep(c.quit)
	go watchApps(c.quit)
	go watchHomes(c.quit)

	if !background {
		c.openAt(hash)
	}
	fmt.Printf("localplace command center: %s\n", c.url())
	runTray(c) // blocks until Quit
	c.shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}

func init() {
	subcommands["app"] = func(args []string) { runCommandCenter(args...) }
}

// openURL opens a link in the default browser.
func openURL(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	cmd.Start()
}

// laneAct sends a pick or "needs work" (with why) for the lane on port to
// the agent session that runs it, through that lane's panel.
func laneAct(port int, act, why string, rule bool) error {
	if act != "pick" && act != "needs-work" {
		return errors.New("unknown action")
	}
	for _, a := range agents() {
		for _, l := range a.Lanes {
			if l.Port != port || l.Panel == "" {
				continue
			}
			u, err := url.Parse(l.Panel)
			if err != nil || u.Hostname() != "127.0.0.1" {
				return errors.New("that version's panel isn't on this computer")
			}
			u.Path += "/act"
			b, _ := json.Marshal(map[string]string{"action": act, "text": why})
			req, _ := http.NewRequest(http.MethodPost, u.String(), strings.NewReader(string(b)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Localplace", "1")
			res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
			if err != nil {
				return errors.New("couldn't reach the agent session for that version")
			}
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				return errors.New("that version has stopped")
			}
			if rule && strings.TrimSpace(why) != "" && l.Root != "" {
				addRule(l.Root, why) // "make this a rule": your reason, for every version after
			}
			return nil
		}
	}
	return errors.New("that version isn't running anymore")
}

type askAgentInfo struct {
	On      bool   `json:"on"`
	Command string `json:"command"`
	Agent   string `json:"agent"`
	Claude  bool   `json:"claude"` // Claude Code is installed
	Review  bool   `json:"review"` // start a reviewer for each version that lands in the inbox
}

type projectRules struct {
	Project string   `json:"project"`
	Root    string   `json:"root"`
	Rules   []string `json:"rules"`
}

// knownProject: rules are only written into projects localplace knows.
func knownProject(root string) bool {
	if root == "" {
		return false
	}
	root = filepath.Clean(root)
	for _, a := range agents() {
		if filepath.Clean(rootOf(a.Dir)) == root {
			return true
		}
		for _, l := range a.Lanes {
			if filepath.Clean(l.Root) == root {
				return true
			}
		}
	}
	for _, v := range savedVersions() {
		if filepath.Clean(v.Root) == root {
			return true
		}
	}
	for _, a := range allAsks() {
		if filepath.Clean(a.Root) == root {
			return true
		}
	}
	return false
}
