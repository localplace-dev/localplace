import { useEffect, useRef, useState } from "react";

export const REPO = "https://github.com/localplace-dev/localplace";
export const DL = `${REPO}/releases/latest/download`;
// The localplace app, for everyone: free until you sign in, then Pro.
export const APP = "https://localplace-pro.localplace.workers.dev/app";
export const ACCOUNT = "https://localplace-pro.localplace.workers.dev/account";

export function usePrefersReducedMotion() {
  const [reduced, setReduced] = useState(
    () => typeof window !== "undefined" && window.matchMedia("(prefers-reduced-motion: reduce)").matches
  );
  useEffect(() => {
    const mq = window.matchMedia("(prefers-reduced-motion: reduce)");
    const on = () => setReduced(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return reduced;
}

/** Fades its children in the first time they scroll into view. */
export function Reveal({ as: Tag = "div", delay = 0, className = "", children, ...rest }) {
  const ref = useRef(null);
  const [shown, setShown] = useState(false);
  useEffect(() => {
    const el = ref.current;
    if (!el || !("IntersectionObserver" in window)) { setShown(true); return; }
    const io = new IntersectionObserver(
      ([entry]) => { if (entry.isIntersecting) { setShown(true); io.disconnect(); } },
      { rootMargin: "0px 0px -10% 0px" }
    );
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return (
    <Tag ref={ref} className={`reveal ${shown ? "in" : ""} d${delay} ${className}`} {...rest}>
      {children}
    </Tag>
  );
}

export function CopyButton({ text, label = "Copy" }) {
  const [done, setDone] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setDone(true);
      setTimeout(() => setDone(false), 1500);
    } catch { /* clipboard blocked: nothing to do */ }
  };
  return (
    <button type="button" className={`copy ${done ? "done" : ""}`} onClick={copy} aria-label={`Copy: ${text}`}>
      {done ? "Copied" : label}
    </button>
  );
}

export function Cmd({ children, copy = true }) {
  return (
    <div className="cmd">
      <code>{children}</code>
      {copy && <CopyButton text={children} />}
    </div>
  );
}

// The site's look: space (the default), classic (plain desktop gray) or
// classic dark. Kept in this browser only; theme.js applies it before drawing.
function ThemeSwitch() {
  const [look, setLook] = useState(() => document.documentElement.dataset.theme || "space");
  const pick = (e) => {
    const next = e.target.value;
    const el = document.documentElement;
    if (next === "space") { delete el.dataset.theme; el.style.colorScheme = ""; }
    else { el.dataset.theme = next; el.style.colorScheme = next === "classic" ? "light" : "dark"; }
    try { localStorage.setItem("lp-theme", next); } catch (err) { /* storage off */ }
    setLook(next);
  };
  return (
    <select className="theme-switch" value={look} onChange={pick} aria-label="Look" title="The site's look">
      <option value="space">✦ Space</option>
      <option value="classic">☀ Classic</option>
      <option value="classic-dark">☾ Classic dark</option>
    </select>
  );
}

export function Header({ page }) {
  // The page is drawn after load, so the browser's own jump to #section misses it.
  useEffect(() => {
    const id = decodeURIComponent(location.hash.slice(1));
    if (id) requestAnimationFrame(() => document.getElementById(id)?.scrollIntoView());
  }, []);
  return (
    <header className="top">
      <div className="wrap top-inner">
        <a className="name" href="/">
          <img src="/mark.svg" alt="" width="26" height="26" />
          localplace
        </a>
        <nav aria-label="Main">
          <a href="/features/" aria-current={page === "features" ? "page" : undefined}>Features</a>
          <a href="/#install" className="hide-sm">Install</a>
          <a href="/pro/" aria-current={page === "pro" ? "page" : undefined}>Pro</a>
          <a href="/privvy/" aria-current={page === "privvy" ? "page" : undefined}>privvy</a>
          <span className="hide-sm"><ThemeSwitch /></span>
          <a href={REPO} className="gh">
            <GitHubIcon /> <span>GitHub</span>
          </a>
        </nav>
      </div>
    </header>
  );
}

export function Footer() {
  return (
    <footer className="foot">
      <div className="wrap foot-inner">
        <span>localplace · dev tools that keep your work on your machine · open-source core, MIT</span>
        <span className="foot-links">
          <a href="/features/">Features</a>
          <a href={REPO}>Source</a>
          <a href={REPO}>Build from source</a>
          <a href="/pro/">Pro</a>
          <a href="/privvy/">privvy</a>
          <a href={`${REPO}/blob/main/SECURITY.md`}>Security</a>
          <ThemeSwitch />
        </span>
      </div>
    </footer>
  );
}

export function GitHubIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" fill="currentColor">
      <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
    </svg>
  );
}

/** Small line icons, drawn in currentColor. */
export function Icon({ name }) {
  const p = {
    terminal: <><polyline points="4 7 9 12 4 17" /><line x1="12" y1="17" x2="20" y2="17" /></>,
    qr: <><rect x="3" y="3" width="7" height="7" rx="1" /><rect x="14" y="3" width="7" height="7" rx="1" /><rect x="3" y="14" width="7" height="7" rx="1" /><path d="M14 14h3v3h-3zM20 14v.01M14 20h.01M17 20h4v-3" /></>,
    phone: <><rect x="6" y="2" width="12" height="20" rx="2.5" /><line x1="11" y1="18" x2="13" y2="18" /></>,
    link: <><path d="M10 14a4 4 0 0 0 5.66 0l3-3a4 4 0 0 0-5.66-5.66l-1 1" /><path d="M14 10a4 4 0 0 0-5.66 0l-3 3a4 4 0 0 0 5.66 5.66l1-1" /></>,
    refresh: <><path d="M20 11a8 8 0 1 0-2.3 5.7" /><polyline points="20 4 20 11 13 11" /></>,
    file: <><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" /><polyline points="14 3 14 8 19 8" /></>,
    lock: <><rect x="4" y="11" width="16" height="10" rx="2" /><path d="M8 11V7a4 4 0 0 1 8 0v4" /></>,
    key: <><circle cx="8" cy="15" r="4" /><path d="M11 12l9-9M17 6l3 3M15 8l2 2" /></>,
    wifi: <><path d="M2 9a15 15 0 0 1 20 0M5 12.5a10 10 0 0 1 14 0M8.5 16a5 5 0 0 1 7 0" /><circle cx="12" cy="19.5" r="1" /></>,
    eye: <><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></>,
    cookie: <><circle cx="12" cy="12" r="9" /><circle cx="9" cy="10" r="1" /><circle cx="14" cy="14" r="1" /><circle cx="15" cy="9" r="1" /></>,
    erase: <><path d="M20 20H8l-4-4 10-10 6 6-6 6" /></>,
    chain: <><circle cx="5" cy="12" r="2.5" /><circle cx="12" cy="12" r="2.5" /><circle cx="19" cy="12" r="2.5" /><line x1="7.5" y1="12" x2="9.5" y2="12" /><line x1="14.5" y1="12" x2="16.5" y2="12" /></>,
    shield: <><path d="M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6z" /></>,
    check: <><polyline points="5 12.5 10 17 19 7" /></>,
    chat: <><path d="M4 5h16v11H9l-5 4z" /><line x1="8" y1="9" x2="16" y2="9" /><line x1="8" y1="12" x2="13" y2="12" /></>,
    lanes: <><line x1="4" y1="6" x2="20" y2="6" /><line x1="4" y1="12" x2="20" y2="12" /><line x1="4" y1="18" x2="20" y2="18" /><circle cx="9" cy="6" r="1.6" /><circle cx="15" cy="12" r="1.6" /><circle cx="11" cy="18" r="1.6" /></>,
    compare: <><rect x="3" y="5" width="7" height="14" rx="1.5" /><rect x="14" y="5" width="7" height="14" rx="1.5" /><path d="M10 9h4M10 15h4" /></>,
    split: <><path d="M3 12h5l4-6h9M8 12l4 6h9M3 12h18" /></>,
  }[name];
  return (
    <svg className="icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor"
      strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {p}
    </svg>
  );
}

/** Circuit, drawn as wires: data pulses split across your networks and
 *  rejoin only at your machine. One wire drops out and the pulses reroute. */
export function WireDiagram() {
  const wires = [
    { y: 40, label: "Wi-Fi" },
    { y: 90, label: "Phone hotspot", down: true },
    { y: 140, label: "Ethernet" },
  ];
  return (
    <figure className="wires">
      <svg viewBox="0 0 640 180" role="img" aria-label="Your laptop sends pieces of your traffic over Wi-Fi, a phone hotspot and Ethernet at once. They rejoin only at your own machine. When the hotspot drops, the pieces reroute over the other two.">
        {wires.map((w) => (
          <g key={w.label} className={w.down ? "wire down" : "wire"}>
            <path d={`M120 90 C 180 90, 180 ${w.y}, 240 ${w.y} L 400 ${w.y} C 460 ${w.y}, 460 90, 520 90`} />
            <text x="320" y={w.y - 9} textAnchor="middle">{w.label}{w.down ? " (dropped)" : ""}</text>
            {[0, 1, 2].map((i) => <circle key={i} className={`pulse p${i}`} cx="250" cy={w.y} r="5" />)}
          </g>
        ))}
        <g className="end"><rect x="16" y="66" width="104" height="48" rx="10" /><text x="68" y="95" textAnchor="middle">your laptop</text></g>
        <g className="end home"><rect x="520" y="66" width="104" height="48" rx="10" /><text x="572" y="95" textAnchor="middle">your machine</text></g>
      </svg>
      <figcaption>Each network carries only scrambled pieces. They become your traffic again only on your own machine.</figcaption>
    </figure>
  );
}
