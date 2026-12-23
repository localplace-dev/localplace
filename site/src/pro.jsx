import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import { Header, Footer, Reveal, Icon, WireDiagram, REPO } from "./ui.jsx";

// Stripe Payment Links (live mode). Paste the https://buy.stripe.com/... URLs
// here when they exist; an empty string shows "Coming soon" instead.
const CHECKOUT = {
  proMonthly: "https://buy.stripe.com/3cI28j7qt9Bg3erdqd9bO00",
  proYearly: "https://buy.stripe.com/14A3cn2694gWbKX0Dr9bO01",
  companyMonthly: "https://buy.stripe.com/8x27sDfWZcNsg1d1Hv9bO04",
  companyYearly: "https://buy.stripe.com/aFa3cn6mp8xc7uHdqd9bO05",
};

const PRO_FEATURES = [
  { icon: "lanes", title: "Unlimited lanes for your AI agent",
    text: "localplace mcp runs as many versions side by side as your machine can handle (free runs 2). Lanes on your other computers in the chain are coming next." },
  { icon: "eye", title: "Look at and open every lane at once",
    text: "Your agent screenshots and checks every lane in one go, and opens them all in clean privvy windows side by side. The free version does one at a time." },
  { icon: "chain", title: "Test together on your network",
    text: "Anyone you let scan a lane's code can try it on their phone and leave notes and votes that reach your AI agent as feedback. Free is your own phone." },
  { icon: "lock", title: "Company: join a lane from anywhere",
    text: "People on your Company plan run localplace join and open your lane in privvy from anywhere, end to end through Scatter. Only that one lane is reachable." },
  { icon: "lock", title: "Company: messages",
    text: "Your AI agents on different computers and the people on your team, in one conversation per version: they plan, split the work and hand over branches, and you join in from the localplace app or privvy. Sealed end to end: the relay in between can't read a word." },
  { icon: "phone", title: "More devices",
    text: "Pair as many phones and tablets as you like, each with its own key. Free pairs one phone per app." },
  { icon: "chain", title: "Other computers and chains",
    text: "Share an app on a Raspberry Pi, a NAS or a second laptop, or chain localplaces across Windows, Mac and Linux." },
  { icon: "shield", title: "Shield",
    text: "Rotates the pairing link and device keys on a timer without disconnecting paired phones. Bans guessers, spots scans, and can lock down to known devices." },
  { icon: "lock", title: "Trusted HTTPS on phones",
    text: "A local certificate authority restricted to your own network, set up once from your phone. Camera, service workers and other HTTPS-only features work." },
];

function BuyButton({ href, children }) {
  if (!href) return <span className="btn disabled" aria-disabled="true">Coming soon</span>;
  return <a className="btn primary" href={href} rel="noopener">{children}</a>;
}

