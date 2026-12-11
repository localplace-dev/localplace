// localplace: open a localhost app on your phone. One command, no account,
// no subscription, no cloud. Traffic stays on your own network.
//
//	localplace 3000                       app on this computer
//	localplace 192.168.1.20:8080          app on another computer
//	localplace "http://192.168.1.20:7777/?pp=..."   chain to another localplace
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sort"
	"strings"
	"time"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 {
		if cmd, ok := subcommands[os.Args[1]]; ok {
			cmd(os.Args[2:])
			return
		}
	}

	listenPort := flag.Int("listen", 7777, "port your phone connects to (falls back to a free port if taken)")
	fresh := flag.Bool("fresh", false, "don't remember anything: new link, nothing saved")
	allowAny := flag.Bool("allow-any-network", false, "accept devices outside private network ranges (not recommended)")
	noAuth := flag.Bool("no-auth", false, "disable pairing (anyone on your network can open it)")
	showVersion := flag.Bool("version", false, "print version")
	flag.Usage = usage
	flag.CommandLine.Parse(flagsFirst(os.Args[1:]))

	if *showVersion {
		fmt.Printf("localplace %s (%s)\n", version, edition)
		return
	}
	arg := flag.Arg(0)
	switch {
	case flag.NArg() > 1:
		usage()
		os.Exit(2)
	case flag.NArg() == 0 && isTerminal():
		// Double-clicked, or run with no arguments: just ask.
		fmt.Println("What do you want to open on your phone?")
		fmt.Println("  a port on this computer      e.g. 3000")
		fmt.Println("  another computer's app       e.g. 192.168.1.20:8080")
		fmt.Println("  another localplace's link    e.g. http://192.168.1.20:7777/?pp=...")
		arg = ask("> ")
	case flag.NArg() == 0:
		usage()
		os.Exit(2)
	}
	t, err := parseTarget(arg)
	if err != nil {
		fatal("%v", err)
	}

	var st *state
	if !*noAuth {
		st = loadState(t, *fresh)
	}
	// Reuse last time's port so bookmarks keep working, unless -listen was given.
	want := *listenPort
	explicit := false
	flag.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "listen" })
	if st != nil && st.Port != 0 && !explicit {
		want = st.Port
	}
	ln, err := listen(want, t)
	if err != nil {
		fatal("could not open a port for your phone: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if st != nil {
		st.Port = port
		st.save()
	}

	a := &app{
		target: t, state: st, port: port, ips: lanAddrs(),
		h: newHandler(config{target: t, state: st, lanOnly: !*allowAny, listenPort: port}),
	}
	a.link = func(ip string) string {
		u := fmt.Sprintf("http://%s:%d/", ip, port)
		if st != nil {
			u += "?" + tokenParam + "=" + st.pairingSecret()
		}
		return u
	}
	for _, setup := range proSetup {
		setup(a)
	}
	if a.wrapListener != nil {
		ln = a.wrapListener(ln)
	}
	srv := &http.Server{Handler: a.h, ReadHeaderTimeout: 15 * time.Second}

	a.printBanner()
	if !t.up() {
		if t.local() {
			warn("Nothing is answering on localhost:%d yet. Start your app; localplace will pick it up.", t.port)
		} else {
			warn("Can't reach %s yet. Check that computer is on and the app is running there.", t)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		if st != nil {
			st.save()
		}
		if st != nil && st.path != "" {
			fmt.Println("\nStopped. Paired devices reconnect next time; \"localplace forget all\" unpairs them.")
		} else {
			fmt.Println("\nStopped. The link no longer works.")
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal("%v", err)
	}
}

// flagsFirst moves options in front of the target so both
// "localplace 3000 -listen 8000" and "localplace -listen 8000 3000" work.
func flagsFirst(args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && takesValue(name) && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
}

// takesValue reports whether option name needs a value after it ("-listen
// 8000"), as opposed to a switch ("-fresh").
func takesValue(name string) bool {
	f := flag.CommandLine.Lookup(name)
	if f == nil {
		return false
	}
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !(ok && b.IsBoolFlag())
}

func isTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func ask(prompt string) string {
	fmt.Print(prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line)
}

func usage() {
	fmt.Fprint(os.Stderr, `localplace — open a localhost app on your phone.

Usage:
  localplace <target> [options]

Targets:
  3000                                  app on this computer
  192.168.1.20:8080                     app on another computer
  "http://192.168.1.20:7777/?pp=..."    another localplace (daisy chain)

Then scan the QR code with your phone. Paired devices are remembered, so
next time they reconnect without scanning.

Commands:
  localplace devices          list paired devices
  localplace forget <id|all>  unpair a device, or everything

Options:
`)
	flag.PrintDefaults()
}

// listen opens want on all interfaces, or any free port if that one is
// taken (or is the port of the local app being shared).
func listen(want int, t target) (net.Listener, error) {
	if !(t.local() && want == t.port) {
		if ln, err := net.Listen("tcp", fmt.Sprintf(":%d", want)); err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp", ":0")
}

func newToken() string {
	b := make([]byte, 15) // 120 bits
	if _, err := rand.Read(b); err != nil {
		fatal("no randomness available: %v", err)
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// ---------------------------------------------------------------- output

func lanAddrs() []string {
	type cand struct {
		ip    string
		score int
	}
	var out []cand
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(ifc.Name)
		score := 0
		for _, bad := range []string{"docker", "veth", "br-", "vbox", "vmnet", "virtual", "wsl", "hyper-v", "utun", "tun", "tap", "zt", "tailscale", "awdl", "llw", "bridge"} {
			if strings.Contains(name, bad) {
				score -= 10
			}
		}
		for _, good := range []string{"wi-fi", "wifi", "wlan", "wlp", "en0", "ethernet", "eth", "enp"} {
			if strings.Contains(name, good) {
				score += 5
			}
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.To4() == nil || !ipn.IP.IsPrivate() {
				continue
			}
			s := score
			if strings.HasPrefix(ipn.IP.String(), "192.168.") {
				s += 2
			}
			out = append(out, cand{ipn.IP.String(), s})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	ips := make([]string, len(out))
	for i, c := range out {
		ips[i] = c.ip
	}
	return ips
}

func (a *app) printBanner() {
	t, st := a.target, a.state
	ips := a.ips
	ed := ""
	if edition != "free" {
		ed = " " + edition
	}
	fmt.Printf("\n  localplace%s %s — sharing %s with your local network\n", ed, version, t)
	if t.chained() {
		fmt.Println("  (daisy chain: your phone → this computer → that localplace → its app)")
	} else if !t.local() {
		fmt.Println("  (relay: your phone → this computer → that computer)")
	}
	fmt.Println()
	if len(ips) == 0 {
		warn("This computer doesn't seem to be on a Wi-Fi or wired network. Connect it (a phone hotspot works), then run again.")
		ips = []string{"127.0.0.1"}
	}
	a.printLink(ips)
	fmt.Println("\n  Your phone must be on the same network as this computer.")
	switch {
	case st == nil:
		warn("--no-auth is on: anyone on this network can open your app.")
	case st.path == "":
		fmt.Println("  --fresh: nothing is saved; the link stops working when you press Ctrl+C.")
	default:
		if n := st.deviceCount(); n > 0 {
			fmt.Printf("  %d paired device(s) can reconnect without scanning.\n", n)
		}
	}
	if st != nil {
		fmt.Println("  To chain another computer through this one, run there:")
		fmt.Printf("    localplace \"%s\"\n", plainLink(ips[0], a.port, st.pairingSecret()))
	}
	for _, l := range a.bannerExtras {
		fmt.Println("  " + l)
	}
	if runtime.GOOS == "windows" {
		fmt.Println("  Windows: if a firewall prompt appears, allow \"Private networks\".")
	}
	fmt.Println("\n  Waiting for devices... (Ctrl+C to stop)")
	fmt.Println()
}

// printLink prints the QR code and links. Pro calls it again after
// replacing the link.
func (a *app) printLink(ips []string) {
	printQR(a.link(ips[0]))
	fmt.Printf("\n  Scan with your phone camera, or open:\n    %s\n", a.link(ips[0]))
	if len(ips) > 1 {
		fmt.Println("\n  If that doesn't load, try:")
		for _, ip := range ips[1:] {
			fmt.Printf("    %s\n", a.link(ip))
		}
	}
}

func plainLink(ip string, port int, secret string) string {
	return fmt.Sprintf("http://%s:%d/?%s=%s", ip, port, tokenParam, secret)
}

func warn(format string, a ...any) {
	fmt.Printf("  ! "+format+"\n", a...)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "localplace: "+format+"\n", a...)
	if runtime.GOOS == "windows" && isTerminal() {
		ask("Press Enter to close.")
	}
	os.Exit(1)
}
