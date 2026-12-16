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
  const el = $("#error");
  el.textContent = msg || "";
  el.hidden = !msg;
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

function render(st) {
  const sig = JSON.stringify(st);
  if (sig === last) return;
  last = sig;
  $("#edition").textContent = st.proActive ? "Pro" : "Free";
  $("#version").textContent = `Version ${st.version}`;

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

  $("#license-msg").textContent = st.proMessage || (st.edition === "free"
    ? "Free: this computer and one phone per app."
    : "No license yet. Pro features are off.");
  $("#get-pro").hidden = st.proActive;
  $("#activate").hidden = !st.canActivate || st.proActive;
}

async function refresh() {
  if (busy || document.hidden) return;
  try {
    render(await api("/api/state"));
  } catch (e) {
    showError("localplace isn't running anymore. Open it again from your applications.");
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
$("#login").addEventListener("change", (e) => act("/api/login", { on: e.target.checked }));
$("#quit").addEventListener("click", async () => {
  try { await api("/api/quit", {}); } catch { /* it's quitting */ }
  document.body.replaceChildren(el("main", {}, el("p", { className: "card", textContent: "localplace has quit. Sharing is off. You can close this tab." })));
});

refresh();
setInterval(refresh, 2500);
document.addEventListener("visibilitychange", refresh);
