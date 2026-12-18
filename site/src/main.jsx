import { StrictMode, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import Demo from "./Demo.jsx";
import { Header, Footer, Reveal, Cmd, Icon, WireDiagram, REPO, DL } from "./ui.jsx";

function detectOS() {
  const ua = navigator.userAgent || "";
  const plat = navigator.userAgentData?.platform || navigator.platform || "";
  if (/Win/i.test(plat) || /Windows/i.test(ua)) return "windows";
  if (/iPhone|iPad|Android/i.test(ua)) return null;
  if (/Mac/i.test(plat) || /Macintosh/i.test(ua)) return "mac";
  if (/Linux/i.test(plat) || /Linux/i.test(ua)) return "linux";
  return null;
}

const MCP_ADD = "claude mcp add localplace -- localplace mcp";

const USES = [
  { icon: "phone", title: "See it on your real phone",
    text: "Your localhost on your phone in one command. Hot reload keeps working. No deploy, no tunnel." },
  { icon: "lanes", title: "Try two ideas at once",
    text: "Run two branches (or ten) side by side. Compare them, pick the better one, merge it." },
  { icon: "eye", title: "See what a new visitor sees",
    text: "privvy opens your app with no cookies or logins, so sign-ups, empty carts and onboarding get tested for real.", link: ["/privvy/", "Get privvy"] },
  { icon: "check", title: "Let your AI agent do the clicking",
    text: "Claude Code, Cursor and other agents run every version, click through it and show you what broke." },
  { icon: "chain", title: "Get your team's opinion",
    text: "Teammates scan a code, try it on their phones and vote. No staging server." },
  { icon: "refresh", title: "Run CI on your own computer",
    text: "localplace checks runs your tests, lint and build on your machine before you merge, and shows the pass on the pull request. No CI minutes, no queue." },
];

const WHO = ["Solo developers", "Startups and product teams", "Agencies showing clients", "QA and testers", "Anyone building with AI"];

const AGENT = [
  { icon: "lanes", title: "Every version side by side", text: "Each branch in its own checkout, port and data." },
  { icon: "check", title: "Uses the app like a person", text: "act clicks, types and checks out in a clean privvy window." },
  { icon: "eye", title: "Sees what it built", text: "look and look_diff: screenshots at every size, errors, changed pixels." },
  { icon: "refresh", title: "Knows when it breaks", text: "Tests re-run on every edit, and your checks run before it says it's done." },
  { icon: "key", title: "Uses secrets without seeing them", text: "Your .env goes into each lane; the agent sees [secret:NAME]." },
  { icon: "file", title: "Hands you the results", text: "A test record per lane. You compare and merge in privvy." },
];

const STEPS = [
  { icon: "terminal", title: "Turn it on", text: "Click your app in the menu bar icon, or run one command. The app stays on localhost.", code: "localplace 3000" },
  { icon: "qr", title: "Scan the code", text: "Use your phone's camera. The link holds a one-time pairing secret." },
  { icon: "phone", title: "You're in", text: "Your phone is remembered and gets the same address next time." },
];

const SECURITY = [
  { icon: "key", title: "Pairing, not passwords", text: "A 120-bit secret in the QR link. Without it, nobody reaches your app." },
  { icon: "lock", title: "Your phone, only yours", text: "Free pairs one phone per app, with its own key stored hashed." },
  { icon: "wifi", title: "Local network only", text: "Outside addresses are refused, even if your router forwards the port." },
  { icon: "eye", title: "You see who connects", text: "Every new device shows up in your terminal." },
  { icon: "cookie", title: "Your cookies stay yours", text: "localplace strips its own cookie before forwarding." },
  { icon: "erase", title: "Leave no trace", text: "-fresh saves nothing and the link dies on Ctrl+C." },
];

const INSTALL = {
  mac: {
    label: "macOS",
    files: [["Menu bar app", "localplace-macos.zip"], ["Terminal, Apple Silicon", "localplace-macos-arm64"]],
    steps: null,
    note: <>Unzip, drag <b>localplace</b> to Applications and open it: an @ appears in your menu bar. The first time, right-click it and choose <b>Open</b>. In a terminal: <code>localplace 3000</code>.</>,
  },
  windows: {
    label: "Windows",
    files: [["x64", "localplace-windows-amd64.exe"], ["ARM64", "localplace-windows-arm64.exe"]],
    steps: null,
    note: <>Double-click it: an @ appears in the system tray, with your apps one click away. If the firewall asks, allow <b>Private networks</b>.</>,
  },
  linux: {
    label: "Linux",
    files: [["x64", "localplace-linux-amd64"], ["ARM64 / Raspberry Pi", "localplace-linux-arm64"]],
    steps: ["chmod +x localplace-linux-amd64", "./localplace-linux-amd64 3000"],
  },
  go: {
    label: "Go",
    files: [],
    steps: ["go install localplace.dev@latest"],
    note: <>Needs Go 1.24 or later.</>,
  },
};

const FAQ = [
  ["Can it replace my cloud CI?",
    "For a lot of teams, yes. List your checks in .localplace/checks and they run on your computer. When you open a pull request, the result shows on GitHub as localplace/checks, and you can require it before merging. It's reported by the author's computer, so trust it the way you trust their commits, and keep cloud CI for anything that must run on a neutral machine."],
  ["The phone can't load the page",
    "Make sure the phone is on the same Wi-Fi, not mobile data. On Windows, set the network to Private and allow localplace through the firewall. Some public and office networks block devices from seeing each other: use your phone's hotspot instead."],
  ["Is the connection encrypted?",
    "It's plain HTTP between phone and computer, like localhost itself. Use networks you trust, such as home Wi-Fi or your hotspot. localplace Pro adds trusted HTTPS."],
  ["Does anything go through your servers?",
    "No. Traffic goes straight from your phone to your computer. The free version never connects to the internet at all. Pro checks its license on your computer and renews it by sending only the license key, no usage or device data."],
  ["Why does it say my computer already has a paired phone?",
    "The free version pairs one phone per app. Run localplace forget all on the computer and scan again, or get Pro for more devices."],
  ["It says \"Your app isn't running\"",
    "localplace is up, but nothing answered on the port you gave it. Start your app and refresh."],
  ["Can I share an app on another computer?",
    "With Pro: localplace 192.168.1.20:8080 for a Raspberry Pi, NAS or second laptop, or chain localplaces across machines."],
];

function Install() {
  const detected = useMemo(detectOS, []);
  const [tab, setTab] = useState(detected || "mac");
  const cur = INSTALL[tab];
  return (
    <div className="install">
      <div className="tabs" role="tablist" aria-label="Platform">
        {Object.entries(INSTALL).map(([k, v]) => (
          <button key={k} role="tab" type="button" aria-selected={tab === k}
            className={tab === k ? "on" : ""} onClick={() => setTab(k)}>
            {v.label}{detected === k && <span className="you">yours</span>}
          </button>
        ))}
      </div>
      <div className="tab-panel" role="tabpanel" key={tab}>
        {cur.files.length > 0 && (
          <div className="files">
            {cur.files.map(([what, file]) => (
              <a key={file} className="file" href={`${DL}/${file}`}>
                <span><b>{what}</b><code>{file}</code></span>
                <span className="dl-arrow" aria-hidden="true">↓</span>
              </a>
            ))}
          </div>
        )}
        {cur.steps && cur.steps.map((s) => <Cmd key={s}>{s}</Cmd>)}
        {cur.note && <p className="note">{cur.note}</p>}
      </div>
      <p className="verify">
        Every release file is built on GitHub and signed. Check one with{" "}
        <code>gh attestation verify &lt;file&gt; --repo localplace-dev/localplace</code>{" "}
        · <a href={`${DL}/SHA256SUMS.txt`}>checksums</a>
      </p>
    </div>
  );
}

function Home() {
  const os = useMemo(detectOS, []);
  const mainFile = { mac: "localplace-macos.zip", windows: "localplace-windows-amd64.exe", linux: "localplace-linux-amd64" }[os];
  return (
    <>
      <Starfield />
      <Header page="home" />
      <main>
        <section className="hero wrap">
          <div className="hero-copy rise">
            <p className="eyebrow">For anyone who builds apps, with or without AI</p>
            <h1>Build better<br /><span className="at"><picture><source srcSet="/logo-dark.svg" media="(prefers-color-scheme: dark)" /><img src="/logo.svg" alt="@" width="120" height="120" /></picture></span> localplace</h1>
            <p className="stand">Know it works before you merge.</p>
            <p className="lead">Run every version of your app side by side, try each one on your real phone and in a clean browser, and merge the best one. Your AI agent can do the testing for you.</p>
            <div className="cta">
              {mainFile
                ? <a className="btn primary" href={`${DL}/${mainFile}`}>Download for {INSTALL[os].label}</a>
                : <a className="btn primary" href="#install">Download</a>}
              <a className="btn" href="/privvy/">Get privvy</a>
            </div>
            <p className="small muted">Free and open source · Windows, macOS, Linux · <a href="#install">other platforms</a></p>
          </div>
          <Demo />
        </section>

        <section className="section wrap video-sec" id="video">
          <Reveal as="h2">See it in 35 seconds</Reveal>
          <Reveal className="video-frame">
            <video src="/media/localplace-35s.mp4" poster="/media/localplace-35s.jpg" controls playsInline preload="none" width="1280" height="720" />
          </Reveal>
        </section>

        <section className="section wrap" id="uses">
          <Reveal as="h2">What you can do with it</Reveal>
          <div className="grid">
            {USES.map((f, i) => (
              <Reveal key={f.title} delay={i % 3} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}</h3><p>{f.text}{f.link && <> <a href={f.link[0]}>{f.link[1]} →</a></>}</p></div>
              </Reveal>
            ))}
          </div>
          <Reveal className="who">
            <span className="muted small">Made for</span>
            {WHO.map((w) => <span key={w} className="who-chip">{w}</span>)}
          </Reveal>
        </section>

        <section className="section wrap" id="how">
          <Reveal as="h2">How it works</Reveal>
          <div className="steps">
            {STEPS.map((s, i) => (
              <Reveal key={s.title} delay={i} className="step">
                <div className="step-head"><span className="num">{i + 1}</span><Icon name={s.icon} /></div>
                <h3>{s.title}</h3>
                <p>{s.text}</p>
                {s.code && <code className="inline-cmd">{s.code}</code>}
              </Reveal>
            ))}
          </div>
          <Reveal className="path">
            <div className="node">Phone</div>
            <div className="wire"><span>your Wi-Fi</span></div>
            <div className="node strong">localplace</div>
            <div className="wire"><span>this computer</span></div>
            <div className="node">localhost:3000</div>
          </Reveal>
        </section>

        <section className="section band" id="agents">
          <div className="wrap">
            <Reveal as="h2">Your AI agent does the testing</Reveal>
            <Reveal as="p" className="sub">We asked Claude what would make its work better, and built it. You get versions it has actually run, not a summary of what it thinks it built.</Reveal>
            <div className="grid">
              {AGENT.map((f, i) => (
                <Reveal key={f.title} delay={i % 3} className="feature">
                  <Icon name={f.icon} />
                  <div><h3>{f.title}</h3><p>{f.text}</p></div>
                </Reveal>
              ))}
            </div>
            <Reveal as="h3" className="cmd-title">Add it to Claude Code</Reveal>
            <Reveal><Cmd>{MCP_ADD}</Cmd></Reveal>
            <Reveal as="p" className="muted small">Other agents: run <code>localplace mcp</code> as a stdio MCP server. Free: 2 lanes at once. <a href="/pro/">Pro</a>: unlimited lanes and your team.</Reveal>
          </div>
        </section>

        <section className="section wrap" id="circuit">
          <Reveal as="h2">Circuit, powered by Scatter <span className="pro-tag">Pro · in development</span></Reveal>
          <Reveal as="p" className="sub">Browse and test through your own computer from anywhere. Your traffic is split into encrypted pieces across every network you're on, so no single network ever sees it whole.</Reveal>
          <Reveal><WireDiagram /></Reveal>
          <div className="grid">
            <Reveal className="feature"><Icon name="split" /><div><h3>No network sees it whole</h3><p>The coffee-shop Wi-Fi, your carrier and the relay each see scrambled, encrypted pieces.</p></div></Reveal>
            <Reveal delay={1} className="feature"><Icon name="refresh" /><div><h3>Keeps going when a network drops</h3><p>Lose a network and the pieces reroute over the others. In our test we cut one of three connections mid-transfer: it kept going and every byte checked out.</p></div></Reveal>
            <Reveal delay={2} className="feature"><Icon name="chain" /><div><h3>Your machines, end to end</h3><p>Paired devices only, fresh keys every session, and nobody else's traffic. Chain your computers and test each leg on its own.</p></div></Reveal>
          </div>
          <Reveal as="p" className="muted small">Circuit is being built now and will be included in <a href="/pro/">localplace Pro</a> when it ships, starting with privvy windows that browse through your own computer from anywhere.</Reveal>
        </section>

        <section className="section band" id="security">
          <div className="wrap">
            <Reveal as="h2">Safe by design</Reveal>
            <Reveal as="p" className="sub">Only devices you pair get in. Nothing goes through our servers, and the code is open.</Reveal>
            <div className="grid">
              {SECURITY.map((f, i) => (
                <Reveal key={f.title} delay={i % 3} className="feature">
                  <Icon name={f.icon} />
                  <div><h3>{f.title}</h3><p>{f.text}</p></div>
                </Reveal>
              ))}
            </div>
            <Reveal as="p" className="note-box">
              <b>Good to know:</b> the phone-to-computer link is plain HTTP, like localhost. Use trusted networks, or get trusted HTTPS with <a href="/pro/">Pro</a>.
            </Reveal>
          </div>
        </section>

        <section className="section wrap" id="install">
          <Reveal as="h2">Install</Reveal>
          <Reveal><Install /></Reveal>
        </section>

        <section className="section wrap" id="faq">
          <Reveal as="h2">Questions</Reveal>
          <Reveal className="faq">
            {FAQ.map(([q, a]) => (
              <details key={q}>
                <summary>{q}</summary>
                <p>{a}</p>
              </details>
            ))}
            <details>
              <summary>All commands and options</summary>
              <pre>{`localplace <target> [options]

  3000                     app on this computer
  192.168.1.20:8080        app on another computer (Pro)
  "http://…/?pp=…"         another localplace (Pro)

  -listen 7777             port your phone connects to
  -fresh                   remember nothing, dies on Ctrl+C
  -privvy                  also open it in a clean privvy window
  -no-auth                 skip pairing (anyone on the Wi-Fi)
  -allow-any-network       accept devices outside private ranges

  localplace devices           list paired devices
  localplace forget <id|all>   unpair one device, or all
  localplace mcp               MCP server for AI coding agents`}</pre>
            </details>
          </Reveal>
        </section>

        <section className="section wrap">
          <Reveal className="pro-cta">
            <div>
              <h2>More lanes, more people, with Pro</h2>
              <p>Unlimited lanes and devices, your team testing with you, and trusted HTTPS on phones. $3 a month, or Company from $6 a person.</p>
            </div>
            <a className="btn primary" href="/pro/">See Pro</a>
          </Reveal>
        </section>

      </main>
      <Footer />
    </>
  );
}

createRoot(document.getElementById("root")).render(<StrictMode><Home /></StrictMode>);
