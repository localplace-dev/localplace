// pocketport: open a localhost app on your phone. One command, no account,
// no subscription, no cloud. Traffic stays on your own network.
//
//	pocketport 3000                       app on this computer
//	pocketport 192.168.1.20:8080          app on another computer
//	pocketport "http://192.168.1.20:7777/?pp=..."   chain to another pocketport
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
	listenPort := flag.Int("listen", 7777, "port your phone connects to (falls back to a free port if taken)")
	allowAny := flag.Bool("allow-any-network", false, "accept devices outside private network ranges (not recommended)")
	noAuth := flag.Bool("no-auth", false, "disable the secret link (anyone on your network can open it)")
	showVersion := flag.Bool("version", false, "print version")
	flag.Usage = usage
	flag.CommandLine.Parse(flagsFirst(os.Args[1:]))

	if *showVersion {
		fmt.Println("pocketport", version)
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
		fmt.Println("  another pocketport's link    e.g. http://192.168.1.20:7777/?pp=...")
		arg = ask("> ")
	case flag.NArg() == 0:
		usage()
		os.Exit(2)
	}
	t, err := parseTarget(arg)
	if err != nil {
		fatal("%v", err)
	}

	ln, err := listen(*listenPort, t)
	if err != nil {
		fatal("could not open a port for your phone: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	token := ""
	if !*noAuth {
		token = newToken()
	}

	h := newHandler(config{target: t, token: token, lanOnly: !*allowAny, listenPort: port})
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second}

	printBanner(t, port, token)
	if !t.up() {
		if t.local() {
			warn("Nothing is answering on localhost:%d yet. Start your app; pocketport will pick it up.", t.port)
		} else {
			warn("Can't reach %s yet. Check that computer is on and the app is running there.", t)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		fmt.Println("\nStopped. The link no longer works.")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal("%v", err)
	}
}

// flagsFirst moves options in front of the target so both
// "pocketport 3000 -listen 8000" and "pocketport -listen 8000 3000" work.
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
			if (name == "listen") && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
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
	fmt.Fprint(os.Stderr, `pocketport — open a localhost app on your phone.

Usage:
  pocketport <target> [options]

Targets:
  3000                                  app on this computer
  192.168.1.20:8080                     app on another computer
  "http://192.168.1.20:7777/?pp=..."    another pocketport (daisy chain)

Then scan the QR code with your phone.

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

func printBanner(t target, port int, token string) {
	ips := lanAddrs()
	fmt.Printf("\n  pocketport %s — sharing %s with your local network\n", version, t)
	if t.chained() {
		fmt.Println("  (daisy chain: your phone → this computer → that pocketport → its app)")
	} else if !t.local() {
		fmt.Println("  (relay: your phone → this computer → that computer)")
	}
	fmt.Println()
	if len(ips) == 0 {
		warn("This computer doesn't seem to be on a Wi-Fi or wired network. Connect it (a phone hotspot works), then run again.")
		ips = []string{"127.0.0.1"}
	}
	link := func(ip string) string {
		u := fmt.Sprintf("http://%s:%d/", ip, port)
		if token != "" {
			u += "?" + tokenParam + "=" + token
		}
		return u
	}
	printQR(link(ips[0]))
	fmt.Printf("\n  Scan with your phone camera, or open:\n    %s\n", link(ips[0]))
	if len(ips) > 1 {
		fmt.Println("\n  If that doesn't load, try:")
		for _, ip := range ips[1:] {
			fmt.Printf("    %s\n", link(ip))
		}
	}
	fmt.Println("\n  Your phone must be on the same network as this computer.")
	if token != "" {
		fmt.Println("  The link is secret and stops working when you press Ctrl+C.")
		fmt.Println("  To chain another computer through this one, run there:")
		fmt.Printf("    pocketport \"%s\"\n", link(ips[0]))
	} else {
		warn("--no-auth is on: anyone on this network can open your app.")
	}
	if runtime.GOOS == "windows" {
		fmt.Println("  Windows: if a firewall prompt appears, allow \"Private networks\".")
	}
	fmt.Println("\n  Waiting for devices... (Ctrl+C to stop)")
	fmt.Println()
}

func warn(format string, a ...any) {
	fmt.Printf("  ! "+format+"\n", a...)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "pocketport: "+format+"\n", a...)
	if runtime.GOOS == "windows" && isTerminal() {
		ask("Press Enter to close.")
	}
	os.Exit(1)
}
