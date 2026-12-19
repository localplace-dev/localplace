import { useEffect, useRef } from "react";

// A quiet space background: a fixed canvas of stars that twinkle and drift
// very slowly, with an occasional shooting star. Decorative only.
//
// Responsible by design: still stars and no shooting stars when the visitor
// prefers reduced motion; ~30 fps cap; nothing runs while the tab is hidden
// (requestAnimationFrame pauses); star count scales with the screen.
export default function Starfield() {
  const ref = useRef(null);

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas.getContext("2d");
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const dark = window.matchMedia("(prefers-color-scheme: dark)");
    let w = 0, h = 0, dpr = 1, stars = [], shooting = null, nextShot = 0, raf = 0, last = 0;

    const rand = (a, b) => a + Math.random() * (b - a);

    function resize() {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      w = window.innerWidth;
      h = window.innerHeight;
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      const count = Math.min(240, Math.round((w * h) / 7000));
      stars = Array.from({ length: count }, () => ({
        x: rand(0, w), y: rand(0, h),
        r: Math.random() < 0.08 ? rand(1.1, 1.6) : rand(0.35, 0.95),
        base: rand(0.35, 0.95),
        tw: rand(0.4, 1.4),        // twinkle speed
        ph: rand(0, Math.PI * 2),  // twinkle phase
        depth: rand(0.2, 1),       // nearer stars drift a little faster
      }));
      draw(performance.now(), true);
    }

    // ?stars in the address bar fires them every 1.5s, to preview the effect.
    const preview = new URLSearchParams(window.location.search).has("stars");
    function scheduleShot(now) {
      nextShot = now + (preview ? 1500 : rand(8000, 18000));
    }

    function launch(now) {
      const fromLeft = Math.random() < 0.5;
      const angle = rand(0.25, 0.5); // gently downward
      const speed = rand(0.55, 0.85); // px per ms
      shooting = {
        x: fromLeft ? rand(-40, w * 0.4) : rand(w * 0.6, w + 40),
        y: rand(-20, h * 0.35),
        vx: (fromLeft ? 1 : -1) * Math.cos(angle) * speed,
        vy: Math.sin(angle) * speed,
        start: now,
        life: rand(900, 1300),
      };
    }

    function draw(now, still) {
      const isDark = true; // the site is always a night sky
      ctx.clearRect(0, 0, w, h);
      const t = now / 1000;
      for (const s of stars) {
        // Drift: a few pixels per minute, wrapping at the edges.
        const x = still ? s.x : (s.x + t * 1.2 * s.depth) % (w + 4);
        const tw = still ? 1 : 0.75 + 0.25 * Math.sin(t * s.tw + s.ph);
        const a = s.base * tw * (isDark ? 1 : 0.28);
        ctx.fillStyle = isDark ? `rgba(220,230,255,${a})` : `rgba(40,55,90,${a})`;
        ctx.beginPath();
        ctx.arc(x, s.y, s.r, 0, Math.PI * 2);
        ctx.fill();
      }
      if (shooting) {
        const age = now - shooting.start;
        if (age > shooting.life) {
          shooting = null;
        } else {
          const p = age / shooting.life;
          const x = shooting.x + shooting.vx * age;
          const y = shooting.y + shooting.vy * age;
          const len = 140;
          const fade = Math.sin(Math.PI * p); // in, then out
          const tx = x - (shooting.vx / Math.hypot(shooting.vx, shooting.vy)) * len;
          const ty = y - (shooting.vy / Math.hypot(shooting.vx, shooting.vy)) * len;
          const g = ctx.createLinearGradient(x, y, tx, ty);
          const c = isDark ? "200,220,255" : "60,90,160";
          g.addColorStop(0, `rgba(${c},${0.9 * fade * (isDark ? 1 : 0.5)})`);
          g.addColorStop(1, `rgba(${c},0)`);
          ctx.strokeStyle = g;
          ctx.lineWidth = 1.4;
          ctx.lineCap = "round";
          ctx.beginPath();
          ctx.moveTo(x, y);
          ctx.lineTo(tx, ty);
          ctx.stroke();
        }
      }
    }

    function frame(now) {
      raf = requestAnimationFrame(frame);
      if (now - last < 33) return; // ~30 fps is plenty for a background
      if ((document.documentElement.dataset.theme || "").startsWith("classic")) return; // hidden in the classic look
      last = now;
      if (!shooting && now > nextShot) {
        launch(now);
        scheduleShot(now);
      }
      draw(now, false);
    }

    function start() {
      cancelAnimationFrame(raf);
      if (motion.matches) {
        shooting = null;
        draw(performance.now(), true);
        return;
      }
      scheduleShot(performance.now() - 6000); // first one a few seconds in
      raf = requestAnimationFrame(frame);
    }

    resize();
    start();
    window.addEventListener("resize", resize);
    motion.addEventListener("change", start);
    dark.addEventListener("change", () => draw(performance.now(), motion.matches));
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("resize", resize);
      motion.removeEventListener("change", start);
    };
  }, []);

  return <canvas ref={ref} className="starfield" aria-hidden="true" />;
}
