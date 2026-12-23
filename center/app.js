// localplace command center. Talks only to the program that served it.
"use strict";

const $ = (s) => document.querySelector(s);
let busy = false;
let lastState = null; // the newest state, for handlers outside render
let last = ""; // redraw only when something changed, so clicks never land on a button being replaced

async function api(path, body) {
  const opts = body === undefined ? {} : {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Localplace": "1" },
    body: JSON.stringify(body),
  };
  const res = await fetch(path, opts);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `Something went wrong (${res.status}).`);
  return data;
}

function showError(msg) {
  // While the sign-in box is open, say it there: the page behind is covered.
  const d = $("#acct-dialog");
  const inBox = d && d.open && msg;
  const el = $(inBox ? "#dialog-error" : "#error");
  el.textContent = msg || "";
  el.hidden = !msg;
  if (!msg && d) $("#dialog-error").hidden = true;
}

async function act(path, body) {
  busy = true;
  showError("");
  try {
    render(await api(path, body));
  } catch (e) {
    showError(e.message);
  } finally {
    busy = false;
  }
}

function el(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  Object.assign(e, props);
  for (const k of kids) e.append(k);
  return e;
}

function copyButton(text, label = "Copy") {
  const b = el("button", { type: "button", className: "ghost small", textContent: label });
  b.onclick = async () => {
    try { await navigator.clipboard.writeText(text); b.textContent = "Copied"; setTimeout(() => (b.textContent = label), 1200); } catch { /* ignore */ }
  };
  return b;
}

function homeCard(s) {
  const node = renderShare(s, false);
  node.querySelector(".share-head").remove();
  node.className = "";
  node.querySelectorAll(".devices button").forEach((b, i) => { b.onclick = () => act("/api/phone-home-forget", { id: s.devices[i].id }); });
  return node;
}
function renderShare(s, hasPrivvy) {
  const node = $("#share-tpl").content.firstElementChild.cloneNode(true);
  node.querySelector(".target").textContent = s.target;
  node.querySelector(".dot").classList.toggle("down", !s.appUp);
  node.querySelector(".app-state").textContent = s.appUp ? "shared on your Wi-Fi" : "your app isn't running yet";
  node.querySelector(".stop").onclick = () => act("/api/stop", { port: s.port });
  const pv = node.querySelector(".privvy");
  pv.hidden = !hasPrivvy;
  pv.onclick = () => act("/api/privvy", { port: s.port });
  node.querySelector(".privvy-get").hidden = hasPrivvy;
  // The SVG comes from our own server (qrSVG), never from user input.
  node.querySelector(".qr").innerHTML = s.qr;

  const links = node.querySelector(".links");
  s.links.slice(0, 3).forEach((l) => links.append(el("li", {}, el("code", { textContent: l, title: l }), copyButton(l))));

  node.querySelector(".limit").textContent = s.limit ? `(free: ${s.limit} phone)` : "";
  const devs = node.querySelector(".devices");
  if (s.devices.length === 0) devs.append(el("li", { className: "empty", textContent: "None yet. Scan the code to pair your phone." }));
  for (const d of s.devices) {
    const forget = el("button", { type: "button", className: "ghost small", textContent: "Forget" });
    forget.onclick = () => act("/api/forget", { port: s.port, id: d.id });
    devs.append(el("li", {}, el("span", { textContent: `${d.name} · ${d.ip} · ${d.lastSeen}` }), forget));
  }
  const notes = node.querySelector(".notes");
  (s.notes || []).filter((n) => !n.startsWith("  ")).slice(0, 3).forEach((n) => notes.append(el("li", { textContent: n })));
  return node;
}


// ---------------------------------------------------------------- new sections

const openLanes = new Set(); // which lane records are expanded, kept across redraws

function ago(ms) {
  const s = Math.max(0, Math.round((Date.now() - ms) / 1000));
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s >= 172800) return `${Math.floor(s / 86400)} days ago`;
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m ago`;
}
function agoSpan(ms) {
  const e = el("span", { className: "ago", textContent: ago(ms) });
  e.dataset.when = ms;
  return e;
}
setInterval(() => document.querySelectorAll(".ago").forEach((e) => (e.textContent = ago(+e.dataset.when))), 5000);

function cmdBox(text) { return el("pre", { className: "cmd", textContent: text }); }

function renderLane(l, hasPrivvy) {
  const key = `${l.port}:${l.name}`;
  const d = el("details", { className: "lane", open: openLanes.has(key) });
  d.addEventListener("toggle", () => (d.open ? openLanes.add(key) : openLanes.delete(key)));
  const sum = el("summary");
  sum.append(el("span", { className: "dot" + (l.running ? "" : " down") }), el("span", { className: "name", textContent: l.name }),
    el("span", { className: "grow", textContent: [l.branch && `branch ${l.branch}`, l.change, `localhost:${l.port}`].filter(Boolean).join(" · ") }));
  if (l.steps === 0) sum.append(el("span", { className: "pill", textContent: "not tested yet" }));
  if (l.pass) sum.append(el("span", { className: "pill ok", textContent: `${l.pass} passing` }));
  if (l.fail) sum.append(el("span", { className: "pill bad", textContent: `${l.fail} failing` }));
  if (l.testers) sum.append(el("span", { className: "pill", textContent: `${l.testers} tester${l.testers === 1 ? "" : "s"}${l.tally ? " · " + l.tally : ""}` }));
  if (hasPrivvy && l.running) {
    const b = el("button", { type: "button", className: "ghost small", textContent: "Open in privvy" });
    b.onclick = (e) => { e.preventDefault(); act("/api/lane-privvy", { port: l.port }); };
    sum.append(b);
  }
  d.append(sum);
  const ol = el("ul", { className: "record" });
  if (!l.record.length) ol.append(el("li", { className: "muted", textContent: "Nothing tested in this lane yet." }));
  for (const it of l.record) {
    const words = ["note", "commit", "vote", "verdict"].includes(it.kind);
    const mark = words ? "" : it.ok ? "✓" : "✗";
    const detail = el("span", { className: "d" });
    detail.append([it.detail, it.rev && `@${it.rev}`].filter(Boolean).join(" · ") + (it.detail || it.rev ? " · " : ""), agoSpan(it.when));
    const by = (it.by || "").startsWith("team:") ? it.by.slice(5) : it.by === "you" ? "you" : it.by === "agent" ? "agent" : "";
    ol.append(el("li", {}, el("span", { className: "k", textContent: `#${it.n} ${by || it.kind}` }),
      el("span", { className: "m " + (it.ok ? "ok" : "bad"), textContent: mark }), el("span", { textContent: it.what }), detail));
  }
  d.append(ol);
  return d;
}

function renderAgents(st) {
  const box = $("#agent-list");
  const lim = st.limits || {};
  $("#lane-limit").textContent = lim.lanes ? `Free: ${lim.lanes} lanes at once` : "";
  if (!st.agents || !st.agents.length) {
    const e = el("div", { className: "empty-box" });
    e.append(el("p", { className: "muted", textContent: "No AI agent is using localplace right now. Connect one, and every version it tries shows up here as a lane, with what it tested and what it found." }),
      cmdBox("claude mcp add localplace -- localplace mcp"));
    box.replaceChildren(e);
    return;
  }
  box.replaceChildren(...st.agents.map((a) => {
    const n = el("div", { className: "agent" });
    const head = el("div", { className: "agent-head" });
    const left = el("span", { className: "muted" });
    const folder = (a.dir || "?").split(/[\\/]/).filter(Boolean).pop() || a.dir;
    left.append("Agent in ", el("code", { textContent: folder, title: a.dir }));
    const right = el("span", { className: "muted" });
    right.append(a.privvyOpen ? "workspace open in privvy · " : "", "connected ", agoSpan(a.started));
    head.append(left, right);
    n.append(head);
    if (!a.lanes.length) n.append(el("p", { className: "muted small", textContent: "No lanes yet. The agent starts one per version it wants to try." }));
    a.lanes.forEach((l) => n.append(renderLane(l, st.hasPrivvy)));
    n.append(el("p", { className: "muted small", textContent: "Test records are kept in memory only. Each one is gone when its lane stops." }));
    return n;
  }));
}

