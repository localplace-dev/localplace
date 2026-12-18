import { StrictMode, useMemo, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import Demo from "./Demo.jsx";
import { Header, Footer, Reveal, Cmd, Icon, APP } from "./ui.jsx";

function detectOS() {
  const ua = navigator.userAgent || "";
  const plat = navigator.userAgentData?.platform || navigator.platform || "";
  if (/Win/i.test(plat) || /Windows/i.test(ua)) return "windows";
  if (/iPhone|iPad|Android/i.test(ua)) return null;
  if (/Mac/i.test(plat) || /Macintosh/i.test(ua)) return "mac";
  if (/Linux/i.test(plat) || /Linux/i.test(ua)) return "linux";
  return null;
}

// The loop: everything between your code and the merge, on your machines.
const LOOP = [
  { icon: "lanes", title: "Build every version", text: "Each idea in its own lane, side by side.", instead: "one branch at a time", href: "/features/#lanes" },
  { icon: "phone", title: "Try it for real", text: "On your phone, and in privvy as a first-time visitor.", instead: "a tunnel or preview deploy", href: "/features/#phone" },
  { icon: "chain", title: "Get opinions", text: "Teammates scan a code, try it and vote.", instead: "a staging server", href: "/pro/", pro: true },
  { icon: "check", title: "Prove it", text: "Your tests, lint and build run on your computer.", instead: "cloud CI minutes", href: "/features/#checks" },
  { icon: "compare", title: "Merge the best", text: "Compare every lane, then merge or open a PR.", instead: "guessing from a diff", href: "/features/#lanes" },
];

const USES = [
  { icon: "phone", title: "See it on your real phone",
    text: "Your localhost on your phone in one command. Hot reload keeps working. No deploy, no tunnel.", link: ["/features/#phone", "How it works"] },
  { icon: "lanes", title: "Try two ideas at once",
    text: "Run two branches (or ten) side by side. Compare them, pick the better one, merge it.", link: ["/features/#lanes", "Lanes and merging"] },
  { icon: "eye", title: "See what a new visitor sees",
    text: "privvy opens your app with no cookies or logins, so sign-ups, empty carts and onboarding get tested for real.", link: ["/privvy/", "Get privvy"] },
  { icon: "check", title: "Let your AI agent do the clicking",
    text: "Claude Code, Cursor and other agents run every version, click through it and show you what broke.", link: ["/features/#agents", "For AI agents"] },
  { icon: "chain", title: "Get your team's opinion", pro: true,
    text: "Teammates scan a code, try it on their phones and vote. No staging server.", link: ["/pro/", "With Pro"] },
  { icon: "refresh", title: "Run CI on your own computer",
    text: "localplace checks runs your tests, lint and build on your machine before you merge, and shows the pass on the pull request. No CI minutes, no queue.", link: ["/features/#checks", "Local CI"] },
];

const WHO = ["Solo developers", "Startups and product teams", "Agencies showing clients", "QA and testers", "Anyone building with AI"];

const INSTALL = {
  mac: {
    label: "macOS",
    files: [],
    steps: ["curl -fsSL https://localplace.dev/install.sh | sh"],
    note: <>Installs the localplace app, with privvy inside, and the <code>localplace</code> command. It opens in its own window; sign in at the top right for Pro. Or download <a href={`${APP}/localplace-macos.zip`}>the zip</a>; macOS then asks you to allow it once in System Settings, Privacy &amp; Security, <b>Open Anyway</b>. Have Pro? Click the @, then <b>Sign in</b>.</>,
  },
  windows: {
    label: "Windows",
    files: [],
    steps: ["irm https://localplace.dev/install-windows.txt | iex"],
    note: <>Run it in PowerShell. Installs the localplace app, with privvy next to it, and the <code>localplace</code> command, then opens it in its own window; sign in at the top right for Pro. If the firewall asks, allow <b>Private networks</b>. Or download just the app (<a href={`${APP}/localplace-windows-amd64.exe`}>x64</a>, <a href={`${APP}/localplace-windows-arm64.exe`}>ARM64</a>) and double-click it; Windows may ask you to click <b>More info</b>, then <b>Run anyway</b>.</>,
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
    note: <>Builds the open-source core (no Pro sign-in). Needs Go 1.24 or later.</>,
  },
};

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
              <a key={file} className="file" href={`${APP}/${file}`}>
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
        One app for everyone: free until you sign in, then Pro. <a href={`${APP}/SHA256SUMS.txt`}>Checksums</a>.
        Prefer to build it yourself? The open-source core is on <a href="https://github.com/localplace-dev/localplace">GitHub</a> (without Pro).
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
            <p className="eyebrow">Better local development, with or without AI</p>
            <h1>Build better<br /><span className="at"><img src="/logo-hero.svg" alt="@" width="120" height="120" /></span> localplace</h1>
            <p className="stand">Know it works before you merge.</p>
            <p className="lead">Run every version of your app side by side, try each one on your real phone and in a clean browser, run your checks, and merge the best one. Your AI agent can do the testing for you.</p>
            <div className="cta">
              {os === "mac" || os === "windows"
                ? <a className="btn primary" href="#install">Install for {INSTALL[os].label}</a>
                : mainFile
                ? <a className="btn primary" href={`${APP}/${mainFile}`}>Download for {INSTALL[os].label}</a>
                : <a className="btn primary" href="#install">Download</a>}
              <a className="btn" href="/privvy/">Get privvy</a>
            </div>
            <p className="small muted">Free until you sign in · open-source core · Windows, macOS, Linux · <a href="#install">other platforms</a></p>
          </div>
          <Demo />
        </section>

        <section className="section wrap" id="loop">
          <Reveal as="h2">One loop, on your machines</Reveal>
          <Reveal as="p" className="sub">Everything between your code and the merge. Testing, previews and checks run on your computers, not someone else's servers.</Reveal>
          <ol className="loop">
            {LOOP.map((s, i) => (
              <Reveal as="li" key={s.title} delay={i % 3}>
                <a href={s.href}>
                  <span className="loop-head"><span className="num">{i + 1}</span><Icon name={s.icon} /></span>
                  <b>{s.title}{s.pro && <span className="pro-tag">Pro</span>}</b>
                  <span className="loop-text">{s.text}</span>
                  <small>instead of {s.instead}</small>
                </a>
              </Reveal>
            ))}
          </ol>
          <Reveal as="p" className="muted small loop-next">Next: <a href="/features/#circuit">Circuit</a>, the same loop from anywhere, through your own computer (in development).</Reveal>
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
                <div><h3>{f.title}{f.pro && <span className="pro-tag">Pro</span>}</h3><p>{f.text}{f.link && <> <a href={f.link[0]}>{f.link[1]} →</a></>}</p></div>
              </Reveal>
            ))}
          </div>
          <Reveal className="see-all"><a className="btn" href="/features/">See every feature →</a></Reveal>
          <Reveal className="who">
            <span className="muted small">Made for</span>
            {WHO.map((w) => <span key={w} className="who-chip">{w}</span>)}
          </Reveal>
        </section>

        <section className="section wrap" id="install">
          <Reveal as="h2">Install</Reveal>
          <Reveal><Install /></Reveal>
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