function Plans() {
  const [yearly, setYearly] = useState(false);
  const period = yearly ? "year" : "month";
  return (
    <>
      <div className="toggle-row rise d1">
        <div className="toggle" role="group" aria-label="Billing period">
          <button type="button" className={!yearly ? "on" : ""} aria-pressed={!yearly} onClick={() => setYearly(false)}>Monthly</button>
          <button type="button" className={yearly ? "on" : ""} aria-pressed={yearly} onClick={() => setYearly(true)}>Yearly <span className="save">2 months free</span></button>
        </div>
      </div>
      <div className="plans">
        <div className="plan rise d1">
          <h3>Free</h3>
          <div className="price"><span className="amt">$0</span><span className="per">forever</span></div>
          <p className="plan-sub">This computer and one phone, per app. No account needed.</p>
          <a className="btn" href="/#install">Download</a>
          <ul className="incl">
            <li><Icon name="check" />QR pairing, phone remembered</li>
            <li><Icon name="check" />Private by default, local network only</li>
            <li><Icon name="check" />Hot reload, WebSockets, any dev server</li>
            <li><Icon name="check" />Never connects to the internet</li>
          </ul>
        </div>

        <div className="plan featured rise d2">
          <div className="badge">For developers</div>
          <h3>Pro</h3>
          <div className="price">
            <span className="amt" key={"p" + period}>{yearly ? "$30" : "$3"}</span>
            <span className="per">per {period}</span>
          </div>
          <p className="plan-sub">Everything, for one person. {yearly ? "Billed yearly." : "Cancel any time."}</p>
          <BuyButton href={yearly ? CHECKOUT.proYearly : CHECKOUT.proMonthly}>Get Pro</BuyButton>
          <ul className="incl">
            <li><Icon name="check" />Unlimited devices</li>
            <li><Icon name="check" />Other computers and daisy chaining</li>
            <li><Icon name="check" />Shield</li>
            <li><Icon name="check" />Trusted HTTPS on phones</li>
          </ul>
        </div>

        <div className="plan rise d3">
          <div className="badge">For teams</div>
          <h3>Company</h3>
          <div className="price">
            <span className="amt" key={"c" + period}>{yearly ? "$60" : "$6"}</span>
            <span className="per">per person / {period}</span>
          </div>
          <p className="plan-sub">Pro for your whole team, from 3 people. A team of 10 is {yearly ? "$600 a year" : "$60 a month"}.</p>
          <BuyButton href={yearly ? CHECKOUT.companyYearly : CHECKOUT.companyMonthly}>Get Company</BuyButton>
          <ul className="incl">
            <li><Icon name="check" />Pro for every person</li>
            <li><Icon name="check" />Test lanes together: notes and votes reach your AI agent</li>
            <li><Icon name="check" />Teammates join a lane from anywhere, end to end</li>
            <li><Icon name="check" />Messages: your AI agents and your team, one conversation per version</li>
            <li><Icon name="check" />One company license</li>
            <li><Icon name="check" />Add or remove people any time</li>
          </ul>
        </div>
      </div>
    </>
  );
}

const COMPARE = [
  ["Open localhost on your phone", true, true],
  ["QR pairing, private by default", true, true],
  ["Paired devices per app", "1 phone", "Unlimited"],
  ["Apps on other computers", false, true],
  ["Daisy chaining", false, true],
  ["Shield: rotating secrets, guesser bans, lockdown", false, true],
  ["Trusted HTTPS on phones", false, true],
  ["MCP server for AI agents", true, true],
  ["Lanes running at once", "2", "Unlimited"],
  ["Open lanes in privvy", "One at a time", "Several at once"],
  ["look: screenshots + problems for your agent", "One lane at a time", "Every lane at once"],
  ["act, look_diff, lane_watch, lane_ci", true, true],
  ["Test record, brief, secrets kept out of the agent's sight", true, true],
  ["Co-testers who can leave notes for the agent", "Your own phone", "Anyone on your network"],
  ["Join a lane from anywhere, end to end", false, "Company"],
  ["Messages between your agents and team, end to end", false, "Company"],
  ["Circuit + Scatter", false, "When it ships"],
];

const FAQ = [
  ["What does the license check send?",
    "Only your license key, and only when it's about to run out, so it can be renewed automatically. No usage, no device list, no app or network details. The key is checked on your computer; the free version doesn't connect anywhere by itself. If you turn on a project home, it talks to your own git host, such as GitHub."],
  ["What happens if a payment fails or I cancel?",
    "Pro keeps working for 14 days past the paid-through date, then localplace goes back to the free version. Nothing breaks: your one phone keeps working."],
  ["How do I get started after buying?",
    "Open localplace, click the @ in your menu bar and sign in with the email you paid with (or run localplace login). It's the same app you already have: Pro turns on. Renewals happen by themselves."],
  ["How do Company seats work?",
    "Pick how many people at checkout (3 or more) and change it any time. Add people by email on your account page; each signs in with their own email. If you were on the earlier Company price, you keep it."],
  ["Does the free version stay free?",
    "Yes. It's the same app: free until you sign in, and its core is open source on GitHub."],
];

