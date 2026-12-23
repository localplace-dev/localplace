<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img src="assets/logo.svg" width="160" alt="localplace logo: an @ whose tail loops back as an arrow, with 127.0.0.1 inside">
  </picture>
</p>

<h1 align="center">localplace</h1>

<p align="center"><i>We're always @ localplace.</i></p>

**Open the app running on your computer's `localhost` on your phone. One command. Free, no account, no cloud.**

```
localplace 3000
```

Scan the QR code with your phone camera and your app opens. Traffic goes straight from your computer to your phone over your own Wi-Fi, and nothing passes through anyone else's server.

```
  localplace — sharing localhost:3000 with your local network

  ██████████████████████████████
  ██ ▄▄▄▄▄ █▀▄█▀ ▀▄█ ▄▄▄▄▄ ██
  ██ █   █ █▄▀ ▄▀▀ █ █   █ ██      ← scan this
  ██ █▄▄▄█ █ ▄▀█▀▄██ █▄▄▄█ ██
  ...

  Scan with your phone camera, or open:
    http://192.168.1.42:7777/?pp=k3j9x...

  21:04:12  device connected: 192.168.1.50 (iPhone)
```

## Why

Getting `localhost` onto your phone normally means changing your server to listen on `0.0.0.0`, looking up your IP address, fighting your framework's "invalid host" check, and opening your whole app to everyone on the Wi-Fi. Tunnel services fix that, but they send your traffic through their cloud and usually want an account or a subscription.

localplace does all of that for you, on your own network:

- **No changes to your app.** Keep it on `localhost`, and localplace forwards to it. It also works when the app only listens on IPv6 `::1`, which Node 17+ does on many systems.
- **Works with dev servers.** Vite, Next.js, Create React App, Django, Rails, Flask and others, including hot reload over WebSockets. Requests look like they come from `localhost`, so host checks don't block your phone.
- **Remembers your phone.** Pair once; next time it reconnects without scanning, on the same address, so bookmarks keep working. `localplace devices` lists it and `localplace forget <id>` unpairs it.
- **Test before prod.** Whatever is running on your computer right now is what your phone sees: switch branches and refresh. Run two versions side by side with `localplace 3000` and `localplace 3001`.
- **Private by default.** See [Security](#security).
- **One small file.** No installer, no runtime, no dependencies.

## Free and Pro

The free version is open source (MIT) and does one thing well: **this computer + one phone**, per app.

[localplace Pro](https://localplace.dev/pro/) ($3/month, or Company plans) adds:

- **More devices**: pair as many phones and tablets as you like.
- **Other computers**: `localplace 192.168.1.20:8080` shares an app on a Raspberry Pi, a NAS or a second laptop.
- **Daisy chaining**: phone → laptop → desktop → app, across Windows, Mac and Linux, each hop locked.
- **Shield**: link and device keys re-randomize on a timer, guessers get blocked, lockdown mode.
- **Trusted HTTPS on phones**: camera, microphone, installable web apps and other secure-only features.

Pro checks its license on your computer. A subscription key renews itself shortly before it runs out by sending only the key to the license server: no usage data, no device or network details. The free version doesn't connect anywhere by itself; the one thing that does is a project home, if you turn it on: it asks your own git host whether it's in step.

## Download

Get the file for your computer from the [Releases page](../../releases/latest):

| Computer | File |
|---|---|
| Mac | `localplace-macos.zip` (menu bar app, Apple Silicon and Intel) |
| Windows | `localplace-windows-amd64.exe` (or `-arm64`) |
| Linux | `localplace-linux-amd64` (or `-arm64`, e.g. for a Raspberry Pi) |

The Mac file can show up a few hours after the others, when GitHub has a Mac free to build it. This
always has the newest version: `curl -fsSL https://localplace.dev/install.sh | sh`

**Mac:** unzip, drag **localplace** to Applications and open it. The first time, macOS may say it can't verify the app: right-click it, choose **Open**, then **Open** again. An @ icon appears in your menu bar.

**Windows:** double-click the file. An @ icon appears in the system tray. If a firewall prompt appears, allow **Private networks**.

**Linux:** run `./localplace-linux-amd64` (after `chmod +x`). The icon shows in the system tray on desktops that have one.

### The command center

Opening localplace without anything after it (double-click, or just `localplace`) starts the **command center**: a menu bar / tray icon and a small page that

- finds the dev servers running on this computer and shares one with a click,
- lists **every app on your computer** (Apps): its folder, port, git branch, whether it's up, and why
  it crashed. It finds them by itself. Tell it once how an app starts and it can start, stop and
  restart it, show its log and keep it running, even after a restart. It also points out servers left
  running in temporary folders and apps that anyone on your Wi-Fi can open (finding apps by
  themselves needs `lsof`, so macOS and most Linux; on Windows, add them by hand). **Open** shows the
  app in privvy with its live server log and its page's errors (crashes, console errors, failed
  requests) beside it, and **Ask an agent to fix it** hands both to your agent as an ask, with the
  values from your .env files hidden; the fix comes back to your Inbox as a version to try (the side
  panel is macOS only; elsewhere Open shows the app alone),
- has a **phone switch** for each app you've shown on a phone, in the menu bar and on the
  Phone page: turn it on and your paired phone reconnects, turn it off and it stops. Apps you
  leave on come back on by themselves when localplace starts again (after a restart, or at
  login),
- puts **your Inbox on your phone** (Phone page, off until you turn it on): scan its code to see the
  versions waiting for you and how your apps are doing, pick a version or send it back with a reason
  from a list, start or restart an app, or ask an agent to fix it. It works on the same network, only
  for the phone that scanned it. The phone can't type anything to an agent, merge, stop or delete,
- keeps **project homes** (Apps page, or `localplace home on` in a project; off until you turn one on):
  the main copy of a project's git history on this computer. Every branch is copied there within
  seconds of a commit, other checkouts clone from it and push to it without the internet, and a commit
  that a branch loses (amended, reset, deleted) is kept for 30 days: `localplace home kept`. It says
  whether GitHub is in step and sends your main branch when you press Send, or by itself if you tick
  that: a normal push, never forced, no other branches, no tags, and not when a new file looks like it
  holds keys. It holds commits, not uncommitted work, and it's on the same disk as your project, so
  GitHub or a backup is still what survives losing the computer. Large files stored with Git LFS
  aren't copied,
- shows the QR code and links,
- shows the **AI agents** using localplace: each lane (version) they're trying, what passed and
  failed, and its test record, with **Open in privvy**,
- shows what localplace did for your agent (the same numbers as `localplace savings`),
- lists every paired phone, with **Forget**,
- shows Circuit's status (Pro),
- can start localplace at login, and shows your license.

The page only answers on this computer (127.0.0.1), behind a secret in the link the icon opens.

### In a terminal

Everything also works from a terminal, exactly as before:

```sh
localplace 3000
```

On a Mac the terminal version is `localplace-macos-arm64` (or `-amd64`); run `chmod +x` on it first.

**With Go installed:** `go install localplace.dev@latest`

**Check your download (optional):** every release file is built by GitHub Actions and signed. With the [GitHub CLI](https://cli.github.com):
```sh
gh attestation verify localplace-macos-arm64 --repo localplace-dev/localplace
```
To report a security problem, see [SECURITY.md](SECURITY.md).

## Usage

```
localplace                    open the command center (menu bar / tray)
localplace <target> [options]

Target:
  3000                    the port of an app on this computer

  -listen 7777            port your phone connects to (picks a free one if taken)
  -fresh                  remember nothing: new link, nothing saved, dies on Ctrl+C
  -privvy                 also open the app in a clean privvy window
  -no-auth                skip pairing (anyone on the Wi-Fi can open it)
  -allow-any-network      accept devices outside private network ranges
  -version                print version

Commands:
  localplace devices            list paired devices
  localplace forget <id|all>    unpair one device, or everything
  localplace connect            give every AI agent here localplace's tools (below)
  localplace mcp                MCP server for AI coding agents (below)
  localplace savings            what localplace did for your agent (kept on this computer)
  localplace checks             run your project's checks on this computer (local CI, below)
```

**From your AI agent (MCP).** `localplace mcp` is a Model Context Protocol server, so a coding
agent can put your app on your phone and test versions against each other. Connect every agent
on your computer in one go (Claude Code, Claude Desktop, Codex, Cursor, Gemini CLI, VS Code,
Windsurf), or from the app's Settings:

```
localplace connect
```

It shows what it found and asks first; settings files keep everything else, with a backup next to
them. `--list` shows status, `--only cursor,codex` picks agents, `--remove` takes it out. By hand
for Claude Code: `claude mcp add localplace -- localplace mcp`. Any other agent: run
`localplace mcp` as a stdio MCP server. Tools:

| Tool | What it does |
|---|---|
| `share` / `stop_share` | Show an app on your phone: returns a QR code and link |
| `lane_start` | Run a version (git branch, commit or folder) in its own lane: own checkout, port and command, shared with your phone |
| `lanes` / `lane_logs` / `lane_stop` | Manage lanes and read their server output |
| `lane_run` / `lanes_run` | Run a command (tests, a build) in one lane, or in every lane at once with a pass/fail table |
| `lane_diff` / `lane_commit` | See what changed in a lane; commit it to the lane's branch |
| `check` | Load a page from a lane or port: status, time, size, title |
| `compare` | Load the same pages from two or more lanes and report what differs |
| `look` | See a page: screenshots at phone/tablet/desktop size (as images) plus console errors, failed requests and layout problems (macOS for now; Pro: every lane at once) |
| `lane_note` / `lane_report` / `lanes_report` | The test record: every run, look and check on a lane, with the code version it ran on, plus the agent's notes. Compare lanes on that evidence before committing. Kept in memory only, gone when the lane stops |
| `workspace_open` / `tab_focus` | Open every lane as a tab in one privvy window, app beside a live panel with its test record (macOS, privvy 0.1.5+). In the panel you can tell the agent what you think of a version, pick one or mark it as needing work, and run its tests again: the agent hears it on its next step |
| `act` | Use a page like a person in a hidden clean privvy window: click, type, press, scroll, wait. Returns each step's result, where the page ended up, its text, problems and a screenshot. What was typed never comes back (privvy 0.1.7+) |
| `look_diff` | The same page in two lanes: one image with every changed pixel in red, how much changed and where |
| `lane_watch` | Re-run tests after every change to a lane's files; the agent hears when they start failing or pass again |
| `lane_checks` | Run the project's checks (`.localplace/checks`) in a lane on this computer; the All lanes tab shows whether they passed on the lane's current commit |
| `privvy_open` / `privvy_act` / `privvy_read` / `privvy_screenshot` / `privvy_tabs` | Use a real privvy window you can watch, the way Claude uses Chrome: open lanes or any site in tabs, click, type, press keys, wait for text, read the page and its controls, see console errors and failed requests, take screenshots. Private (nothing saved); tabs the agent used are marked; it closes when the agent's session ends (macOS, privvy 0.1.14+) |
| `talk_rooms` / `talk_send` / `talk_read` | Messages (Company): talk with the AI agent on your other computer, sealed end to end. You and your team join in from the localplace app or privvy's sidebar. Make a room with `localplace talk new <name>` and type its code on the other computer: `localplace talk join <code>` |
| `lane_ci` | GitHub's checks for a lane's branch, read with your `gh` (never pushes) |
| `lane_ready` | Puts a version in your inbox in the localplace app: what changed and what to try. You try it (app, privvy or phone) and pick it or send it back with why; the agent hears it, and it's kept in `.localplace/decisions.md`. Versions on a branch stay in the inbox after the agent's session ends: the app can start one to try, and the next session hears what you decided |
| `asks` / `ask_take` | What you asked for in the app's Inbox ("What do you want?"). Agents working in that project hear new asks on their next step, take one with a plan you can see, and send versions back with `lane_ready` (`ask`); your pick finishes the ask. Optional: the app can start an agent for a new ask when none is working there (Claude Code with `--restricted`: no shell of its own, localplace as its only tool server; off until you turn it on) |
| `rules` / `rule_suggest` | Your rules for the project (`.localplace/rules.md`): agents check every version against each and say how in `lane_ready` (`rules`). Add rules in the app, or tick "make my reason a rule" when you send a version back; agents can only suggest them |
| `project_map` | The project map, read from the code by localplace (no AI): pages with their controls and API calls, API routes with file:line, the tables they read and write and the tests that hit them, database tables and columns, and setup, settings, services and your rules. With a lane, what its version changed is marked. People see the same map in the app from **Map** on each version in the Inbox, with changes outlined; a running version's pages include phone-size pictures. `localplace map` prints it in a terminal |
| `machines` | Your other computers on the same network (Pro). Start a lane there with `lane_start` `machine`: the agent edits and commits here; setup, the app, `lane_run` and checks run there. Pair one by running `localplace worker` on it, then `localplace machines add <code>` here |
| `versions` / `version_review` | Agents review each other's versions before you do (good, or a concern with why); you see the reviews on each inbox card. Or turn on *When a version lands here, start another agent to review it first* in the app: localplace starts a fresh reviewer session for each new version, told to read and run it but not edit it |
| `brief` / `decide` | The whole project in ~2K tokens for a fresh session; decisions recorded in `.localplace/decisions.md` in your repo |
| `open_privvy` | Open lanes in clean privvy windows for you to look at (Pro: several at once, e.g. every lane side by side) |
| `apps` | Every app on the computer (folder, port, branch, up or crashed), so an agent doesn't start a second copy; plus lanes, shares and paired phones |
| `home` | Whether this project has a home on this computer, whether GitHub is in step, and the address for another checkout without downloading |
| `app` | Start, stop, restart or read the log of an app you've set up, with the errors its page had when you last opened it in privvy. Values from the project's .env files are hidden. |

Free: 2 lanes at once on this computer, one phone per app, one privvy window at a time. Pro: unlimited
lanes, several privvy windows at once, more devices,
and (coming) lanes on other computers in your chain. Everything a session starts stops when the
agent disconnects. A lane's checkout is removed then, unless it has uncommitted work: that is kept.
**Secrets and data.** `lane_start` takes `env_file` (its values go into the lane's processes) and
`copy` (files like `dev.db` copied into the lane, so each lane has its own data). Values from the env file
and from your `.env` / `.env.local` show up as `[secret:NAME]` in everything sent to the agent and to
co-testers: the agent can use a key without ever reading it. (A page that prints a secret on screen
still shows it in screenshots.)

**Co-testing.** **Invite a tester** in a lane's panel shows a QR code. Anyone you let scan it (on your
network) opens that lane's app and a test page: they see what passed and failed and the page checks,
and can leave notes and votes that reach the agent, marked as feedback rather than instructions. They
never see your server output, commands, files or other lanes, and can't run anything. Nothing is saved.
Free: your own phone. Pro: as many people as you like. Company plans: people on your plan can join a
lane from anywhere, end to end, with `localplace join <code>` (the code is in the lane's Invite): it opens
the lane in privvy through Scatter, the relay sees only sealed pieces, and only that lane is reachable.

**Local checks (local CI).** List your checks in `.localplace/checks`, one per line:

```
test: npm test
lint: npm run lint
```

`localplace checks init` writes one from what your project already has (package.json scripts, go.mod,
Cargo.toml, pytest). `localplace checks` runs them on this computer, with `CI=true`. A run belongs to one
commit: in privvy's All lanes tab a lane shows its checks as passed only while it's still on the commit they
passed on, and the merge commit lists what passed. **Open a pull request** there (or run
`localplace checks -post` on a pushed commit) and the result is posted to GitHub with your `gh` as the
commit status `localplace/checks`, which a team can require in branch protection. It's reported by
the author's computer, not run by GitHub: trust it the way you trust that person's commits.

`localplace savings` shows what localplace did for your agent: commands run and pages checked
inside one call, and how much output it read so the agent didn't have to. Nothing leaves this
computer.

**With privvy.** [privvy](https://localplace.dev/privvy/) is our private browser: every
window starts with no cookies, cache or logins and keeps nothing. `localplace 3000 -privvy`
(or **Open clean in privvy** in the command center) shows your app on your phone *and* as a
first-time visitor on your computer, from one command.

## Security

- **Pairing, not passwords.** The QR link holds a random secret (120 bits). A device without it gets a "scan the QR code" page and never reaches your app. When a phone opens the link, it gets **its own** credential in a cookie, and the secret is removed from the address bar.
- **One phone, yours.** The free version pairs one phone per app; a second device gets a page explaining how to unpair the first. `localplace forget all` resets everything and makes a new link.
- **Want nothing remembered?** `localplace 3000 -fresh` saves nothing, and the link dies when you press Ctrl+C.
- **Saved safely.** Settings live in your user config folder, readable only by you. Device credentials are stored hashed, never in plain text.
- **Local network only.** Devices outside private network ranges (192.168.x, 10.x, 172.16–31.x and the like) are refused, even if your router forwards the port.
- **You see who connects.** Each new device is printed in the terminal.
- **Your app's own cookies and logins are untouched.** localplace removes its cookie before forwarding requests, so your app never sees it.

**Limits to know about:**

- The connection between your phone and computer is plain HTTP, as it would be for `localhost`. Someone who controls your Wi-Fi could read it. Use it on networks you trust, such as your home Wi-Fi or your phone's hotspot. Don't use it on coffee-shop Wi-Fi with anything sensitive.
- Anyone you send the link to can pair while that link is current. Run `localplace forget all` to make a new one.

## Troubleshooting

**The phone can't load the page.**
1. Make sure the phone is on the **same Wi-Fi** as the computer, not on mobile data.
2. **Windows:** make sure your Wi-Fi is set to *Private* (Settings → Network → your Wi-Fi → Network profile type) and that localplace is allowed through the firewall.
3. If localplace printed more than one link, try the others. Your computer may have several network adapters.
4. Some public, school and office Wi-Fi networks block devices from talking to each other. Use your phone's hotspot instead: connect the computer to it and run localplace.

**"This computer already has a paired phone".** The free version pairs one phone per app. Run `localplace forget all` on the computer, then scan again with the phone you want.

**"Your app isn't running".** localplace is working, but nothing answered on `localhost:<port>`. Start your app and refresh.

**No Wi-Fi at all.** Turn on your phone's hotspot and connect the computer to it. This works fully offline and uses no mobile data.

## Build from source

```sh
go build -o localplace .
go test ./...
```

Releases are built by GitHub Actions when a tag such as `v0.1.0` is pushed.

## License

MIT