function renderCircuit(st) {
  const box = $("#circuit-body");
  const c = st.circuit;
  if (!c) {
    box.replaceChildren(el("div", { className: "empty-box" },
      el("p", { className: "muted", textContent: "A closed circuit between your own machines: your laptop browses through your home computer over every network it has at once, and each piece is split across them (Scatter), so no one network carries a whole piece. In testing now." }),
      el("a", { className: "link", href: "https://localplace.dev/pro/", target: "_blank", rel: "noopener noreferrer", textContent: "Part of Pro" })));
    return;
  }
  const parts = [];
  if (c.locked) parts.push(el("p", { className: "muted", textContent: "Sign in below to use Circuit (Pro)." }));
  if (!c.configured) {
    parts.push(el("p", { className: "muted", textContent: `Not set up on this machine (${c.machine}). On the machine that will host:` }),
      cmdBox("localplace circuit host"),
      el("p", { className: "muted small", textContent: "Then on your other machine, pair with the code it gives you:" }),
      cmdBox("localplace circuit pair <code>"));
  } else {
    const kv = el("ul", { className: "kv" });
    kv.append(el("li", {}, el("span", { textContent: "This machine" }), el("b", { textContent: c.machine })));
    const live = c.live || [];
    if (!live.length) kv.append(el("li", {}, el("span", { textContent: "Status" }), el("span", { className: "muted", textContent: "member, not running. Host: localplace circuit host · Browse: localplace circuit browse" })));
    for (const r of live) {
      if (r.role === "host") {
        kv.append(el("li", {}, el("span", { textContent: "Hosting" }), el("span", { className: "pill " + (r.up ? "ok" : "bad"), textContent: r.up ? `up · ${r.streams} connections` : "relay reconnecting" })));
      } else {
        kv.append(el("li", {}, el("span", { textContent: "Browsing via" }), el("b", { textContent: r.host || "connecting…" })));
        const links = el("span", { className: "links-up" });
        (r.links || []).forEach((l) => links.append(el("span", { className: "pill " + (l.up ? "ok" : "bad"), textContent: `${l.name} ${l.up ? "up" : "down"}` })));
        kv.append(el("li", {}, el("span", { textContent: "Networks" }), links));
        kv.append(el("li", {}, el("span", { textContent: "Mode" }), el("span", { textContent: `${r.mode} · rtt ${r.rtt} · ${r.streams} connections${r.switches ? ` · host moved ${r.switches}×` : ""}` })));
      }
    }
    kv.append(el("li", {}, el("span", { textContent: "Relay" }), el("code", { className: "small", textContent: c.relay })));
    parts.push(kv);
    parts.push(el("p", { className: "muted small", textContent: "To make this machine the host, run localplace circuit host here. Your other machines follow it automatically." }));
  }
  box.replaceChildren(...parts);
}

function renderSavings(st) {
  const box = $("#savings-body");
  const s = st.savings;
  if (!s) {
    box.replaceChildren(el("p", { className: "muted empty-box", textContent: "Once an AI agent uses localplace, this counts what it did here: commands run and pages checked in one step, and how much output localplace read so the agent didn't have to." }));
    return;
  }
  const stat = (v, label) => el("div", { className: "stat" }, el("b", { textContent: v }), el("span", { textContent: label }));
  const grid = el("div", { className: "stats" }, stat(s.sessions, `agent sessions since ${s.since}`), stat(s.calls, "tool calls"),
    stat(s.actions, "commands and checks run"), stat(s.held, "tokens read here, not by the agent"));
  const kv = el("ul", { className: "kv" });
  (s.tools || []).slice(0, 6).forEach((t) => kv.append(el("li", {}, el("code", { textContent: t.name }), el("span", { className: "muted", textContent: `${t.calls} call${t.calls === 1 ? "" : "s"}${t.held !== "0" ? ` · ${t.held} held back` : ""}` }))));
  box.replaceChildren(grid, kv, el("p", { className: "muted small", textContent: "Token counts are estimates. Full receipt: localplace savings" }));
}

function renderDevices(st) {
  const list = $("#device-list");
  const ds = st.devices || [];
  $("#device-count").textContent = ds.length ? `${ds.length} across your apps` : "";
  if (!ds.length) { list.replaceChildren(el("li", { className: "empty", textContent: "None yet. Share an app and scan its code with your phone." })); return; }
  list.replaceChildren(...ds.map((d) => {
    const forget = el("button", { type: "button", className: "ghost small", textContent: "Forget" });
    forget.onclick = () => act("/api/forget", { port: d.port, id: d.id });
    return el("li", {}, el("span", { textContent: `${d.name} · ${d.ip} · ${d.app} · last seen ${d.lastSeen}` }), forget);
  }));
}

function render(st) {
  const sig = JSON.stringify(st) + "|" + signinEmail; // the sign-in step is this page's own state
  if (sig === last) return;
  last = sig;
  $("#edition").textContent = st.proActive ? "Pro" : "Free";
  applyLook(st.theme || "space");
  $("#version").textContent = `Version ${st.version}`;

  renderAgents(st);
  renderNav(st);
  renderInbox(st);
  renderConnect(st);
  renderRules(st);
  lastState = st;
  renderAsk(st);
  renderCircuit(st);
  renderSavings(st);
  renderDevices(st);

  const shares = $("#shares");
  shares.replaceChildren(...(st.shares || []).map((s) => renderShare(s, st.hasPrivvy)));

  const home = st.phoneHome;
  $("#home-switch").textContent = home ? "Turn off" : "Turn on";
  $("#home-switch").onclick = () => act("/api/phone-home", { on: !home });
  $("#home-share").replaceChildren(...(home ? [homeCard(home)] : []));

  renderSleep(st);
  renderApps(st);
  renderHomes(st);
  const off = (st.phone || []).filter((a) => !a.on);
  $("#phone-off").hidden = off.length === 0;
  $("#phone-off-list").replaceChildren(...off.map((a) => {
    const b = el("button", { type: "button", textContent: "Turn on" });
    b.onclick = () => act("/api/share", { port: a.port });
    const bits = [a.devices === 1 ? "1 phone paired" : a.devices ? `${a.devices} phones paired` : "no phone paired yet"];
    if (!a.appUp) bits.push("app not running");
    return el("p", { className: "phone-row" }, el("b", { textContent: a.target }), el("span", { className: "muted", textContent: " · " + bits.join(" · ") + " " }), b);
  }));

  const det = $("#detected");
  if (st.detected.length) {
    det.replaceChildren(...st.detected.map((p) => {
      const b = el("button", { type: "button", textContent: "Share" });
      b.onclick = () => act("/api/share", { port: p });
      return el("span", { className: "chip" }, `localhost:${p}`, b);
    }));
  } else {
    det.replaceChildren(el("p", { className: "hint muted", textContent: "No running apps found on the usual ports. Start your dev server, or type its port." }));
  }

  $("#login-row").hidden = !st.loginSupported;
  $("#login").checked = st.startAtLogin;

  $("#license-msg").textContent = (st.canSignIn && !st.proActive)
    ? "Pro features are off. Sign in with the email on your plan."
    : st.proMessage || (st.edition === "free"
    ? "Free: this computer and one phone per app."
    : "No license yet. Pro features are off.");
  $("#get-pro").hidden = st.proActive;
  const signedOut = !st.proActive;
  $("#free-signin").hidden = st.canSignIn || st.proActive;
  $("#account-link").href = "https://localplace.dev/#install";
  $("#signin").hidden = !st.canSignIn || !signedOut || signinEmail !== "";
  $("#signin-code").hidden = !st.canSignIn || !signedOut || signinEmail === "";
  $("#signin-msg").hidden = !st.canSignIn || !signedOut || signinEmail === "";
  $("#key-box").hidden = !st.canActivate || st.proActive;
  if (st.proActive) signinEmail = "";

  // The account, top right: Sign in, or who you are and Sign out.
  const btn = $("#acct-btn");
  btn.hidden = !st.canSignIn;
  $("#acct-who").hidden = !st.proActive || !st.accountEmail;
  $("#acct-who").textContent = st.proActive ? `${st.accountPlan} · ${st.accountEmail}` : "";
  btn.textContent = st.proActive ? "Sign out" : "Sign in";
  btn.className = st.proActive ? "ghost" : "";
  if (st.proActive && $("#acct-dialog").open) $("#acct-dialog").close();
  if (!opened && st.canSignIn && !st.proActive && location.hash === "#signin") { opened = true; openSignIn(); }
}

var signinEmail = ""; // set once a code was sent (var: render reads it before this line runs)
var opened = false;    // #signin opened the dialog once already

function openSignIn() {
  const d = $("#acct-dialog");
  if (!d.open) d.showModal();
  (signinEmail ? $("#code") : $("#email")).focus();
}

async function refresh() {
  if (busy || document.hidden) return;
  let st;
  try {
    st = await api("/api/state");
  } catch (e) {
    showError("localplace isn't running anymore. Open it again from your applications.");
    return;
  }
  try {
    render(st);
  } catch (e) {
    console.error(e);
    showError("This page hit a problem showing that. Reload it, and tell us if it keeps happening.");
  }
}