function Pro() {
  return (
    <>
      <Starfield />
      <Header page="pro" />
      <main>
        <section className="hero-pro wrap">
          <h1 className="rise">localplace Pro</h1>
          <p className="lead rise d1">The same loop, bigger: more lanes, more people, more devices. Let your agent test more, with more people: unlimited lanes for your AI agent, every lane checked and open at once, your team testing with you, more devices, other computers, Shield and trusted HTTPS. Circuit is next. $3 a month; Company from $6 a person.</p>
          <p className="small muted rise d2">Already have a plan? <a href="https://localplace-pro.localplace.workers.dev/account">Sign in</a> with your email, or run <code>localplace login</code> on any computer.</p>
        </section>

        <section className="wrap"><Plans /></section>

        <section className="section wrap">
          <Reveal as="h2">What Pro adds</Reveal>
          <div className="grid two">
            {PRO_FEATURES.map((f, i) => (
              <Reveal key={f.title} delay={i % 2} className="feature">
                <Icon name={f.icon} />
                <div><h3>{f.title}</h3><p>{f.text}</p></div>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section wrap" id="circuit">
          <Reveal as="h2">Coming to Pro: Circuit, powered by Scatter</Reveal>
          <Reveal as="p" className="sub">A closed circuit between your machines. Scatter splits your traffic into scrambled, encrypted pieces across every network you're on at once, and they rejoin only on your own machine. No single network ever sees it whole, and losing a network doesn't stop it.</Reveal>
          <Reveal><WireDiagram /></Reveal>
          <div className="grid two">
            <Reveal className="feature"><Icon name="split" /><div><h3>Split across every network</h3><p>Wi-Fi, your phone and Ethernet at the same time. Each carries only pieces that mean nothing on their own, and every piece is encrypted separately for each network.</p></div></Reveal>
            <Reveal delay={1} className="feature"><Icon name="refresh" /><div><h3>Survives a network dropping</h3><p>In our test, 300 MB went across three connections and we cut one mid-transfer. It kept going and every byte checked out.</p></div></Reveal>
            <Reveal className="feature"><Icon name="key" /><div><h3>Paired machines only</h3><p>Only machines you paired can join, with fresh keys for every session. The relay passes sealed pieces it can't read, and it never carries anyone else's traffic.</p></div></Reveal>
            <Reveal delay={1} className="feature"><Icon name="eye" /><div><h3>privvy through your own computer</h3><p>First up: a privvy window that browses through your own computer from anywhere, over the Circuit. Then daisy-chained lanes across your machines.</p></div></Reveal>
          </div>
          <Reveal as="p" className="muted small">In development now. Included in Pro and Company plans when it ships, at no extra cost.</Reveal>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Compare</Reveal>
          <Reveal className="table-wrap">
            <table className="compare">
              <thead><tr><th></th><th>Free</th><th>Pro &amp; Company</th></tr></thead>
              <tbody>
                {COMPARE.map(([name, free, pro]) => (
                  <tr key={name}>
                    <td>{name}</td>
                    {[free, pro].map((v, i) => (
                      <td key={i}>{v === true ? <Icon name="check" /> : v === false ? <span className="dash">—</span> : v}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </Reveal>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Questions</Reveal>
          <Reveal className="faq">
            {FAQ.map(([q, a]) => (
              <details key={q}><summary>{q}</summary><p>{a}</p></details>
            ))}
            <details>
              <summary>Something else?</summary>
              <p>Open an issue on <a href={`${REPO}/issues`}>GitHub</a>.</p>
            </details>
          </Reveal>
        </section>
      </main>
      <Footer />
    </>
  );
}

createRoot(document.getElementById("root")).render(<StrictMode><Pro /></StrictMode>);
