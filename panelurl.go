package main

// localplace panel-url <port>: the lane sidebar (Talk and Lane) for the lane
// on that port, from whichever agent session runs it. privvy asks this when a
// tab shows a page on localhost, to put the sidebar beside it. Prints nothing
// (exit 1) when no lane is on that port.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func init() {
	subcommands["panel-url"] = func(args []string) {
		port := 0
		if len(args) == 1 {
			port, _ = strconv.Atoi(args[0])
		}
		if port <= 0 || port > 65535 {
			fmt.Fprintln(os.Stderr, "usage: localplace panel-url <port>")
			os.Exit(2)
		}
		if p := lanePanelURL(port); p != "" {
			fmt.Println(p)
			return
		}
		os.Exit(1)
	}
}

func lanePanelURL(port int) string {
	for _, raw := range readLive("agent") {
		var f struct {
			Dash string `json:"dash"`
		}
		if json.Unmarshal(raw, &f) != nil || !strings.Contains(f.Dash, "/ws/dash?") {
			continue
		}
		state := strings.Replace(f.Dash, "/ws/dash?", "/ws/state?", 1)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, state, nil)
		res, err := dashClient.Do(req)
		if err != nil {
			cancel()
			continue
		}
		var d struct{ Tabs []wsTab }
		json.NewDecoder(res.Body).Decode(&d)
		res.Body.Close()
		cancel()
		for _, t := range d.Tabs {
			u, err := url.Parse(t.URL)
			if err == nil && u.Port() == strconv.Itoa(port) && strings.Contains(t.Panel, "/ws/panel/") {
				return t.Panel
			}
		}
	}
	return ""
}