$("#add").addEventListener("submit", (e) => {
  e.preventDefault();
  const port = parseInt($("#port").value, 10);
  if (!(port >= 1 && port <= 65535)) return showError("Type the port your app runs on, for example 3000.");
  $("#port").value = "";
  act("/api/share", { port });
});
$("#activate").addEventListener("submit", (e) => {
  e.preventDefault();
  const key = $("#key").value.trim();
  if (!key) return;
  act("/api/activate", { key }).then(() => ($("#key").value = ""));
});
$("#acct-btn").addEventListener("click", () => {
  if ($("#acct-btn").textContent === "Sign out") act("/api/signout", {});
  else openSignIn();
});
$("#acct-close").addEventListener("click", () => $("#acct-dialog").close());
$("#signin").addEventListener("submit", async (e) => {
  e.preventDefault();
  const email = $("#email").value.trim();
  if (!email.includes("@")) return showError("Type the email on your Pro or Company plan.");
  busy = true;
  showError("");
  try {
    await api("/api/signin/start", { email });
    signinEmail = email;
    $("#signin-msg").textContent = `If there's a localplace plan for ${email}, a code is on its way. It works for 15 minutes. `;
    const again = el("a", { className: "link", href: "#", textContent: "Use another email" });
    again.addEventListener("click", (ev) => { ev.preventDefault(); signinEmail = ""; refresh(); });
    $("#signin-msg").append(again);
  } catch (err) {
    showError(err.message);
  } finally {
    busy = false;
    refresh();
  }
  $("#code").focus();
});
$("#signin-code").addEventListener("submit", (e) => {
  e.preventDefault();
  const code = $("#code").value.trim();
  if (!code) return;
  act("/api/signin/verify", { email: signinEmail, code }).then(() => ($("#code").value = ""));
});
// The look (Space, Classic, Classic dark): one setting for localplace and
// privvy, saved by localplace so privvy and the sidebar follow it.
let lookNow = document.documentElement.dataset.theme || "space";
function applyLook(t) {
  const el = document.documentElement;
  if (t === "space") delete el.dataset.theme; else el.dataset.theme = t;
  if ($("#look").value !== t) $("#look").value = t;
  if (t !== lookNow) {
    lookNow = t;
    const f = $("#lv-frame");
    if (f.getAttribute("src")) f.src = f.src; // the version sidebar, in the new look
  }
}
// Saved first, then shown: the version sidebar reloads from localplace in the new look.
$("#look").addEventListener("change", (e) => act("/api/theme", { name: e.target.value }));
$("#login").addEventListener("change", (e) => act("/api/login", { on: e.target.checked }));
$("#quit").addEventListener("click", async () => {
  try { await api("/api/quit", {}); } catch { /* it's quitting */ }
  document.body.replaceChildren(el("main", {}, el("p", { className: "card", textContent: "localplace has quit. Sharing is off. You can close this tab." })));
});

// The left column: Home, Agent talk, and every branch an agent runs. A
// branch opens its sidebar (Talk and Lane), the same page privvy shows.
let view = "home";      // home (Apps) | inbox | talk | sharing | circuit | settings | lane
let viewLane = null;    // {key, name, branch, port, panel} while a branch is open

function laneKey(a, l) { return a.dir + "|" + l.name; }

// Every app on this computer: found by what's listening, remembered after.
const appWord = { up: "up", starting: "starting…", silent: "running, but not answering", crashed: "crashed", blocked: "port taken", off: "off" };
let armed = ""; // the app whose Stop was clicked once
let appEditing = "";

