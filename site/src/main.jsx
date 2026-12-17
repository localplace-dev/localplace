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

const ECOSYSTEM = [
  { role: "Runs it", name: "localplace", icon: "/icon.svg", href: "#install",
    text: "Puts the app on your computer's localhost onto your phone, tablet and other machines, over your own network. Only devices you pair get in." },
  { role: "Tests it", name: "Lanes", glyph: "lanes", href: "#agents",
    text: "You or your AI agent run every version side by side: each branch in its own checkout, port, data and phone link, with a record of everything tried on it." },
  { role: "Opens it", name: "privvy", icon: "/privvy-icon.svg", href: "/privvy/",
    text: "A private browser where every window is a first-time visitor: no cookies, no cache, no logins, trackers blocked. Every lane opens as a tab, with its test record beside it. Nothing kept." },
  { role: "Connects it", name: "Circuit", glyph: "split", soon: true, href: "#circuit",
    text: "A closed circuit between your machines, powered by Scatter: your traffic is split into scrambled pieces across every network you're on." },
];

const LOOP = [
  { icon: "lanes", title: "Run", text: "Your agent starts every branch in its own lane: its own checkout, port, data and secrets." },
  { icon: "eye", title: "Test", text: "It uses each one like a real visitor in a clean privvy window: clicks through, checks phone and desktop size, and re-tests on every change." },
  { icon: "compare", title: "Compare", text: "It lays the branches side by side, with changed pixels highlighted and a record of every test it ran." },
  { icon: "qr", title: "You decide", text: "You and your team try the ones that passed on your phones, leave notes and votes, and pick the best one to merge. Your notes reach the agent on its next step." },
];

const AGENT = [
  { icon: "lanes", title: "Every version side by side",
    text: "Each lane is a branch or commit in its own checkout, on its own port, with its own dev server and its own copy of your local data." },
  { icon: "check", title: "Use the app like a person",
    text: "act clicks, types and submits in a hidden clean privvy window, follows links, and returns the page text and what broke. A whole sign-up or checkout in one call." },
  { icon: "eye", title: "See and compare what it built",
    text: "look: screenshots at phone and desktop size plus console errors, failed requests and layout problems. look_diff: two versions, changed pixels in red." },
  { icon: "refresh", title: "Knows when something breaks",
    text: "lane_watch re-runs tests after every edit and tells the agent the moment they start failing. lane_ci reads GitHub's checks for the branch." },
  { icon: "file", title: "Remembers what it tried",
    text: "Every test, page check and note is kept per lane. brief hands a fresh session the whole project in a couple of thousand tokens." },
  { icon: "key", title: "Uses secrets without seeing them",
    text: "API keys from your .env go into each lane and come back as [secret:NAME] in everything the agent reads." },
  { icon: "phone", title: "Keeps you in the loop",
    text: "Watch every lane as a tab in privvy. Tell the agent what you think of a version, pick one, or run its tests again, right from the panel." },
  { icon: "chain", title: "Tests with your team",
    text: "Teammates scan a lane's code, use it on their phones and leave notes and votes. They reach the agent as feedback, never as instructions." },
  { icon: "erase", title: "Cleans up after itself",
    text: "When the agent disconnects, servers stop, phone links die and checkouts are removed. Work that isn't committed is kept." },
];

const STAND = [
  { icon: "check", title: "Proof, not \"done\"", text: "Your agent hands you branches it has run, clicked through and looked at, with the record to show it. Not a summary of what it thinks it built." },
  { icon: "compare", title: "Best, not just passing", text: "Green tests mean nothing broke. Trying every approach side by side, on real phones and in a clean browser, shows you which one is actually better." },
  { icon: "chain", title: "You decide what merges", text: "The agent does the repetitive checking. You and your team keep the judgment: which branch, what's wrong, what ships." },
];

