// localplace command center. Talks only to the program that served it.
"use strict";

const $ = (s) => document.querySelector(s);
let busy = false;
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

function copyButton(text) {
  const b = el("button", { type: "button", className: "ghost small", textContent: "Copy" });
  b.onclick = async () => {
    try { await navigator.clipboard.writeText(text); b.textContent = "Copied"; setTimeout(() => (b.textContent = "Copy"), 1200); } catch { /* ignore */ }
  };
  return b;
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
  renderCircuit(st);
  renderSavings(st);
  renderDevices(st);

  const shares = $("#shares");
  shares.replaceChildren(...(st.shares || []).map((s) => renderShare(s, st.hasPrivvy)));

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
let view = "home";      // home | talk | lane
let viewLane = null;    // {key, name, branch, port, panel} while a branch is open

function laneKey(a, l) { return a.dir + "|" + l.name; }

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
    if (!now) setView("home"); else viewLane = now;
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
document.addEventListener("visibilitychange", refresh);