function button(text, cls, fn, title) {
  const b = el("button", { type: "button", className: cls, textContent: text });
  if (title) b.title = title;
  b.onclick = fn;
  return b;
}
function appAct(id, what, extra, btn) {
  if (btn) { btn.disabled = true; btn.textContent = { start: "Starting…", stop: "Stopping…", restart: "Restarting…" }[what] || btn.textContent; }
  last = "";
  return act("/api/app", { id, act: what, ...extra }).then(() => { if (btn) { last = ""; if (lastState) render(lastState); } });
}
function renderApp(a, st) {
  const live = ["up", "starting", "silent"].includes(a.status);
  const row = el("article", { className: "app-row " + a.status });
  const facts = [`localhost:${a.port}`];
  if (a.branch) facts.push(a.branch + (a.changed ? ` · ${a.changed} uncommitted` : ""));
  const name = el("div", { className: "app-name" }, el("span", { className: "dot " + (a.status === "up" ? "" : live ? "wait" : a.status === "off" ? "idle" : "down") }),
    el("b", { textContent: a.name }), el("span", { className: "app-state " + a.status, textContent: appWord[a.status] || a.status }));
  const meta = el("div", { className: "muted small app-meta", textContent: facts.join(" · ") });
  if (live && a.since) meta.append(" · ", el("span", { textContent: "started " }), agoSpan(a.since));
  const dir = el("div", { className: "muted small app-dir", textContent: a.dir, title: a.dir });
  const left = el("div", { className: "app-main" }, name, meta, dir);

  const tags = el("div", { className: "app-tags" });
  if (a.open && live) {
    const t = el("span", { className: "pill warn", textContent: "open to your Wi-Fi" });
    t.title = "This app listens on every network address, so other devices on this network can open it directly, without pairing (unless a firewall stops them). Start it on 127.0.0.1 to close that; your paired phone still works through localplace.";
    tags.append(t);
  }
  if (a.pageErrs) tags.append(el("span", { className: "pill bad", textContent: `${a.pageErrs} page error${a.pageErrs === 1 ? "" : "s"}` }));
  if (a.service) tags.append(el("span", { className: "pill", textContent: "service" }));
  if (live && !a.ours && !a.service && !a.leftover) tags.append(el("span", { className: "pill", textContent: "started outside localplace" }));
  if (tags.childElementCount) left.append(tags);
  if (a.status === "blocked") left.append(el("p", { className: "small app-why", textContent: `Port ${a.port} is being used by ${a.blocker}.` }));
  if (a.status === "crashed") {
    left.append(el("p", { className: "small app-why", textContent: (a.gaveUp ? "It kept crashing, so localplace stopped restarting it. " : "") + (a.exit ? `It stopped: ${a.exit}.` : "It isn't running anymore.") }));
    if ((a.lastLines || []).length) left.append(el("pre", { className: "app-last", textContent: a.lastLines.join("\n") }));
  }

  const acts = el("div", { className: "app-acts" });
  if (a.status === "up" && !a.service) {
    if (st.hasPrivvy) acts.append(button("Open", "small", () => act("/api/app-open", { id: a.id }), "Open in privvy, with its log and page errors beside it"));
    else acts.append(el("a", { className: "button small", textContent: "Open", href: `http://localhost:${a.port}/`, target: "_blank", rel: "noopener noreferrer" }));
  }
  if (!live && a.status !== "blocked" && !a.leftover) acts.append(a.confirmed
    ? button("Start", "small", (e) => appAct(a.id, "start", {}, e.target))
    : button("Set up and start", "small", () => openAppForm(a)));
  if (live && a.ours) acts.append(button("Restart", "ghost small", (e) => appAct(a.id, "restart", {}, e.target)));
  if (live || a.status === "crashed" && a.keep && !a.gaveUp) {
    const sure = a.ours || armed === a.id;
    acts.append(button(armed === a.id ? "Yes, stop it" : "Stop", "ghost small", (e) => {
      if (sure) { armed = ""; appAct(a.id, "stop", {}, e.target); return; }
      armed = a.id; last = ""; render(lastState);
      setTimeout(() => { if (armed === a.id) { armed = ""; last = ""; render(lastState); } }, 5000);
    }, a.ours ? "" : "localplace didn't start this one"));
  }
  if (["crashed", "silent"].includes(a.status) || a.pageErrs) acts.append(a.fix
    ? el("span", { className: "pill", textContent: a.fix === "taken" ? "an agent is fixing it" : "asked an agent to fix it" })
    : button("Ask an agent to fix it", "ghost small", () => { last = ""; act("/api/app-fix", { id: a.id }); }, "Sends what broke to your agent. The fix lands in your Inbox as a version to try."));
  if (a.hasLog) acts.append(button("Log", "ghost small", () => openLog(a)));
  if (!a.service && !a.leftover && a.status !== "blocked") {
    const on = (st.phone || []).some((p) => p.port === a.port && p.on);
    acts.append(button(on ? "On your phone ✓" : "Show on phone", "ghost small", () => on ? setView("sharing") : act("/api/share", { port: a.port }).then(() => setView("sharing"))));
  }
  row.append(left, acts);
  if (a.confirmed) {
    const box = el("input", { type: "checkbox", checked: a.keep });
    box.onchange = () => appAct(a.id, "keep", { on: box.checked });
    const foot = el("div", { className: "app-foot small" }, el("label", { className: "auto-row" }, box, " Keep it running"),
      button("Change how it starts", "linkish", () => openAppForm(a)));
    if (!live) foot.append(button("Remove from list", "linkish", () => appAct(a.id, "forget")));
    row.append(foot);
  } else if (a.status === "off") {
    row.append(el("div", { className: "app-foot small" }, button("Remove from list", "linkish", () => appAct(a.id, "forget"))));
  }
  return row;
}
function homeAct(h, what, extra, btn, busy) {
  if (btn) { btn.disabled = true; btn.textContent = busy; }
  $("#home-error").hidden = true;
  return api("/api/home", { id: h.id, act: what, ...extra }).then((st) => { last = ""; render(st); }).catch((e) => {
    $("#home-error").textContent = `${h.name}: ${e.message}`; $("#home-error").hidden = false;
    last = ""; if (lastState) render(lastState);
  });
}
function renderHomes(st) {
  const all = st.homes || [];
  $("#homes").hidden = !all.length;
  $("#home-list").replaceChildren(...all.map((h) => {
    const row = el("article", { className: "app-row" });
    const left = el("div", { className: "app-main" }, el("div", { className: "app-name" }, el("span", { className: "dot " + (!h.on ? "idle" : h.ok ? "" : "wait") }), el("b", { textContent: h.name })),
      el("div", { className: "muted small", textContent: h.on ? h.say : "no home yet" }), el("div", { className: "muted small app-dir", textContent: h.root, title: h.root }));
    const acts = el("div", { className: "app-acts" });
    if (!h.on) { const b = button("Make a home", "ghost small", () => homeAct(h, "on", {}, b, "Copying…")); acts.append(b); row.append(left, acts); return row; }
    if (h.canSend) { const b = button(`Send to ${h.up}`, "ghost small", () => homeAct(h, "send", {}, b, "Sending…"), `Pushes ${h.branch}, and nothing else`); acts.append(b); }
    acts.append(copyButton(`git clone "${h.path}"`, "Copy clone command"), button("Turn off", "ghost small", () => homeAct(h, "off")));
    row.append(left, acts);
    if (h.up) {
      const box = el("input", { type: "checkbox", checked: h.auto });
      box.onchange = () => homeAct(h, "auto", { on: box.checked });
      row.append(el("div", { className: "app-foot small" }, el("label", { className: "auto-row" }, box, ` Send ${h.branch} to ${h.up} by itself, 2 minutes after a commit`)));
    }
    return row;
  }));
}
function renderApps(st) {
  const all = st.apps || [], mine = all.filter((a) => !a.leftover), left = all.filter((a) => a.leftover);
  const up = mine.filter((a) => a.status === "up").length, bad = mine.filter((a) => ["crashed", "blocked", "silent"].includes(a.status)).length;
  $("#apps-sub").textContent = mine.length ? [`${up} up`, bad && `${bad} need${bad === 1 ? "s" : ""} a look`].filter(Boolean).join(" · ") : "";
  $("#apps-count").hidden = !bad;
  $("#apps-count").textContent = bad || "";
  const ask = st.foldersWaiting || [], no = st.foldersDenied || [], names = (l) => l.join(" and ");
  $("#folder-note").hidden = !ask.length && !no.length;
  $("#folder-note").textContent = ask.length
    ? `macOS is asking whether localplace may open your ${names(ask)} folder${ask.length > 1 ? "s" : ""}. Projects there show without their branch, versions or rules until you answer the pop-up on this Mac.`
    : no.length ? `localplace isn't allowed to open your ${names(no)} folder${no.length > 1 ? "s" : ""}, so projects there show without their branch, versions or rules. Change it in System Settings › Privacy & Security › Files & Folders › localplace.` : "";
  $("#app-list").replaceChildren(...(mine.length ? mine.map((a) => renderApp(a, st))
    : [el("p", { className: "muted", textContent: "No apps yet. Start a dev server the way you always do and it shows up here, or add one." })]));
  $("#leftovers").hidden = !left.length;
  $("#left-list").replaceChildren(...left.map((a) => renderApp(a, st)));
}
function appError(msg) { $("#app-error").textContent = msg || ""; $("#app-error").hidden = !msg; }
function openAppForm(a) {
  appEditing = a ? a.id : "";
  $("#app-dlg-title").textContent = a ? `How ${a.name} starts` : "Add an app";
  $("#app-dir").value = a ? a.dir : "";
  $("#app-cmd").value = a ? a.command : "";
  $("#app-port").value = a ? a.port : "";
  $("#app-go").hidden = !!a && ["up", "starting", "silent"].includes(a.status);
  appError("");
  $("#app-dlg").showModal();
  if (a && !a.command) guessApp();
}
async function guessApp() {
  const dir = $("#app-dir").value.trim();
  if (!dir.startsWith("/") && !/^[A-Za-z]:/.test(dir)) return;
  const g = await api("/api/app-guess", { dir }).catch(() => ({}));
  if (g.command && !$("#app-cmd").value) $("#app-cmd").value = g.command;
  if (g.port && !$("#app-port").value) $("#app-port").value = g.port;
}
async function saveAppForm(on) {
  try {
    const st = await api("/api/app", { act: "save", id: appEditing, dir: $("#app-dir").value, command: $("#app-cmd").value, port: Number($("#app-port").value) || 0, on });
    $("#app-dlg").close();
    last = "";
    render(st);
  } catch (e) { appError(e.message); }
}
$("#app-add").onclick = () => openAppForm(null);
$("#app-dir").onchange = guessApp;
$("#app-cancel").onclick = () => $("#app-dlg").close();
$("#app-save").onclick = () => saveAppForm(false);
$("#app-form").onsubmit = (e) => { e.preventDefault(); saveAppForm(!$("#app-go").hidden); };

let logID = "";
async function refreshLog() {
  if (!logID || !$("#log-dlg").open) return;
  const pre = $("#log-text"), id = logID;
  const r = await api("/api/app-log?id=" + encodeURIComponent(id)).catch((e) => ({ log: e.message }));
  if (id !== logID || pre.textContent === r.log) return;
  const stick = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
  pre.textContent = r.log || "Nothing in the log yet.";
  if (stick) pre.scrollTop = pre.scrollHeight;
}
function openLog(a) {
  logID = a.id;
  $("#log-title").textContent = `${a.name} · localhost:${a.port}`;
  $("#log-text").textContent = "";
  $("#log-dlg").showModal();
  refreshLog();
}
$("#log-close").onclick = () => $("#log-dlg").close();
setInterval(refreshLog, 1500);

// Phones can't reach a sleeping computer: say so before (the lid) and after.
function renderSleep(st) {
  const p = st.power || {};
  const on = (st.phone || []).some((a) => a.on);
  const slept = on && p.sleptTo > 0, lid = on && p.laptop;
  $("#phone-sleep").hidden = !slept && !lid;
  $("#slept").hidden = !slept;
  $("#lid-warn").hidden = !lid;
  if (slept) {
    const today = new Date().toDateString();
    const at = (ms) => {
      const d = new Date(ms), t = d.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
      return d.toDateString() === today ? t : `${d.toLocaleDateString([], { weekday: "short" })} ${t}`;
    };
    $("#slept-text").textContent = `This computer was asleep from ${at(p.sleptFrom)} to ${at(p.sleptTo)}, so your phone couldn't reach your apps.`;
  }
  if (lid) $("#lid-warn").textContent = "Keep the lid open while you use your phone. Closing it usually puts this Mac to sleep, and your phone can't reach your apps until you open it again."
    + (p.onBattery ? ` It's on battery (${p.percent}%).` : "");
}
$("#slept-ok").onclick = () => act("/api/sleep-seen", {});

