import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import { Header, Footer, Reveal, Cmd, Icon, WireDiagram } from "./ui.jsx";

// Features: everything localplace does, one section each. The homepage
// stays short and links here.

const MCP_ADD = "claude mcp add localplace -- localplace mcp";

// Why build and test on your own machine, now that AI writes so much code.
const WHY = [
  { icon: "refresh", title: "Seconds, not deploys", text: "An agent can try ten versions while one cloud preview builds. On your machine there's no queue and no deploy, so every try gets checked." },
  { icon: "eye", title: "Proof, not a summary", text: "Each version runs for real: on your phone, in a clean browser, against your checks. You review what happened, not the agent's description of it." },
  { icon: "check", title: "Less, better code to review", text: "Only the version that survived testing becomes a pull request. Reviewers read one proven branch instead of ten guesses." },
  { icon: "lock", title: "Your code and secrets stay home", text: "Versions, test data and .env files stay on your computer while they're built and tested." },
  { icon: "key", title: "No bill per try", text: "Another idea costs nothing on your own machine: no preview environments or CI minutes to pay for." },
  { icon: "chain", title: "The cloud keeps its job", text: "Deploys, shared staging and checks that must run on a neutral machine still belong there. localplace covers everything before the merge." },
];

const LANES = [
  { icon: "lanes", title: "Two ideas, or ten", text: "Each lane is its own branch, checkout and port, so versions never step on each other." },
  { icon: "phone", title: "Every lane on your phone", text: "Each one gets its own phone link. Try them in your hand, not just in a desktop window." },
  { icon: "eye", title: "All lanes, side by side", text: "privvy's All lanes tab compares tests, checks, notes, votes and the last screenshot for every lane." },
  { icon: "check", title: "Merge the best one", text: "Merge into your branch or open a pull request in one click. Conflicts show before you click." },
  { icon: "chain", title: "Let people try it", pro: true, text: "Teammates scan a lane's code, try it on their phones and leave notes and votes. Company: from anywhere." },
  { icon: "key", title: "Its own data", text: "Copy your .env and a dev database into each lane, so one version's test data never touches another's." },
];

const CHECKS = [
  { icon: "file", title: "One file, plain lines", text: ".localplace/checks, like \"test: npm test\". checks init writes it from what your project already has." },
  { icon: "refresh", title: "Tied to the exact commit", text: "A pass only counts while the code is still on that commit. Change anything and it says so." },
  { icon: "check", title: "On the pull request", text: "Open a PR from privvy and the result shows on GitHub as localplace/checks. Teams can require it." },
];

