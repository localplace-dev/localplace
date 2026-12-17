import { StrictMode, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import Demo from "./Demo.jsx";
import { Header, Footer, Reveal, Cmd, Icon, REPO, DL } from "./ui.jsx";

function detectOS() {
  const ua = navigator.userAgent || "";
  const plat = navigator.userAgentData?.platform || navigator.platform || "";
  if (/Win/i.test(plat) || /Windows/i.test(ua)) return "windows";
  if (/iPhone|iPad|Android/i.test(ua)) return null;
  if (/Mac/i.test(plat) || /Macintosh/i.test(ua)) return "mac";
  if (/Linux/i.test(plat) || /Linux/i.test(ua)) return "linux";
  return null;
}

const ECOSYSTEM = [
  { role: "Runs it", name: "localplace", icon: "/icon.svg", href: "#install",
    text: "Puts the app on your computer's localhost onto your phone, tablet or another machine, over your own network. Only devices you pair get in." },
  { role: "Opens it", name: "privvy", icon: "/privvy-icon.svg", href: "/privvy/",
    text: "A private browser where every window is a first-time visitor: no cookies, no cache, no logins, trackers blocked. Nothing kept when it closes.",
    code: "localplace 3000 -privvy" },
  { role: "Connects it", name: "Circuit", soon: true, href: "/pro/",
    text: "A closed circuit between your machines. Chain as many as you need and test each leg on its own. Traffic is split across your networks and encrypted, so no single network sees it." },
];

const AUDIENCE = [
  { icon: "terminal", title: "Solo developers",
    text: "See your layout on a real phone while you code. Hot reload keeps working. One command, nothing to sign up for." },
  { icon: "check", title: "QA and testers",
    text: "Every privvy window starts clean, so you test logged-out flows and first visits for real. Pair each test device on its own." },
  { icon: "chain", title: "Teams and companies",
    text: "Reach staging boxes, a Raspberry Pi or a teammate's machine, and chain them across Windows, Mac and Linux. Company plans for whole teams." },
  { icon: "file", title: "AI coding agents",
    text: "Plain commands and one-line installs that Claude Code, Cursor and other agents can run, so your agent can open what it built and check it." },
];

const STEPS = [
  { icon: "terminal", title: "Turn it on", text: "Click your app in the menu bar icon, or run one command. The app stays on localhost.", code: "localplace 3000" },
  { icon: "qr", title: "Scan the code", text: "Use your phone's camera. The link holds a one-time pairing secret." },
  { icon: "phone", title: "You're in", text: "Your phone is remembered and gets the same address next time." },
];

const FEATURES = [
  { icon: "file", title: "No app changes", text: "Keep it on localhost, IPv4 or IPv6." },
  { icon: "refresh", title: "Hot reload works", text: "WebSockets pass through. Vite, Next.js, Django, Rails, Flask." },
  { icon: "check", title: "Test before prod", text: "Your phone sees what's running right now. Run two versions on 3000 and 3001 to compare." },
  { icon: "eye", title: "Clean-window testing", text: "Add -privvy to also open your app in a privvy window: what a first-time visitor sees." },
  { icon: "link", title: "Same link every time", text: "Pair once; bookmarks keep working." },
  { icon: "chain", title: "Hop across computers", text: "Other computers and daisy chains, any OS.", pro: true },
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
            <p className="eyebrow">Dev tools that keep your work on your machine</p>
            <h1>Test on every device.<br />Expose nothing.</h1>
            <p className="lead">localplace opens the app on your computer on your phone and your other machines, over your own network. privvy opens it in a clean, private browser. No account, no tunnel, no cloud in the middle.</p>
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

        <section className="section wrap" id="ecosystem">
          <Reveal as="h2">One ecosystem for safe testing</Reveal>
          <Reveal as="p" className="sub">Most ways of getting a dev server onto a phone put it on the internet or open it to everyone on the Wi-Fi. Ours keep it between your own devices.</Reveal>
          <div className="eco">
            {ECOSYSTEM.map((e, i) => (
              <Reveal key={e.name} delay={i} className="eco-card">
                <p className="eco-role">{e.role}</p>
                <h3>
                  {e.icon ? <img src={e.icon} alt="" width="28" height="28" /> : <span className="eco-dot" aria-hidden="true" />}
                  {e.name}{e.soon && <span className="pro-tag">Pro · in development</span>}
                </h3>
                <p>{e.text}</p>
                {e.code && <code className="inline-cmd">{e.code}</code>}
                <a className="eco-link" href={e.href}>{e.soon ? "See Pro" : e.name === "privvy" ? "Get privvy" : "Download"} →</a>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section wrap">
          <Reveal as="h2">For testing at every size</Reveal>
          <div className="grid two">
            {AUDIENCE.map((f, i) => (
              <Reveal key={f.title} delay={i % 2} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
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

        <section className="section wrap">
          <Reveal as="h2">Built for dev servers</Reveal>
          <div className="grid">
            {FEATURES.map((f, i) => (
              <Reveal key={f.title} delay={i % 3} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}{f.pro && <a className="pro-tag" href="/pro/">Pro</a>}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section band" id="security">
          <div className="wrap">
            <Reveal as="h2">Safe by design</Reveal>
            <Reveal as="p" className="sub">Nothing goes through our servers, there's no account to leak, and the code is open for anyone to check. Only devices you pair get in.</Reveal>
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
  localplace forget <id|all>   unpair one device, or all`}</pre>
            </details>
          </Reveal>
        </section>

        <section className="section wrap">
          <Reveal className="pro-cta">
            <div>
              <h2>Scale up with Pro</h2>
              <p>Unlimited devices, other computers and daisy chaining, Shield, and trusted HTTPS on phones. Circuit is coming to Pro next. $3/month, or Company plans.</p>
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
