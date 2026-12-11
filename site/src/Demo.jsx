import { useEffect, useState } from "react";
import qrPath from "./qr-path.txt?raw";
import { usePrefersReducedMotion } from "./ui.jsx";

const CMD = "localplace 3000";

// Timeline, in ms from the start of a loop.
const T = { typeStart: 500, perChar: 70, output: 1800, qr: 2400, scan: 3600, paired: 5200, app: 6000, end: 10500 };

/**
 * A small looping demo: the command is typed, the QR code appears,
 * the phone scans it and opens the app. Static final frame when the
 * visitor prefers reduced motion. Decorative only (aria-hidden).
 */
export default function Demo() {
  const reduced = usePrefersReducedMotion();
  const [t, setT] = useState(reduced ? T.end : 0);

  useEffect(() => {
    if (reduced) { setT(T.end); return; }
    let start = performance.now();
    let raf;
    const tick = (now) => {
      let el = now - start;
      if (el > T.end) { start = now; el = 0; }
      setT(el);
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(raf);
  }, [reduced]);

  const typed = CMD.slice(0, Math.max(0, Math.floor((t - T.typeStart) / T.perChar)));
  const typing = t < T.output;
  const phase = t < T.scan ? "idle" : t < T.paired ? "scan" : t < T.app ? "paired" : "app";

  return (
    <div className="demo" aria-hidden="true">
      <div className="term">
        <div className="term-bar"><i /><i /><i /><span>~/my-app</span></div>
        <div className="term-body">
          <div><span className="prompt">$</span> {typed}{typing && <span className="caret" />}</div>
          <div className={`fade ${t >= T.output ? "on" : ""}`}>
            <div className="muted mt">sharing localhost:3000 on Wi-Fi</div>
          </div>
          <div className={`qr-row fade ${t >= T.qr ? "on" : ""}`}>
            <svg className="qr" viewBox="-2 -2 29 29" shapeRendering="crispEdges">
              <rect x="-2" y="-2" width="29" height="29" fill="#fff" />
              <path fill="#111" d={qrPath} />
            </svg>
            <div className="qr-side">
              <span className="accent">← scan with your phone</span>
              <span className="muted">or open<br />192.168.1.42:7777</span>
            </div>
          </div>
          <div className={`fade ${phase === "paired" || phase === "app" ? "on" : ""}`}>
            <span className="muted">21:04:12</span> <span className="okc">connected</span> iPhone
          </div>
        </div>
      </div>

      <div className={`phone ${phase}`}>
        <div className="phone-screen">
          <div className="cam">
            <div className="cam-frame" />
            <span>Point at the QR code</span>
          </div>
          <div className="ph-paired">
            <span className="tick">✓</span>
            <b>Paired</b>
            <span>This phone is remembered</span>
          </div>
          <div className="ph-app">
            <div className="ph-url">192.168.1.42:7777</div>
            <div className="ph-h" />
            <div className="ph-l" /><div className="ph-l s" />
            <div className="ph-card" />
            <div className="ph-l" /><div className="ph-l s" />
          </div>
        </div>
      </div>
    </div>
  );
}
