<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img src="assets/logo.svg" width="160" alt="localplace logo: an @ whose tail loops back as an arrow, with 127.0.0.1 riding it">
  </picture>
</p>

<h1 align="center">localplace</h1>

<p align="center"><i>There's no place like 127.0.0.1, now on your phone, safely.</i></p>

**Open the app running on your computer's `localhost` on your phone. One command. No account, no subscription, no cloud.**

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
- **Remembers your phone.** Pair once; next time it reconnects without scanning, on the same address, so bookmarks keep working. `localplace devices` lists paired devices and `localplace forget <id>` unpairs one.
- **Private by default.** See [Security](#security).
- **One small file.** No installer, no runtime, no dependencies.

## Download

Get the file for your computer from the [Releases page](../../releases/latest):

| Computer | File |
|---|---|
| Windows | `localplace-windows-amd64.exe` |
| Mac (Apple Silicon: M1/M2/M3/M4) | `localplace-macos-arm64` |
| Mac (Intel) | `localplace-macos-amd64` |
| Linux | `localplace-linux-amd64` (or `-arm64`, e.g. for a Raspberry Pi) |

**Windows:** double-click it and type your port. If a firewall prompt appears, allow **Private networks**.

**Mac / Linux:** in a terminal:
```sh
chmod +x localplace-*
./localplace-macos-arm64 3000
```
On a Mac the first run may say the app "can't be verified". Run `xattr -d com.apple.quarantine localplace-macos-arm64` once, or right-click the file, choose **Open**, then **Open** again.

**With Go installed:** `go install localplace.dev@latest`

**Check your download (optional):** every release file is built by GitHub Actions and signed. With the [GitHub CLI](https://cli.github.com):
```sh
gh attestation verify localplace-macos-arm64 --repo localplace-dev/localplace
```
To report a security problem, see [SECURITY.md](SECURITY.md).

## Usage

```
localplace <target> [options]

Targets:
  3000                                  app on this computer
  192.168.1.20:8080                     app on another computer
  "http://192.168.1.20:7777/?pp=..."    another localplace (daisy chain)

  -listen 7777            port your phone connects to (picks a free one if taken)
  -fresh                  remember nothing: new link, nothing saved, dies on Ctrl+C
  -no-auth                skip pairing (anyone on the Wi-Fi can open it)
  -allow-any-network      accept devices outside private network ranges
  -version                print version

Commands:
  localplace devices            list paired devices
  localplace forget <id|all>    unpair one device, or everything
```

## Daisy chaining (any mix of Windows, Mac, Linux)

localplace can forward to **another computer** or to **another localplace**, so traffic can hop across machines:

```
phone ──► laptop (localplace) ──► desktop (localplace) ──► app on the desktop
```

**Share an app running on another computer.** Point localplace at that computer's address:

```sh
localplace 192.168.1.20:8080      # e.g. a Raspberry Pi, a NAS, a home server
```

The other computer doesn't need localplace. Its app must accept connections from the network; localplace handles the QR code, the secret link and the host checks.

**Chain to another localplace.** On the computer with the app, run localplace as usual. Its screen shows a ready-made command:

```
  To chain another computer through this one, run there:
    localplace "http://192.168.1.20:7777/?pp=k3j9x..."
```

Run that on the next computer and scan *its* QR code with your phone. Each computer keeps its own secret, so every hop stays locked. You can chain several in a row.

**When it's useful:**
- Your phone and the app are on networks that can't see each other (for example, guest Wi-Fi and a wired office network), and one computer is on both.
- The app runs on a computer with no screen to show a QR code.
- You want each computer in the path to stay locked and to see who connects through it.

**Built-in safety for chains:**
- Each hop pairs with the next one once, like a phone does, and is listed as a "localplace relay" device there. Its credential travels in a header that is removed before the request reaches your app. If the next computer forgets it, it pairs again automatically while its link is still valid.
- If localplaces are pointed at each other in a circle, the loop is detected and stopped with a clear message. Chains are capped at 8 hops.
- Each hop shows who connected, for example `connected: 192.168.1.30 (another localplace, relaying for iPhone)`.

## Security

- **Pairing, not passwords.** The QR link holds a random secret (120 bits). A device without it gets a "scan the QR code" page and never reaches your app. When a phone opens the link, it gets **its own** credential in a cookie, and the secret is removed from the address bar.
- **Each device can be removed on its own.** `localplace forget <id>` cuts off one phone without affecting the others. `localplace forget all` resets everything and makes a new link.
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

**"Can't reach the next computer".** In a chain or relay, the computer you pointed localplace at didn't answer. Check that it's on, on the same network, and that the app (or localplace) is running there. If it shows "Wrong chain link", the next localplace was restarted, so copy its new command.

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