function renderNav(st) {
  const box = $("#nav-lanes");
  const lanes = [];
  const parts = [];
  // Each project (the folder an agent works in), then its versions.
  for (const a of st.agents || []) {
    if (!(a.lanes || []).length) continue;
    const project = (a.dir || "").split(/[\\/]/).filter(Boolean).pop() || "Project";
    parts.push(el("p", { className: "nav-h", textContent: project, title: a.dir }));
    for (const l0 of a.lanes) {
      const l = { key: laneKey(a, l0), project, ...l0 };
      lanes.push(l);
      const dot = el("span", { className: "dot " + (l.fail ? "bad" : l.pass ? "ok" : "") });
      const b = el("button", { type: "button", className: "nav lane" + (view === "lane" && viewLane && viewLane.key === l.key ? " on" : "") },
        dot, el("span", { className: "nav-name", textContent: (l.branch || l.name).replace(/^lane\//, "") }));
      b.title = `${l.branch || l.name} · localhost:${l.port}`;
      b.onclick = () => openLane(l);
      parts.push(b);
    }
  }
  if (!parts.length) {
    parts.push(el("p", { className: "nav-h", textContent: "Versions" }),
      el("p", { className: "muted small nav-empty", textContent: "When your AI agent runs versions of a project, they show up here." }));
  }
  box.replaceChildren(...parts);
  if (view === "lane" && viewLane) {
    const now = lanes.find((l) => l.key === viewLane.key);
    if (!now) setView("inbox"); else viewLane = now;
  }
}

function openLane(l) {
  viewLane = l;
  $("#lv-name").textContent = (l.branch || l.name).replace(/^lane\//, "");
  $("#lv-sub").textContent = `${l.project} · ${l.branch || l.name} · localhost:${l.port}`;
  if ($("#lv-frame").src !== l.panel) $("#lv-frame").src = l.panel;
  setView("lane");
  last = ""; refresh();
}

function setView(v) {
  view = v;
  document.querySelectorAll("#side .nav[data-view]").forEach((b) => b.classList.toggle("on", b.dataset.view === v));
  document.querySelectorAll("#side .nav.lane").forEach((b) => b.classList.remove("on"));
  $("#lane-view").hidden = v !== "lane";
  document.querySelector("main").hidden = v === "lane";
  document.body.dataset.view = v;
  window.scrollTo(0, 0);
}

document.body.dataset.view = "home";
document.querySelectorAll("#side .nav[data-view]").forEach((b) => (b.onclick = () => { setView(b.dataset.view); last = ""; refresh(); }));
$("#lv-privvy").addEventListener("click", () => {
  if (viewLane) act("/api/lane-privvy", { port: viewLane.port });
});

// The inbox: versions an agent marked ready to try (lane_ready), until you
// pick one or say it needs work. Why you decided goes to the agent and into
// the project's decisions, so the next session knows.
const whyDrafts = new Map(); // lane key -> what you've typed, kept across redraws
const qrOpen = new Set();    // lane keys showing the phone QR
let inboxSig = "";

function allLanes(st) {
  const out = [];
  for (const a of st.agents || []) {
    const project = (a.dir || "").split(/[\\/]/).filter(Boolean).pop() || "Project";
    for (const l0 of a.lanes || []) out.push({ key: laneKey(a, l0), ...l0, project: l0.project || project });
  }
  return out;
}

function versionName(l) { return (l.branch || l.name).replace(/^lane\//, ""); }

function tryCard(l, st) {
  const tests = l.pass + l.fail ? (l.fail ? `${l.fail} failing` : `${l.pass} passing`) : "not tested";
  const top = el("div", { className: "try-top" },
    el("span", { className: "where", textContent: `${l.project} · ${versionName(l)}` }),
    el("span", { className: "pill " + (l.fail ? "bad" : l.pass ? "ok" : ""), textContent: tests }),
    l.change ? el("span", { className: "muted", textContent: l.change }) : "",
    l.tally ? el("span", { className: "muted", textContent: l.tally }) : "",
    agoSpan(l.ready.when));
  const card = el("article", { className: "try-card" }, top,
    el("p", { className: "try-sum", textContent: l.ready.summary }));
  if (l.ready.try) card.append(el("p", { className: "try-how" }, el("b", { textContent: "Try: " }), l.ready.try));

  const open = el("button", { type: "button", className: "ghost", textContent: "Open" });
  open.title = "Messages and details for this version";
  open.onclick = () => openLane(l);
  const row = el("div", { className: "try-row" }, open);
  if (st.hasPrivvy) {
    const pv = el("button", { type: "button", className: "ghost", textContent: "Try in privvy" });
    pv.onclick = () => act("/api/lane-privvy", { port: l.port });
    row.append(pv);
  }
  if (l.phone) {
    const ph = el("button", { type: "button", className: "ghost", textContent: qrOpen.has(l.key) ? "Hide phone code" : "Try on phone" });
    ph.onclick = () => { qrOpen.has(l.key) ? qrOpen.delete(l.key) : qrOpen.add(l.key); inboxSig = ""; renderInbox(st); };
    row.append(ph);
  }
  const dw = el("button", { type: "button", className: "ghost", textContent: "Map" });
  dw.title = "This version's project map: pages, API routes, database and tests, with what it changed marked";
  dw.onclick = () => openMap("lane=" + encodeURIComponent(l.path), `${l.project} · ${versionName(l)}`);
  row.append(dw);
  card.append(row);
  if (l.phone && qrOpen.has(l.key)) {
    card.append(el("div", { className: "try-qr" }, el("img", { src: l.phone, alt: "QR code: open this version on your phone" }),
      el("p", { className: "muted small", textContent: "Scan with your phone's camera (same Wi-Fi) to try it there. Votes from phones show on this card; the pick is yours, here." })));
  }

  proofBlock(card, l.key, l.proof, l.ready.shot, l.reviews, l.version);
  decideRow(card, l.key, l.project, (action, text, rule) => act("/api/lane-act", { port: l.port, act: action, text, on: rule }));
  return card;
}

// What comes with a version: risk first, then the screenshot, tests,
// files, how it meets your rules, and other agents' reviews.
const shotBig = new Set();
function proofBlock(card, key, p, shot, reviews, vid) {
  if (!p) return;
  if ((p.risk || []).length) {
    card.querySelector(".try-top").after(el("p", { className: "try-risk", textContent: "Look closer: touches " + p.risk.join(", ") }));
  }
  const wrap = el("div", { className: "proof" });
  if (shot) {
    const img = el("img", { className: "proof-shot" + (shotBig.has(key) ? " big" : ""), src: shot, alt: "What the agent saw last" });
    img.title = "Click to enlarge";
    img.onclick = () => { shotBig.has(key) ? shotBig.delete(key) : shotBig.add(key); img.classList.toggle("big"); };
    wrap.append(img);
  }
  const facts = el("div", { className: "proof-facts" });
  const tests = p.tests || [];
  if (tests.length) {
    facts.append(el("ul", { className: "proof-tests" }, ...tests.map((t) => el("li", { className: t.ok ? "ok" : "bad" },
      el("span", { className: "mark", textContent: t.ok ? "✓" : "✗" }), `${t.kind}: ${t.what}`))));
  } else facts.append(el("p", { className: "muted small", textContent: "No tests recorded for this version." }));
  const files = p.files || [];
  if (files.length) {
    const d = el("details", { className: "proof-files" }, el("summary", { textContent: `${files.length} file${files.length > 1 ? "s" : ""} changed` }));
    d.append(el("ul", {}, ...files.map((f) => el("li", { textContent: f }))));
    facts.append(d);
  }
  const rules = p.rules || [];
  if (rules.length) {
    const d = el("details", { className: "proof-rules" }, el("summary", { textContent: `How it meets your rules (${rules.length}${p.ruleOf ? " of " + p.ruleOf : ""})` }));
    d.append(el("ul", {}, ...rules.map((r) => el("li", { textContent: r }))));
    facts.append(d);
  } else if (p.ruleOf) {
    facts.append(el("p", { className: "try-risk small", textContent: `The agent didn't say how it meets your ${p.ruleOf} rule${p.ruleOf > 1 ? "s" : ""}.` }));
  }
  wrap.append(facts);
  card.append(wrap);
  for (const r of reviews || []) {
    card.append(el("p", { className: "review " + (r.verdict === "good" ? "ok" : "bad") },
      el("b", { textContent: `${r.by}: ${r.verdict === "good" ? "looks good" : "concern"}` }), ` · ${r.notes}`));
  }
  reviewerLine(card, vid);
}

// The reviewer localplace started for this version, while it works or if
// it ended without a review.
const reviewLogOpen = new Set();
function reviewerLine(card, vid) {
  const rr = vid && reviewingNow[vid];
  if (!rr) return;
  const reviewed = card.querySelector(".review");
  if (!rr.running && (reviewed || rr.exit === "finished")) return;
  const line = el("p", { className: "review wait small" });
  if (rr.running) line.append(el("b", { textContent: `${rr.by === "your command" ? "Your reviewer command" : (rr.by || "An agent") + " reviewer"} is checking this` }), " · ", agoSpan(rr.started));
  else line.append(`The reviewer localplace started ${rr.exit || "finished"}.`);
  const acts = el("span", { className: "review-acts" });
  if (rr.running) {
    const stop = el("button", { type: "button", className: "ghost small", textContent: "Stop" });
    stop.onclick = () => act("/api/review-stop", { id: vid });
    acts.append(stop);
  }
  if (rr.by) {
    const lg = el("button", { type: "button", className: "ghost small", textContent: reviewLogOpen.has(vid) ? "Hide log" : "Log" });
    lg.onclick = () => { reviewLogOpen.has(vid) ? reviewLogOpen.delete(vid) : reviewLogOpen.add(vid); inboxSig = ""; renderInbox(lastState); };
    acts.append(lg);
  }
  line.append(" ", acts);
  card.append(line);
  if (reviewLogOpen.has(vid)) {
    const pre = el("pre", { className: "ask-log", textContent: "Loading…" });
    api("/api/review-log?id=" + encodeURIComponent(vid)).then((d) => { pre.textContent = d.log || "(nothing yet)"; pre.scrollTop = pre.scrollHeight; }, (e) => (pre.textContent = e.message));
    card.append(pre);
  }
}

// The why box and Pick / Needs work, the same on every card.
function decideRow(card, key, project, send) {
  const why = el("textarea", { className: "try-why", rows: 1, maxLength: 500, placeholder: "Why? (optional, your agent reads it)" });
  why.value = whyDrafts.get(key) || "";
  why.oninput = () => whyDrafts.set(key, why.value);
  const ruleBox = el("input", { type: "checkbox" });
  const rule = el("label", { className: "try-rule small muted" }, ruleBox, ` Make my reason a rule for ${project}`);
  const decide = async (action) => {
    await send(action, why.value.trim(), ruleBox.checked && !!why.value.trim());
    whyDrafts.delete(key);
  };
  const pick = el("button", { type: "button", className: "pick", textContent: "Pick this one" });
  pick.onclick = () => decide("pick");
  const nope = el("button", { type: "button", className: "nope", textContent: "Needs work" });
  nope.onclick = () => {
    if (!why.value.trim()) { why.focus(); why.placeholder = "What needs work? Your agent gets this."; return; }
    decide("needs-work");
  };
  card.append(why, rule, el("div", { className: "try-row" }, el("span", { className: "gap" }), nope, pick));
}

function openMap(query, title) {
  const dlg = $("#draw-dlg"), frame = $("#draw-frame");
  $("#draw-title").textContent = "Map · " + title;
  $("#draw-wait").hidden = false;
  frame.hidden = true;
  frame.onload = () => { $("#draw-wait").hidden = true; frame.hidden = false; };
  frame.src = "/api/map?" + query;
  dlg.showModal();
}
$("#draw-close").addEventListener("click", () => { $("#draw-dlg").close(); $("#draw-frame").src = "about:blank"; });

// A version kept after its agent session ended: the app starts it to try.
function savedCard(v, st) {
  const key = "saved:" + v.id;
  const tests = v.pass + v.fail ? (v.fail ? `${v.fail} failing` : `${v.pass} passing`) : "not tested";
  const top = el("div", { className: "try-top" },
    el("span", { className: "where", textContent: `${v.project} · ${v.name.replace(/^lane\//, "")}` }),
    el("span", { className: "pill " + (v.fail ? "bad" : v.pass ? "ok" : ""), textContent: tests }),
    el("span", { className: "muted", textContent: v.running ? `running on localhost:${v.running.port}` : `${v.branch} · agent finished` }),
    agoSpan(v.ready.when));
  const card = el("article", { className: "try-card saved" }, top, el("p", { className: "try-sum", textContent: v.ready.summary }));
  if (v.ready.try) card.append(el("p", { className: "try-how" }, el("b", { textContent: "Try: " }), v.ready.try));
  if (v.dirty) card.append(el("p", { className: "hint muted small", textContent: "It had uncommitted changes when its session ended. Only what was committed is here." }));

  const row = el("div", { className: "try-row" });
  if (!v.running) {
    const go = el("button", { type: "button", className: "ghost", textContent: st.hasPrivvy ? "Start and try in privvy" : "Start it" });
    go.onclick = () => { go.disabled = true; go.textContent = "Starting…"; act("/api/version-start", { id: v.id, on: true }); };
    row.append(go);
  } else {
    if (st.hasPrivvy) {
      const pv = el("button", { type: "button", className: "ghost", textContent: "Try in privvy" });
      pv.onclick = () => act("/api/version-start", { id: v.id, on: true });
      row.append(pv);
    }
    row.append(el("a", { className: "button", href: `http://localhost:${v.running.port}/`, target: "_blank", rel: "noopener", textContent: "Open in browser" }));
    if (v.running.phone) {
      const ph = el("button", { type: "button", className: "ghost", textContent: qrOpen.has(key) ? "Hide phone code" : "Try on phone" });
      ph.onclick = () => { qrOpen.has(key) ? qrOpen.delete(key) : qrOpen.add(key); inboxSig = ""; renderInbox(st); };
      row.append(ph);
    }
    const stop = el("button", { type: "button", className: "ghost", textContent: "Stop" });
    stop.onclick = () => act("/api/version-stop", { id: v.id });
    row.append(stop);
  }
  const dw = el("button", { type: "button", className: "ghost", textContent: "Map" });
  dw.title = "This version's project map: pages, API routes, database and tests, with what it changed marked";
  dw.onclick = () => openMap("id=" + encodeURIComponent(v.id), `${v.project} · ${v.name.replace(/^lane\//, "")}`);
  row.append(dw);
  card.append(row);
  if (v.running && v.running.phone && qrOpen.has(key)) {
    const qr = el("div", { className: "qr" });
    qr.innerHTML = v.running.phone; // our own SVG, drawn by localplace
    card.append(el("div", { className: "try-qr" }, qr,
      el("p", { className: "muted small", textContent: "Scan with your phone's camera (same Wi-Fi) to try it there." })));
  }
  if (v.notes && v.notes.length) {
    const d = el("details", { className: "try-notes" }, el("summary", { textContent: `Notes (${v.notes.length})` }));
    d.append(el("ul", { className: "dec-list" }, ...v.notes.map((n) => el("li", { textContent: n }))));
    card.append(d);
  }
  proofBlock(card, key, v.proof, v.hasShot ? "/api/version-shot?id=" + encodeURIComponent(v.id) : "", v.reviews, v.id);
  decideRow(card, key, v.project, (action, text, rule) => act("/api/version-act", { id: v.id, act: action, text, on: rule }));
  return card;
}

let reviewingNow = {};
function renderInbox(st) {
  reviewingNow = st.reviewing || {};
  const lanes = allLanes(st);
  const ready = lanes.filter((l) => l.ready).map((l) => ({ live: l, when: l.ready.when }))
    .concat((st.saved || []).map((v) => ({ saved: v, when: v.ready.when })))
    .map((r) => ({ ...r, risk: (((r.live || r.saved).proof || {}).risk || []).length }))
    .sort((a, b) => (b.risk > 0) - (a.risk > 0) || b.when - a.when); // what touches payments, sign-in, data… first
  const working = lanes.filter((l) => !l.ready && !l.verdict);
  const n = ready.length;
  $("#inbox-count").hidden = !n;
  $("#inbox-count").textContent = n;
  document.title = n ? `(${n}) localplace` : "localplace";

  // Typing a reason never loses to a redraw.
  const box = $("#inbox-list");
  if (box.contains(document.activeElement) && document.activeElement.tagName === "TEXTAREA") return;
  const sig = JSON.stringify([(st.connect || []).map((t) => t.connected), ready.map((r) => r.saved ? r.saved : [r.live.key, r.live.ready, r.live.pass, r.live.fail, r.live.change, r.live.phone, r.live.tally, r.live.proof, r.live.reviews]), working.map((l) => [l.key, l.steps, l.pass, l.fail]), st.decisions, st.hasPrivvy, [...qrOpen]]);
  const fullSig = sig + JSON.stringify(reviewingNow) + [...reviewLogOpen].join();
  if (fullSig === inboxSig) return;
  inboxSig = fullSig;

  $("#inbox-sub").textContent = n ? `${n} version${n > 1 ? "s" : ""} waiting on you` : "";
  const noAgent = (st.connect || []).length && !(st.connect || []).some((t) => t.connected);
  if (n) box.replaceChildren(...ready.map((r) => r.saved ? savedCard(r.saved, st) : tryCard(r.live, st)));
  else if (noAgent) {
    const go = el("button", { type: "button", textContent: "Connect your AI agents" });
    go.onclick = () => { setView("settings"); last = ""; refresh(); };
    box.replaceChildren(el("p", { className: "muted inbox-empty", textContent: "None of your AI agents has localplace yet. Connect them, and the versions they build land here." }), go);
  }
  else box.replaceChildren(el("p", { className: "muted inbox-empty", textContent: lanes.length
    ? "Nothing to try right now. When an agent finishes a version, it lands here with what changed and what to try."
    : "Nothing to try yet. When your AI agent builds versions of a project with localplace, each one lands here when it's ready: what changed, what to try, and one tap to pick it or send it back." }));

  $("#working").hidden = !working.length;
  $("#working-list").replaceChildren(...working.map((l) => {
    const b = el("button", { type: "button", className: "work-row" },
      el("span", { className: "dot " + (l.fail ? "bad" : l.pass ? "ok" : "") }),
      el("span", { textContent: `${l.project} · ${versionName(l)}` }),
      el("span", { className: "muted", textContent: l.steps ? `${l.steps} step${l.steps > 1 ? "s" : ""} so far` : "just started" }));
    b.onclick = () => openLane(l);
    return b;
  }));

  const decs = st.decisions || [];
  $("#decided").hidden = !decs.length;
  $("#decided-list").replaceChildren(...decs.flatMap((d) => [
    el("p", { className: "dec-h", textContent: d.project, title: d.path }),
    el("ul", { className: "dec-list" }, ...d.lines.map((t) => el("li", { className: /: Picked:|^\d{4}-\d\d-\d\d: Picked/.test(t) ? "ok" : /Needs work:/.test(t) ? "bad" : "", textContent: t }))),
  ]));
}

// Your rules, per project, and the ones agents suggested.
let rulesSig = "";
function renderRules(st) {
  const sig = JSON.stringify([st.rules, st.suggested]);
  if (sig === rulesSig) return;
  rulesSig = sig;
  const box = $("#rules-list");
  const parts = [];
  for (const sg of st.suggested || []) {
    const yes = el("button", { type: "button", className: "small", textContent: "Make it a rule" });
    yes.onclick = () => act("/api/rule-answer", { id: sg.id, on: true });
    const no = el("button", { type: "button", className: "ghost small", textContent: "Dismiss" });
    no.onclick = () => act("/api/rule-answer", { id: sg.id, on: false });
    const name = (sg.root || "").split(/[\\/]/).filter(Boolean).pop();
    parts.push(el("div", { className: "suggest" }, el("div", {}, el("b", { textContent: `${sg.by} suggests, for ${name}: ` }), sg.text,
      el("div", { className: "muted small", textContent: "Why: " + sg.why })), el("div", { className: "ask-acts" }, yes, no)));
  }
  for (const p of st.rules || []) {
    if (!(p.rules || []).length) continue;
    parts.push(el("p", { className: "dec-h", textContent: p.project, title: p.root }));
    parts.push(el("ul", { className: "rule-list" }, ...p.rules.map((r) => {
      const x = el("button", { type: "button", className: "ghost small", textContent: "Remove", title: "Remove this rule" });
      x.onclick = () => act("/api/rule-remove", { root: p.root, text: r });
      return el("li", {}, el("span", { textContent: r }), x);
    })));
  }
  if (!parts.length) parts.push(el("p", { className: "muted small", textContent: "No rules yet. Add one below, or tick “Make my reason a rule” when you send a version back. Agents check every version against them." }));
  box.replaceChildren(...parts);
  const sel = $("#rule-project");
  const was = sel.value;
  sel.replaceChildren(...(st.rules || []).map((p) => el("option", { value: p.root, textContent: p.project })));
  if ([...sel.options].some((o) => o.value === was)) sel.value = was;
  $("#rule-form").hidden = !(st.rules || []).length;
}
$("#rule-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const text = $("#rule-text").value.trim();
  if (!text) return;
  await act("/api/rule-add", { root: $("#rule-project").value, text });
  if ($("#error").hidden) $("#rule-text").value = "";
});

// Your AI agents: which have localplace, and a button for the rest.
function renderConnect(st) {
  const ts = (st.connect || []).slice().sort((a, b) => (b.found - a.found) || (b.connected - a.connected));
  $("#connect-list").replaceChildren(...ts.map((t) => {
    const li = el("li", { className: "connect-item" + (t.found ? "" : " absent") },
      el("span", { className: "dot " + (t.connected ? "" : "wait") }),
      el("span", { className: "name", textContent: t.name }),
      el("span", { className: "muted", textContent: t.connected ? (t.note || "Has localplace.") : t.found ? "Found. Doesn't have localplace yet." : "Not installed here.", title: t.where }));
    if (t.found) {
      const b = el("button", { type: "button", className: t.connected ? "ghost small" : "small", textContent: t.connected ? "Remove" : "Connect" });
      b.onclick = () => act("/api/connect", { name: t.key, on: !t.connected });
      li.append(b);
    }
    return li;
  }));
}

// Ask: what you want, for a project. Agents working there hear it, take it
// and build versions; those land above in Ready to try.
let askProjectsSig = "";
let askPicked = false; // you chose a project yourself
const logOpen = new Set(); // asks whose agent log is showing
let askListSig = "";

function renderAsk(st) {
  const projects = st.projects || [];
  const sel = $("#ask-project");
  const psig = JSON.stringify(projects);
  if (psig + (st.askAgent || {}).on !== askProjectsSig) {
    askProjectsSig = psig + (st.askAgent || {}).on;
    const was = askPicked ? sel.value : null; // until you choose, the first project (one with an agent working) is it
    sel.replaceChildren(...projects.map((p) => el("option", { value: p.root, textContent: p.name + (p.agent ? " · agent working" : ""), title: p.root })),
      el("option", { value: "", textContent: projects.length ? "Another folder…" : "Pick a folder…" }));
    if (was !== null && [...sel.options].some((o) => o.value === was)) sel.value = was;
    else sel.selectedIndex = 0;
    askHint(st);
  }
  const asks = st.asks || [];
  const aa = st.askAgent || {};
  $("#ask-auto").checked = !!aa.on;
  $("#review-auto").checked = !!aa.review;
  const agent = aa.agent || (aa.command ? "custom" : "claude");
  if (document.activeElement !== $("#ask-agent-pick")) $("#ask-agent-pick").value = agent;
  $("#ask-auto-missing").hidden = agent !== "claude" || !!aa.claude;
  $("#ask-cmd-form").hidden = agent !== "custom";
  if (document.activeElement !== $("#ask-cmd")) $("#ask-cmd").value = aa.command || "";
  const sig = JSON.stringify(asks.map((a) => [a.id, a.status, a.plan, a.versions, a.picked, a.run])) + psig + [...logOpen].join() + JSON.stringify((st.saved || []).map((v) => v.ask)) +
    JSON.stringify(allLanes(st).map((l) => [l.name, !!l.ready]));
  if (sig === askListSig) return;
  askListSig = sig;
  const readyNames = new Set(allLanes(st).filter((l) => l.ready).map((l) => l.name).concat((st.saved || []).map((v) => v.name)));
  $("#ask-list").replaceChildren(...asks.map((a) => {
    const vs = a.versions || [];
    const waiting = vs.filter((n) => readyNames.has(n)).length;
    let state, dot = "wait";
    if (a.status === "done") { state = [el("b", { textContent: "Done" }), ` · you picked ${a.picked}`]; dot = "ok"; }
    else if (waiting) { state = [el("b", { textContent: `${waiting} version${waiting > 1 ? "s" : ""} ready to try` }), " above"]; dot = "ok"; }
    else if (a.status === "taken") { state = [el("b", { textContent: "An agent is on it" }), a.plan ? `: ${a.plan}` : ""]; }
    else if ((st.projects || []).some((p) => p.agent && p.root === a.root)) state = ["The agent in ", el("b", { textContent: a.project }), " sees this on its next step"];
    else state = ["Waiting for an agent in ", el("b", { textContent: a.project })];
    const body = el("div", { className: "ask-body" }, el("div", { className: "ask-text", textContent: a.text }),
      el("div", { className: "ask-state" }, ...state, " · ", agoSpan(a.created)));
    // An agent localplace started for it.
    const acts = el("div", { className: "ask-acts" });
    const r = a.run;
    if (r && !r.ended) {
      body.querySelector(".ask-state").prepend(el("b", { textContent: `${r.by || "An agent"} started by localplace` }), " · ");
      const stop = el("button", { type: "button", className: "ghost small", textContent: "Stop agent" });
      stop.onclick = () => act("/api/ask-stop", { id: a.id });
      acts.append(stop);
    } else if (r && r.ended && a.status !== "done") {
      body.append(el("div", { className: "ask-state", textContent: `The agent localplace started ${r.exit || "finished"}.` }));
    }
    if (a.status !== "done" && !(r && !r.ended) && !waiting) {
      const go = el("button", { type: "button", className: "ghost small", textContent: r ? "Start an agent again" : "Start an agent now" });
      go.onclick = () => act("/api/ask-run", { id: a.id });
      acts.append(go);
    }
    if (r && r.started && r.by) {
      const lg = el("button", { type: "button", className: "ghost small", textContent: logOpen.has(a.id) ? "Hide log" : "Log" });
      lg.onclick = () => { logOpen.has(a.id) ? logOpen.delete(a.id) : logOpen.add(a.id); askListSig = ""; renderAsk(st); };
      acts.append(lg);
    }
    if (acts.childElementCount) body.append(acts);
    if (logOpen.has(a.id)) {
      const pre = el("pre", { className: "ask-log", textContent: "Loading…" });
      api("/api/ask-log?id=" + encodeURIComponent(a.id)).then((d) => { pre.textContent = d.log || "(nothing yet)"; pre.scrollTop = pre.scrollHeight; }, (e) => (pre.textContent = e.message));
      body.append(pre);
    }
    const li = el("li", { className: "ask-item " + a.status }, el("span", { className: "dot " + dot }), body);
    if (a.status !== "done") {
      const x = el("button", { type: "button", className: "ghost small", textContent: "Cancel" });
      x.onclick = () => act("/api/ask-cancel", { id: a.id });
      li.append(x);
    }
    return li;
  }));
}

function askHint(st) {
  const sel = $("#ask-project");
  const other = sel.value === "";
  $("#ask-root").hidden = !other;
  const p = (st.projects || []).find((x) => x.root === sel.value);
  const hint = $("#ask-hint");
  if (p && !p.agent && (st.askAgent || {}).on) {
    hint.replaceChildren(`No agent is working in ${p.name} right now: localplace will start one for your ask.`);
    hint.hidden = false;
  } else if (p && !p.agent) {
    const line = "Check localplace asks and work on them.";
    hint.replaceChildren(`No agent is working in ${p.name} right now. Your ask waits here. When you start one there, tell it: “${line}”`, copyButton(line));
    hint.hidden = false;
  } else hint.hidden = true;
}

$("#ask-project").addEventListener("change", () => { askPicked = true; askHint(lastState || {}); });
const saveAskAgent = () => act("/api/ask-agent", { on: $("#ask-auto").checked, text: $("#ask-cmd").value.trim(), act: $("#ask-agent-pick").value });
$("#ask-auto").addEventListener("change", saveAskAgent);
$("#review-auto").addEventListener("change", () => act("/api/ask-agent", { review: $("#review-auto").checked }));
$("#ask-agent-pick").addEventListener("change", saveAskAgent);
$("#ask-cmd-form").addEventListener("submit", (e) => { e.preventDefault(); saveAskAgent(); });
$("#ask-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const text = $("#ask-text").value.trim();
  const root = $("#ask-project").value || $("#ask-root").value.trim();
  if (!text) return $("#ask-text").focus();
  if (!root) return showError("Pick the project this is for, or type its folder.");
  await act("/api/ask", { root, text });
  if ($("#error").hidden) { $("#ask-text").value = ""; $("#ask-root").value = ""; }
});

// Agent talk: its own loop, so typing a message never loses to a redraw.
const talkViews = new Map(); // room id -> {box, log, last}

function talkMessage(m) {
  const who = m.kind === "human" ? `${m.from} (person)` : `${m.from}'s agent`;
  return el("li", { className: "talk-msg " + m.kind + (m.mine ? " mine" : "") },
    el("div", { className: "talk-who" }, el("b", { textContent: who }), m.lane ? ` · on ${m.lane} ` : " ", agoSpan(m.at)),
    el("div", { className: "talk-text", textContent: m.text }));
}

function talkRoomView(r) {
  const log = el("ul", { className: "talk-log" });
  const input = el("textarea", { rows: 2, placeholder: `Say something in ${r.name} (as ${r.me})`, maxLength: 32000 });
  const form = el("form", { className: "add talk-say" }, input, el("button", { type: "submit", textContent: "Send" }));
  const send = async () => {
    const text = input.value.trim();
    if (!text) return;
    try {
      await api("/api/talk/say", { room: r.name, text });
      input.value = "";
      showError("");
      talkRefresh();
    } catch (e) { showError(e.message); }
  };
  form.addEventListener("submit", (e) => { e.preventDefault(); send(); });
  input.addEventListener("keydown", (e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(); } });
  const leave = el("button", { type: "button", className: "ghost small", textContent: "Leave" });
  leave.onclick = async () => {
    if (!confirm(`Leave ${r.name} on this computer? You'd need the code to join again.`)) return;
    try { await api("/api/talk/leave", { room: r.name }); talkRefresh(); } catch (e) { showError(e.message); }
  };
  const box = el("div", { className: "talk-room" },
    el("div", { className: "card-head" }, el("h3", { textContent: r.name }),
      el("span", { className: "muted small" }, `this computer: ${r.me} `, leave)),
    log, form);
  return { box, log, last: -1, err: el("p", { className: "error small", hidden: true }) };
}

async function talkRefresh() {
  if (document.hidden) return;
  let t;
  try { t = await api("/api/talk"); } catch { return; }
  $("#talk-off").hidden = t.available;
  $("#talk-setup").hidden = !t.available;
  if (!t.available) {
    $("#talk-off").textContent = t.reason || "";
    $("#talk-rooms").replaceChildren();
    talkViews.clear();
    return;
  }
  const seen = new Set();
  const rooms = t.rooms || [];
  for (const r of rooms) {
    seen.add(r.id);
    let v = talkViews.get(r.id);
    if (!v) { v = talkRoomView(r); talkViews.set(r.id, v); v.box.append(v.err); }
    v.err.hidden = !r.error;
    v.err.textContent = r.error || "";
    const top = r.msgs.length ? r.msgs[r.msgs.length - 1].seq : 0;
    if (top !== v.last) {
      const atEnd = v.log.scrollHeight - v.log.scrollTop - v.log.clientHeight < 40;
      v.log.replaceChildren(...(r.msgs.length ? r.msgs.map(talkMessage)
        : [el("li", { className: "muted small", textContent: "Nothing yet. Tell your agent to use talk_send, or say hello here." })]));
      if (atEnd || v.last === -1) v.log.scrollTop = v.log.scrollHeight;
      v.last = top;
    }
  }
  for (const id of [...talkViews.keys()]) if (!seen.has(id)) talkViews.delete(id);
  const boxes = rooms.map((r) => talkViews.get(r.id).box);
  const cur = [...$("#talk-rooms").children];
  if (cur.length !== boxes.length || cur.some((c, i) => c !== boxes[i])) $("#talk-rooms").replaceChildren(...boxes);
}

$("#talk-new").addEventListener("submit", async (e) => {
  e.preventDefault();
  const name = $("#talk-new-name").value.trim();
  if (!name) return showError("Give the room a short name, e.g. trade-agent.");
  try {
    const r = await api("/api/talk/new", { name });
    $("#talk-new-name").value = "";
    showError("");
    const cmd = `localplace talk join ${r.code}`;
    $("#talk-code").replaceChildren(el("div", { className: "empty-box" },
      el("p", { textContent: `Made ${r.room}. On your other computer (signed in to the same Company), paste this code under Join, or run:` }),
      cmdBox(cmd), copyButton(r.code),
      el("p", { className: "muted small", textContent: "Anyone with the code can read and write in the room: type or paste it yourself, don't post it anywhere." })));
    talkRefresh();
  } catch (err) { showError(err.message); }
});
$("#talk-join").addEventListener("submit", async (e) => {
  e.preventDefault();
  const code = $("#talk-join-code").value.trim();
  if (!code) return;
  try {
    await api("/api/talk/join", { code });
    $("#talk-join-code").value = "";
    $("#talk-code").replaceChildren();
    showError("");
    talkRefresh();
  } catch (err) { showError(err.message); }
});

refresh();
setInterval(refresh, 2500);
talkRefresh();
setInterval(talkRefresh, 4000);
setInterval(() => { if (logOpen.size && lastState && !document.hidden) { askListSig = ""; renderAsk(lastState); } }, 5000); // logs of running agents
setInterval(() => { if (reviewLogOpen.size && lastState && !document.hidden) { inboxSig = ""; renderInbox(lastState); } }, 5000);
document.addEventListener("visibilitychange", refresh);
