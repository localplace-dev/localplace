// The night sky behind the command center, same as localplace.dev: stars
// that twinkle and drift very slowly, and now and then a shooting star.
// Still when the person prefers reduced motion; ~30 fps; pauses when hidden.
(function () {
  const canvas = document.createElement("canvas");
  canvas.className = "starfield";
  canvas.setAttribute("aria-hidden", "true");
  document.body.prepend(canvas);
  const ctx = canvas.getContext("2d");
  const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
  let w = 0, h = 0, stars = [], shooting = null, nextShot = 0, raf = 0, last = 0;
  const rand = (a, b) => a + Math.random() * (b - a);

  function resize() {
    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    w = window.innerWidth; h = window.innerHeight;
    canvas.width = Math.round(w * dpr); canvas.height = Math.round(h * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const count = Math.min(220, Math.round((w * h) / 7000));
    stars = Array.from({ length: count }, () => ({
      x: rand(0, w), y: rand(0, h),
      r: Math.random() < 0.08 ? rand(1.1, 1.6) : rand(0.35, 0.95),
      base: rand(0.35, 0.95), tw: rand(0.4, 1.4), ph: rand(0, Math.PI * 2), depth: rand(0.2, 1),
    }));
    draw(performance.now(), true);
  }

  function draw(now, still) {
    ctx.clearRect(0, 0, w, h);
    const t = now / 1000;
    for (const s of stars) {
      const x = still ? s.x : (s.x + t * 1.2 * s.depth) % (w + 4);
      const tw = still ? 1 : 0.75 + 0.25 * Math.sin(t * s.tw + s.ph);
      ctx.fillStyle = `rgba(220,230,255,${s.base * tw})`;
      ctx.beginPath(); ctx.arc(x, s.y, s.r, 0, Math.PI * 2); ctx.fill();
    }
    if (!shooting) return;
    const age = now - shooting.start;
    if (age > shooting.life) { shooting = null; return; }
    const fade = Math.sin(Math.PI * age / shooting.life);
    const x = shooting.x + shooting.vx * age, y = shooting.y + shooting.vy * age;
    const n = Math.hypot(shooting.vx, shooting.vy);
    const tx = x - (shooting.vx / n) * 140, ty = y - (shooting.vy / n) * 140;
    const g = ctx.createLinearGradient(x, y, tx, ty);
    g.addColorStop(0, `rgba(200,220,255,${0.9 * fade})`); g.addColorStop(1, "rgba(200,220,255,0)");
    ctx.strokeStyle = g; ctx.lineWidth = 1.4; ctx.lineCap = "round";
    ctx.beginPath(); ctx.moveTo(x, y); ctx.lineTo(tx, ty); ctx.stroke();
  }

  function frame(now) {
    raf = requestAnimationFrame(frame);
    if ((document.documentElement.dataset.theme || "").startsWith("classic")) return; // hidden in the classic looks
    if (now - last < 33) return;
    last = now;
    if (!shooting && now > nextShot) {
      const left = Math.random() < 0.5, ang = rand(0.25, 0.5), sp = rand(0.55, 0.85);
      shooting = { x: left ? rand(-40, w * 0.4) : rand(w * 0.6, w + 40), y: rand(-20, h * 0.35),
        vx: (left ? 1 : -1) * Math.cos(ang) * sp, vy: Math.sin(ang) * sp, start: now, life: rand(900, 1300) };
      nextShot = now + rand(8000, 18000);
    }
    draw(now, false);
  }

  function start() {
    cancelAnimationFrame(raf);
    if (motion.matches) { shooting = null; draw(performance.now(), true); return; }
    nextShot = performance.now() + 4000;
    raf = requestAnimationFrame(frame);
  }

  resize(); start();
  window.addEventListener("resize", resize);
  motion.addEventListener("change", start);
})();
