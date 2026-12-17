import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import Starfield from "./Starfield.jsx";
import { Header, Footer, Reveal, Icon, REPO } from "./ui.jsx";

// Stripe Payment Links (live mode). Paste the https://buy.stripe.com/... URLs
// here when they exist; an empty string shows "Coming soon" instead.
const CHECKOUT = {
  proMonthly: "https://buy.stripe.com/3cI28j7qt9Bg3erdqd9bO00",
  proYearly: "https://buy.stripe.com/14A3cn2694gWbKX0Dr9bO01",
  companyMonthly: "https://buy.stripe.com/14AdR1fWZcNs3ereuh9bO02",
  companyYearly: "https://buy.stripe.com/14A28jbGJ14KbKX85T9bO03",
};

const PRO_FEATURES = [
  { icon: "phone", title: "More devices",
    text: "Pair as many phones and tablets as you like, each with its own key. Free pairs one phone per app." },
  { icon: "chain", title: "Other computers and chains",
    text: "Share an app on a Raspberry Pi, a NAS or a second laptop, or chain localplaces across Windows, Mac and Linux." },
  { icon: "shield", title: "Shield",
    text: "Rotates the pairing link and device keys on a timer without disconnecting paired phones. Bans guessers, spots scans, and can lock down to known devices." },
  { icon: "wifi", title: "Circuit (in development)",
    text: "A closed circuit between your machines: chain as many as you need, test each leg on its own, and open any of it in privvy. Traffic is split across your networks and encrypted. Included in Pro when it ships." },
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
          <p className="plan-sub">This computer and one phone, per app. Open source.</p>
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
          <h3>Company</h3>
          <div className="price">
            <span className="amt" key={"c" + period}>{yearly ? "$50" : "$5"}</span>
            <span className="per">+ {yearly ? "$20" : "$2"} per person / {period}</span>
          </div>
          <p className="plan-sub">Pro for your whole team. A team of 10 is {yearly ? "$250 a year" : "$25 a month"}.</p>
          <BuyButton href={yearly ? CHECKOUT.companyYearly : CHECKOUT.companyMonthly}>Get Company</BuyButton>
          <ul className="incl">
            <li><Icon name="check" />Pro for every person</li>
            <li><Icon name="check" />One company license</li>
            <li><Icon name="check" />Priority email support</li>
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
];

const FAQ = [
  ["What does the license check send?",
    "Only your license key, and only when it's about to run out, so it can be renewed automatically. No usage, no device list, no app or network details. The key is checked on your computer; the free version never connects anywhere."],
  ["What happens if a payment fails or I cancel?",
    "Pro keeps working for 14 days past the paid-through date, then localplace goes back to the free version. Nothing breaks: your one phone keeps working."],
  ["How do I get started after buying?",
    "You'll see your key right after checkout, and it's emailed too. Run localplace activate <key> once. Renewals happen by themselves."],
  ["How do Company seats work?",
    "Pick how many people at checkout and change it any time. One key covers everyone and shows your company name."],
  ["Does the free version stay free?",
    "Yes. The free version is open source and stays that way."],
];

function Pro() {
  return (
    <>
      <Starfield />
      <Header page="pro" />
      <main>
        <section className="hero-pro wrap">
          <h1 className="rise">localplace Pro</h1>
          <p className="lead rise d1">For testing at any scale: more devices, other computers, daisy chaining, Shield and trusted HTTPS on your phone. Circuit is next. $3 a month.</p>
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