const AUDIENCE = [
  { icon: "terminal", title: "Developers using AI agents",
    text: "Stop being your agent's tester. It runs and checks every version; you look at the ones that work, on your real phone, with hot reload still on." },
  { icon: "check", title: "QA and testers",
    text: "Every privvy window starts clean, so you test logged-out flows and first visits for real. Pair each test device on its own." },
  { icon: "chain", title: "Teams and companies",
    text: "Test a branch together before it merges: everyone scans the lane's code, tries it on their phone, and leaves notes the AI agent hears. Company plans let teammates join from anywhere, end to end." },
  { icon: "file", title: "Developers without one",
    text: "Everything works by hand too: put localhost on your phone with one command, test first visits in privvy, run two versions side by side. Nothing to sign up for." },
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
            <p className="eyebrow">For developers who build with AI agents</p>
            <h1>Build better<br /><span className="at"><picture><source srcSet="/logo-dark.svg" media="(prefers-color-scheme: dark)" /><img src="/logo.svg" alt="@" width="120" height="120" /></picture></span> localplace</h1>
            <p className="stand">Know it works before you merge.</p>
            <p className="lead">Your AI agent runs every branch side by side, uses each one like a real person, and keeps a record of how it did. You and your team pick the best one, then merge it. All on your own machines.</p>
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

        <section className="section wrap" id="why">
          <Reveal as="h2">Writing code isn't the hard part anymore. Checking it is.</Reveal>
          <Reveal as="p" className="sub">Any AI agent can write a feature. Almost none of them can see it, use it, or notice it broke on a phone. And passing tests with no merge conflicts only tells you nothing broke, not that it's the best way to build it. So you end up as the tester: open the browser, click around, explain what's wrong, wait, repeat. We think that's backwards. The agent should do the testing. You decide what gets merged.</Reveal>
          <div className="grid">
            {STAND.map((f, i) => (
              <Reveal key={f.title} delay={i} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section wrap" id="ecosystem">
          <Reveal as="h2">One loop, three tools</Reveal>
          <Reveal as="p" className="sub">localplace runs your app, lanes keep every version apart, and privvy opens each one the way a stranger would. Your agent uses all of them, and so can you. Most tools put your dev server on the internet to do this. Ours keep it between your own machines.</Reveal>
          <div className="eco">
            {ECOSYSTEM.map((e, i) => (
              <Reveal key={e.name} delay={i} className="eco-card">
                <p className="eco-role">{e.role}</p>
                <h3>
                  {e.icon ? <img src={e.icon} alt="" width="28" height="28" /> : <span className="eco-glyph" aria-hidden="true"><Icon name={e.glyph} /></span>}
                  {e.name}{e.soon && <span className="pro-tag">Pro · in development</span>}
                </h3>
                <p>{e.text}</p>
                <a className="eco-link" href={e.href}>{{ localplace: "Download", privvy: "Get privvy", Lanes: "For AI agents", Circuit: "How it works" }[e.name]} →</a>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section wrap" id="loop">
          <Reveal as="h2">The agent runs, tests and compares. You decide what merges.</Reveal>
          <div className="grid two">
            {LOOP.map((f, i) => (
              <Reveal key={f.title} delay={i % 2} className="feature">
                <Icon name={f.icon} />
                <div><h3><span className="muted">{i + 1}.</span> {f.title}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section band" id="agents">
          <div className="wrap">
            <Reveal as="h2">Everything an agent needs to check its own work</Reveal>
            <Reveal as="p" className="sub">We asked Claude what would make its work better, and built that. With <code>localplace mcp</code>, Claude Code, Cursor and other agents run every version, use it the way a person would, remember what they tried, and hand you the results.</Reveal>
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
            <Reveal as="p" className="muted small">Other agents: run <code>localplace mcp</code> as a stdio MCP server. Free: 2 lanes at once on this computer, one phone per app, and look at one lane at a time (look and act use privvy on macOS for now). <a href="/pro/">Pro</a>: unlimited lanes, every lane looked at and opened at once, and co-testers on your network. Company: teammates join lanes from anywhere, end to end. Lanes are separate checkouts, ports and processes on your own machine, not sandboxes.</Reveal>
          </div>
        </section>

        <section className="section wrap" id="circuit">
          <Reveal as="h2">Circuit, powered by Scatter <span className="pro-tag">Pro · in development</span></Reveal>
          <Reveal as="p" className="sub">Why send everything down one network? Scatter splits your traffic into scrambled pieces and sends them across every network you're on at once: Wi-Fi, your phone, Ethernet. Each network carries only pieces that mean nothing alone, every piece is encrypted, and they become your traffic again only on your own machine.</Reveal>
          <Reveal><WireDiagram /></Reveal>
          <div className="grid">
            <Reveal className="feature"><Icon name="split" /><div><h3>No network sees it whole</h3><p>The coffee-shop Wi-Fi, your carrier and the relay each see scrambled, encrypted pieces.</p></div></Reveal>
            <Reveal delay={1} className="feature"><Icon name="refresh" /><div><h3>Keeps going when a network drops</h3><p>Lose a network and the pieces reroute over the others. In our test we cut one of three connections mid-transfer: it kept going and every byte checked out.</p></div></Reveal>
            <Reveal delay={2} className="feature"><Icon name="chain" /><div><h3>Your machines, end to end</h3><p>Paired devices only, fresh keys every session, and nobody else's traffic. Chain your computers and test each leg on its own.</p></div></Reveal>
          </div>
          <Reveal as="p" className="muted small">Circuit is being built now and will be included in <a href="/pro/">localplace Pro</a> when it ships, starting with privvy windows that browse through your own computer from anywhere.</Reveal>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Who it's for</Reveal>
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
  localplace forget <id|all>   unpair one device, or all
  localplace mcp               MCP server for AI coding agents`}</pre>
            </details>
          </Reveal>
        </section>

        <section className="section wrap">
          <Reveal className="pro-cta">
            <div>
              <h2>More lanes, more people, with Pro</h2>
              <p>Unlimited lanes and devices, every lane in privvy at once, other computers and daisy chaining, Shield, and trusted HTTPS on phones. Circuit is next. $3/month, or Company plans.</p>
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
