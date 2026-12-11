import { StrictMode, useState } from "react";
import { createRoot } from "react-dom/client";
import "./styles.css";
import { Header, Footer, Reveal, Icon, REPO } from "./ui.jsx";

// Stripe Payment Links. Paste the https://buy.stripe.com/... URLs here when
// they exist; an empty string shows "Coming soon" instead of a Buy button.
const CHECKOUT = {
  solo: "",
  teamMonthly: "",
  teamYearly: "",
};

const PRO_FEATURES = [
  { icon: "lock", title: "Trusted HTTPS on phones",
    text: "A local certificate authority that can only sign for your own network, set up once from a page on your phone. Service workers, camera and other HTTPS-only features work." },
  { icon: "shield", title: "Shield",
    text: "Rotates the pairing link and device keys on a timer without disconnecting paired phones. Bans guessers, spots scans, and can lock down to known devices." },
  { icon: "key", title: "Offline license",
    text: "Your key is checked on your computer. No account, no sign-in, nothing phones home." },
];

function BuyButton({ href, children }) {
  if (!href) {
    return <span className="btn disabled" aria-disabled="true">Coming soon</span>;
  }
  return <a className="btn primary" href={href} rel="noopener">{children}</a>;
}

function Plans() {
  const [yearly, setYearly] = useState(true);
  return (
    <div className="plans">
      <div className="plan rise d1">
        <h3>Free</h3>
        <div className="price"><span className="amt">$0</span><span className="per">forever</span></div>
        <p className="plan-sub">Everything you need to open localhost on your phone.</p>
        <a className="btn" href="/#install">Download</a>
        <ul className="incl">
          <li><Icon name="check" />QR pairing and remembered devices</li>
          <li><Icon name="check" />Daisy chaining across computers</li>
          <li><Icon name="check" />Windows, macOS, Linux</li>
          <li><Icon name="check" />Open source, MIT</li>
        </ul>
      </div>

      <div className="plan featured rise d2">
        <div className="badge">Launch price</div>
        <h3>Pro Solo</h3>
        <div className="price">
          <span className="amt">$12</span><span className="per">once</span>
          <s className="was">$19</s>
        </div>
        <p className="plan-sub">For the first 200 buyers. All 1.x updates included.</p>
        <BuyButton href={CHECKOUT.solo}>Buy Pro Solo</BuyButton>
        <ul className="incl">
          <li><Icon name="check" />Everything in Free</li>
          <li><Icon name="check" />Trusted HTTPS on phones</li>
          <li><Icon name="check" />Shield</li>
          <li><Icon name="check" />Never expires</li>
        </ul>
      </div>

      <div className="plan rise d3">
        <h3>Pro Team</h3>
        <div className="toggle" role="group" aria-label="Billing period">
          <button type="button" className={!yearly ? "on" : ""} aria-pressed={!yearly} onClick={() => setYearly(false)}>Monthly</button>
          <button type="button" className={yearly ? "on" : ""} aria-pressed={yearly} onClick={() => setYearly(true)}>Yearly</button>
        </div>
        <div className="price">
          <span className="amt" key={yearly ? "y" : "m"}>{yearly ? "$30" : "$3"}</span>
          <span className="per">per person / {yearly ? "year" : "month"}</span>
        </div>
        <p className="plan-sub">Minimum 3 people. {yearly ? "Two months free compared with monthly." : "Cancel any time."}</p>
        <BuyButton href={yearly ? CHECKOUT.teamYearly : CHECKOUT.teamMonthly}>Buy Pro Team</BuyButton>
        <ul className="incl">
          <li><Icon name="check" />Pro for each person</li>
          <li><Icon name="check" />Company license</li>
          <li><Icon name="check" />Priority email support</li>
        </ul>
      </div>
    </div>
  );
}

const COMPARE = [
  ["Open localhost on your phone", true, true],
  ["QR pairing, per-device keys", true, true],
  ["Remembered devices, same address", true, true],
  ["Daisy chaining", true, true],
  ["Trusted HTTPS on phones", false, true],
  ["Shield: rotating secrets, guesser bans, lockdown", false, true],
  ["Stale-device cleanup and alerts", false, true],
];

const FAQ = [
  ["How does the license work?",
    "After you buy, you get a license key by email. Run localplace activate <key> once. The key is signed, and localplace checks the signature on your computer, so there's no account and nothing connects to a server."],
  ["Is Pro Solo really a one-time price?",
    "Yes. You get every 1.x update. A future 2.0 may be a discounted upgrade."],
  ["How do Team seats work?",
    "One key covers the number of people you pay for and shows your company name. Seats work on the honor system, because an offline key can't count devices."],
  ["Does the free version stay free?",
    "Yes. Everything in the free version stays open source. Pro adds features on top and never takes any away."],
];

function Pro() {
  return (
    <>
      <Header page="pro" />
      <main>
        <section className="hero-pro wrap">
          <h1 className="rise">localplace Pro</h1>
          <p className="lead rise d1">Trusted HTTPS on your phone and Shield, on top of everything in the free version. Pay once, keep it.</p>
        </section>

        <section className="wrap"><Plans /></section>

        <section className="section wrap">
          <Reveal as="h2">What Pro adds</Reveal>
          <div className="grid three">
            {PRO_FEATURES.map((f, i) => (
              <Reveal key={f.title} delay={i} className="feature col">
                <Icon name={f.icon} />
                <h3>{f.title}</h3>
                <p>{f.text}</p>
              </Reveal>
            ))}
          </div>
        </section>

        <section className="section wrap">
          <Reveal as="h2">Compare</Reveal>
          <Reveal className="table-wrap">
            <table className="compare">
              <thead><tr><th></th><th>Free</th><th>Pro</th></tr></thead>
              <tbody>
                {COMPARE.map(([name, free, pro]) => (
                  <tr key={name}>
                    <td>{name}</td>
                    <td>{free ? <Icon name="check" /> : <span className="dash">—</span>}</td>
                    <td>{pro ? <Icon name="check" /> : <span className="dash">—</span>}</td>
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
