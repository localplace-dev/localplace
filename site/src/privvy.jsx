import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import { Header, Footer, Reveal, Icon, Cmd, GitHubIcon } from "./ui.jsx";

const PRIVVY_REPO = "https://github.com/localplace-dev/privvy";
const PRIVVY_DL = `${PRIVVY_REPO}/releases/latest/download`;

const FEATURES = [
  { icon: "check", title: "Every window is a first visit",
    text: "No cookies, cache or logins carried over, so you test sign-up flows, first-load speed and logged-out pages the way real new visitors get them." },
  { icon: "erase", title: "Nothing remembered",
    text: "Cookies, logins, cache and history are thrown away when you close it. On a Mac they never touch the disk at all." },
  { icon: "shield", title: "Trackers blocked",
    text: "About 90 of the biggest ad, analytics and fingerprinting networks are blocked when other sites try to load them." },
  { icon: "terminal", title: "Open it from the terminal",
    text: "privvy example.com opens a site. privvy best tacos searches DuckDuckGo. Or just double-click the app." },
  { icon: "chain", title: "Works with localplace",
    text: "localplace 3000 -privvy shares your app with your phone and opens it in a clean privvy window at the same time. Or click Open clean in privvy in the localplace menu." },
  { icon: "eye", title: "Real pages, tiny app",
    text: "Uses the engine your computer already has (Safari's on Mac, Edge's on Windows), so sites look right and the download is a few MB." },
];

const AI_PROMPT =
  "Install privvy, a private browser: on macOS run `curl -fsSL https://localplace.dev/privvy/install.sh | sh`, " +
  "on Windows run `irm https://localplace.dev/privvy/install-windows.txt | iex` in PowerShell. Then open https://example.com with it.";

const FAQ = [
  ["Is it really free?",
    "Yes. privvy is free and open source (MIT). No account, no telemetry, no ads on the sites you visit."],
  ["How is this different from a private window?",
    "Every privvy window is private, all the time: there's no normal mode to forget to switch out of, trackers are blocked by default, and Wipe Now (Cmd/Ctrl-Shift-Delete) signs you out of everything without closing your windows."],
  ["Where does my data go on Windows?",
    "Edge's engine needs a profile folder, so privvy makes a fresh one in your temp folder for each window and deletes it when you close it. Nothing carries over to the next session."],
  ["Is the install command safe?",
    "It downloads the same files as the buttons, from privvy's public GitHub releases, and only touches the privvy app folder and one command link. You can open install.sh or install.ps1 in your browser and read it first."],
];

function Privvy() {
  return (
    <>
      <Starfield />
      <Header page="privvy" />
      <main>
        <section className="hero-pro wrap">
          <img className="rise app-mark" src="/privvy-icon.svg" alt="" width="72" height="72" />
          <h1 className="rise d1">privvy <span className="muted by">by localplace</span></h1>
          <p className="lead rise d1">
            The private browser for testing and everyday browsing. Every window starts clean and keeps nothing, trackers are blocked,
            and it opens from your terminal or your AI agent. Free and open source, and it comes inside the localplace app. One account for both: Sign in at the top right of any privvy window. In the localplace loop, it's where you try every version as a first-time visitor, then compare and merge them in one window.
          </p>
          <div className="rise d2 dl-row">
            <a className="btn primary" href={`${PRIVVY_DL}/privvy-macos.zip`}>Download for Mac</a>
            <a className="btn primary" href={`${PRIVVY_DL}/privvy-windows-amd64.exe`}>Download for Windows</a>
            <a className="btn" href={PRIVVY_REPO}><GitHubIcon /> Source</a>
          </div>
          <p className="rise d3 dl-note">
            Downloads show a security warning the first time (<a href="#install">why, and the one-line install that skips it</a>).
            Windows on ARM: <a href={`${PRIVVY_DL}/privvy-windows-arm64.exe`}>privvy-windows-arm64.exe</a>
          </p>
        </section>

        <section className="section wrap" id="install">
          <Reveal as="h2">Install from the terminal (recommended)</Reveal>
          <Reveal as="p" className="muted">One line. No security pop-ups, and you get the <code>privvy</code> command.</Reveal>
          <Reveal as="h3">Mac</Reveal>
          <Reveal><Cmd>curl -fsSL https://localplace.dev/privvy/install.sh | sh</Cmd></Reveal>
          <Reveal as="h3">Windows (PowerShell)</Reveal>
          <Reveal><Cmd>irm https://localplace.dev/privvy/install-windows.txt | iex</Cmd></Reveal>
          <Reveal as="h3">Then</Reveal>
          <Reveal><Cmd>privvy news.ycombinator.com</Cmd></Reveal>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Or let your AI install it</Reveal>
          <Reveal as="p" className="muted">Paste this into Claude Code, Cursor, or any coding agent that can run commands:</Reveal>
          <Reveal><Cmd>{AI_PROMPT}</Cmd></Reveal>
        </section>

        <section className="section wrap">
          <Reveal className="dev-note">
            <h2>A note from the developer: "Apple could not verify privvy" / "Windows protected your PC"</h2>
            <p>
              You'll see these if you use the download buttons. They mean privvy isn't signed with a paid Apple or Microsoft
              developer certificate yet, not that anything is wrong with it. The code is open, so you can check exactly what it does.
              The terminal install above skips the warning. If you downloaded the file instead:
            </p>
            <ul>
              <li><strong>Mac:</strong> try to open privvy once, then go to <em>System Settings → Privacy &amp; Security</em>,
                scroll down and click <em>Open Anyway</em> next to the privvy message. Or run
                <code>xattr -dr com.apple.quarantine /Applications/privvy.app</code> in Terminal.</li>
              <li><strong>Windows:</strong> on the blue "Windows protected your PC" screen, click <em>More info</em>, then <em>Run anyway</em>.</li>
            </ul>
          </Reveal>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Better together with localplace</Reveal>
          <Reveal as="p" className="muted">localplace runs your app on your devices, privvy opens it clean. One command does both:</Reveal>
          <Reveal><Cmd>localplace 3000 -privvy</Cmd></Reveal>
          <Reveal as="p" className="muted">Coming to localplace Pro: <b>Circuit</b>, a closed, encrypted circuit between your machines, so a privvy window can browse through your own computer from anywhere. <a href="/pro/">See Pro</a></Reveal>
        </section>

        <section className="section wrap">
          <Reveal as="h2">What it does</Reveal>
          <div className="grid two">
            {FEATURES.map((f, i) => (
              <Reveal key={f.title} delay={i % 2} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Questions</Reveal>
          {FAQ.map(([q, a]) => (
            <Reveal key={q} className="feature">
              <div><h3>{q}</h3><p>{a}</p></div>
            </Reveal>
          ))}
        </section>
      </main>
      <Footer />
    </>
  );
}

createRoot(document.getElementById("root")).render(<StrictMode><Privvy /></StrictMode>);