const AGENT = [
  { icon: "link", title: "Connects to every agent you use", text: "localplace connect adds it to Claude Code, Claude Desktop, Codex, Cursor, Gemini CLI, VS Code and Windsurf in one go." },
  { icon: "lanes", title: "Every version side by side", text: "Each branch in its own checkout, port and data." },
  { icon: "check", title: "Uses the app like a person", text: "act clicks, types and checks out in a clean privvy window." },
  { icon: "eye", title: "Sees what it built", text: "look and look_diff: screenshots at every size, errors, changed pixels." },
  { icon: "compare", title: "Uses privvy like you use Chrome", text: "Opens pages in tabs, clicks, types, reads the page and its errors, takes screenshots, in a window you can watch. macOS for now." },
  { icon: "chain", title: "Works with your other computers", pro: true, text: "Company: your agents and your team talk about each version in Messages, sealed end to end." },
  { icon: "refresh", title: "Knows when it breaks", text: "Tests re-run on every edit, and your checks run before it says it's done." },
  { icon: "key", title: "Uses secrets without seeing them", text: "Your .env goes into each lane; the agent sees [secret:NAME]." },
  { icon: "chat", title: "Takes asks from you", text: "Type what you want in the app. Agents in that project take it, show their plan, and send back versions to try." },
  { icon: "shield", title: "Proof, not just code", text: "Every version arrives with its tests, screenshot, changed files and how it meets your rules. What touches payments, sign-in or data comes first, and other agents review it before you do." },
  { icon: "file", title: "Hands you what's ready to try", text: "Finished versions land in your inbox with what changed and what to try. Pick one or send it back with why; your agents remember." },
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

const FAQ = [
  ["Can it replace my cloud CI?",
    "For a lot of teams, yes. List your checks in .localplace/checks and they run on your computer. When you open a pull request, the result shows on GitHub as localplace/checks, and you can require it before merging. It's reported by the author's computer, so trust it the way you trust their commits, and keep cloud CI for anything that must run on a neutral machine."],
  ["The phone can't load the page",
    "Make sure the phone is on the same Wi-Fi, not mobile data. On Windows, set the network to Private and allow localplace through the firewall. Some public and office networks block devices from seeing each other: use your phone's hotspot instead."],
  ["Is the connection encrypted?",
    "It's plain HTTP between phone and computer, like localhost itself. Use networks you trust, such as home Wi-Fi or your hotspot. localplace Pro adds trusted HTTPS."],
  ["Does anything go through your servers?",
    "No. Traffic goes straight from your phone to your computer. The free version doesn't connect to the internet by itself; if you turn on a project home, it talks to your own git host, such as GitHub, and nowhere else. Pro checks its license on your computer and renews it by sending only the license key, no usage or device data."],
  ["Why does it say my computer already has a paired phone?",
    "The free version pairs one phone per app. Run localplace forget all on the computer and scan again, or get Pro for more devices."],
  ["It says \"Your app isn't running\"",
    "localplace is up, but nothing answered on the port you gave it. Start your app and refresh."],
  ["Can I share an app on another computer?",
    "With Pro: localplace 192.168.1.20:8080 for a Raspberry Pi, NAS or second laptop, or chain localplaces across machines."],
];

const JUMP = [["#why", "Why local"], ["#phone", "Phone"], ["#lanes", "Lanes"], ["#checks", "Local CI"], ["#agents", "AI agents"], ["#circuit", "Circuit"], ["#security", "Security"], ["#faq", "Questions"]];

function Features() {
  return (
    <>
      <Starfield />
      <Header page="features" />
      <main>
        <section className="wrap hero-pro">
          <h1 className="rise">Better local development</h1>
          <p className="lead rise">Everything between your code and the merge, on your own machines: build every version, try it on your phone and in privvy, get opinions, prove it with your checks, and merge the best one. Your AI agent can run the whole loop.</p>
          <nav className="jump" aria-label="On this page">
            {JUMP.map(([h, t]) => <a key={h} href={h} className="who-chip">{t}</a>)}
          </nav>
        </section>

        <section className="section band" id="why">
          <div className="wrap">
            <Reveal as="h2">Why local, now that AI writes the code</Reveal>
            <Reveal as="p" className="sub">AI made writing code cheap. Knowing it works didn't get any cheaper. The fastest, most honest place to check is the machine the code is already on.</Reveal>
            <div className="grid">
              {WHY.map((f, i) => (
                <Reveal key={f.title} delay={i % 3} className="feature">
                  <Icon name={f.icon} />
                  <div><h3>{f.title}</h3><p>{f.text}</p></div>
                </Reveal>
              ))}
            </div>
          </div>
        </section>

        <section className="section wrap" id="phone">
          <Reveal as="h2">Your localhost on your phone</Reveal>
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

        <section className="section band" id="lanes">
          <div className="wrap">
            <Reveal as="h2">Lanes: every version side by side</Reveal>
            <Reveal as="p" className="sub">A lane is a git branch running in its own checkout, on its own port, with its own data. Run as many ideas as you want at once, then merge the one that's actually best.</Reveal>
            <div className="grid">
              {LANES.map((f, i) => (
                <Reveal key={f.title} delay={i % 3} className="feature">
                  <Icon name={f.icon} />
                  <div><h3>{f.title}{f.pro && <span className="pro-tag">Pro</span>}</h3><p>{f.text}</p></div>
                </Reveal>
              ))}
            </div>
          </div>
        </section>

        <section className="section wrap" id="checks">
          <Reveal as="h2">Local CI: your checks, on your computer</Reveal>
          <Reveal as="p" className="sub">List your tests, lint and build once. They run on your machine before you merge, and the result goes on the pull request. No CI minutes, no queue, and your code stays put while it's tested.</Reveal>
          <div className="grid">
            {CHECKS.map((f, i) => (
              <Reveal key={f.title} delay={i % 3} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}{f.pro && <span className="pro-tag">Pro</span>}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
          <Reveal as="h3" className="cmd-title">Try it in your project</Reveal>
          <Reveal><Cmd>localplace checks init</Cmd></Reveal>
          <Reveal><Cmd>localplace checks</Cmd></Reveal>
          <Reveal as="p" className="muted small">The result on GitHub is reported by the author's computer, not run by GitHub: trust it the way you trust that person's commits.</Reveal>
        </section>

        <section className="section band" id="agents">
          <div className="wrap">
            <Reveal as="h2">Your AI agent does the testing</Reveal>
            <Reveal as="p" className="sub">We asked Claude what would make its work better, and built it. You get versions it has actually run, not a summary of what it thinks it built.</Reveal>
            <div className="grid">
              {AGENT.map((f, i) => (
                <Reveal key={f.title} delay={i % 3} className="feature">
                  <Icon name={f.icon} />
                  <div><h3>{f.title}{f.pro && <span className="pro-tag">Pro</span>}</h3><p>{f.text}</p></div>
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
                  <div><h3>{f.title}{f.pro && <span className="pro-tag">Pro</span>}</h3><p>{f.text}</p></div>
                </Reveal>
              ))}
            </div>
            <Reveal as="p" className="note-box">
              <b>Good to know:</b> the phone-to-computer link is plain HTTP, like localhost. Use trusted networks, or get trusted HTTPS with <a href="/pro/">Pro</a>.
            </Reveal>
          </div>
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
  localplace mcp               MCP server for AI coding agents
  localplace checks [init]     run your project's checks (local CI)
  localplace checks -post      ...and post the result to GitHub`}</pre>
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

createRoot(document.getElementById("root")).render(<StrictMode><Features /></StrictMode>);
