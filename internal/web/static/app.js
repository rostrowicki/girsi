"use strict";
// girsi web UI. All remote text is inserted with textContent / createTextNode, never innerHTML.

const MAX_LINES = 1000;
const MARKS = [["broadcaster", "~"], ["moderator", "@"], ["vip", "%"], ["subscriber", "+"], ["founder", "+"]];
const PALETTE = ["#FF4500", "#2E8B57", "#1E90FF", "#DAA520", "#FF69B4", "#00CED1", "#9ACD32", "#B22222", "#8A2BE2", "#5F9EA0"]; // until the theme is loaded

const $ = (id) => document.getElementById(id);
const state = { windows: [], connected: {}, cur: null, history: [], histPos: 0, showNicks: false, missed: 0, theme: null, scopes: {} };

const key = (w) => w.net + "\n" + w.name;
const same = (a, b) => a && b && a.net === b.net && a.name === b.name;

// Applies a theme from /api/theme: CSS variables for the page, palette data for tabs and nick colours.
function applyTheme(t) {
  state.theme = t;
  const css = { "--dim": t.dim, "--notice": t.notice, "--error": t.error, "--status": t.status, "--hl": t.highlight, "--own": t.own,
    "--status-bg": t.statusBg, "--status-fg": t.statusFg, "--input-bg": t.inputBg, "--input-fg": t.inputFg };
  for (const [k, v] of Object.entries(css)) document.documentElement.style.setProperty(k, v);
}

async function loadTheme() { applyTheme(await api("/api/theme")); }

async function api(path, body) {
  const res = await fetch(path, body === undefined ? {} : {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (res.status === 401) { document.body.textContent = "Session expired: reopen the URL printed by `girsi ui`."; throw new Error("unauthorized"); }
  return res.status === 204 ? null : res.json();
}

function nickColor(color, nick) {
  if (/^#[0-9A-Fa-f]{6}$/.test(color || "")) return color;
  let h = 2166136261;
  for (const ch of (nick || "").toLowerCase()) { h ^= ch.codePointAt(0); h = Math.imul(h, 16777619) >>> 0; }
  const palette = (state.theme && state.theme.nicks.length) ? state.theme.nicks : PALETTE;
  return palette[h % palette.length];
}

function span(cls, text) {
  const s = document.createElement("span");
  if (cls) s.className = cls;
  if (text !== undefined) s.textContent = text;
  return s;
}

// Appends plain text, turning http(s) URLs into links (rel=noopener; only the http and https schemes).
function appendLinked(out, str) {
  const re = /https?:\/\/[^\s<>"]+/g;
  let pos = 0, m;
  while ((m = re.exec(str))) {
    let url = m[0].replace(/[.,;:!?)\]]+$/, "");
    let href = "";
    try { const u = new URL(url); if (u.protocol === "http:" || u.protocol === "https:") href = u.href; } catch { /* not a URL */ }
    if (!href) continue;
    out.append(str.slice(pos, m.index));
    const a = document.createElement("a");
    a.href = href; a.target = "_blank"; a.rel = "noopener noreferrer"; a.textContent = url;
    out.append(a);
    pos = m.index + url.length;
    re.lastIndex = pos;
  }
  out.append(str.slice(pos));
}

// Renders message text, replacing emote ranges (rune offsets) with images from Twitch's CDN.
function renderText(text, emotes) {
  const out = span("text");
  const runes = Array.from(text);
  let pos = 0;
  for (const e of emotes || []) {
    if (e.start < pos || e.end >= runes.length || !/^[A-Za-z0-9_]+$/.test(e.id)) continue;
    appendLinked(out, runes.slice(pos, e.start).join(""));
    const img = document.createElement("img");
    img.className = "emote";
    img.alt = runes.slice(e.start, e.end + 1).join("");
    img.title = img.alt;
    img.src = "https://static-cdn.jtvnw.net/emoticons/v2/" + e.id + "/default/dark/1.0";
    out.append(img);
    pos = e.end + 1;
  }
  appendLinked(out, runes.slice(pos).join(""));
  return out;
}

function renderLine(l) {
  const row = document.createElement("div");
  row.className = "line " + l.kind + (l.highlight ? " hl" : "") + (l.deleted ? " deleted" : "");
  const d = new Date(l.time);
  row.append(span("ts", String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0")));
  const marks = (l.badges || []).map((b) => (MARKS.find((m) => m[0] === b.name) || [, ""])[1]).join("");
  const nick = () => {
    const n = span("nick", l.nick);
    const own = l.kind.startsWith("own");
    n.style.color = own ? "" : nickColor(l.color, l.nick);
    if (!own) n.dataset.nick = l.nick;
    return n;
  };
  switch (l.kind) {
    case "chat": case "own":
      row.append(span("mark", "<" + marks), nick(), span("mark", "> "), renderText(l.text, l.emotes));
      break;
    case "action": case "ownaction":
      row.append(span("mark", "* " + marks), nick(), " ", renderText(l.text, l.emotes));
      break;
    case "error": row.append("!!! " + l.text); break;
    default: row.append("-!- " + l.text);
  }
  if (l.bits) row.append(span("bits", " [" + l.bits + " bits]"));
  return row;
}

function atBottom() { const el = $("log"); return el.scrollHeight - el.scrollTop - el.clientHeight < 40; }

function appendLine(l) {
  const log = $("log"), stick = atBottom();
  log.append(renderLine(l));
  while (log.childElementCount > MAX_LINES) log.firstElementChild.remove();
  if (stick) log.scrollTop = log.scrollHeight;
}

async function loadLines() {
  const w = state.cur;
  if (!w) return;
  const lines = await api("/api/lines?net=" + encodeURIComponent(w.net) + "&name=" + encodeURIComponent(w.name));
  if (!same(w, state.cur)) return; // switched while loading
  const log = $("log");
  log.replaceChildren(...lines.map(renderLine));
  log.scrollTop = log.scrollHeight;
}

// Windows list on the left (web layout); each tab keeps its theme colour as a stripe, the Twitch status tab is purple.
function renderWindows() {
  const nav = $("windows");
  nav.replaceChildren();
  let lastNet = null;
  const t = state.theme;
  state.windows.forEach((w, i) => {
    if (w.net !== lastNet) { nav.append(span("net", w.net)); lastNet = w.net; }
    const b = document.createElement("button");
    b.className = (same(w, state.cur) ? "current " : "") + (w.highlights ? "hl" : w.unread ? "unread" : "");
    const label = span("", (i + 1) + ":" + (w.name === "(status)" ? "status" : w.name));
    if (w.name === "(status)" && w.net.toLowerCase() === "twitch") {
      label.style.color = t ? t.twitchPurple : "#9146FF";
    } else if (t && t.tabs.length) {
      b.style.borderLeftColor = t.tabs[i % t.tabs.length];
    }
    b.append(label);
    if (w.highlights) b.append(span("badge", "!" + w.highlights));
    else if (w.unread) b.append(span("badge", "+" + w.unread));
    if (w.name.startsWith("#")) {
      const x = span("close", "×");
      x.title = "Leave " + w.name;
      x.onclick = (e) => { e.stopPropagation(); execCmd("/part " + w.name, w); };
      b.append(x);
    }
    b.onclick = () => switchTo(w);
    nav.append(b);
  });
  if (state.windows.length) {
    const add = document.createElement("button");
    add.className = "add";
    add.textContent = "+ join channel";
    add.onclick = joinDialog;
    nav.append(add);
  }
  const w = state.cur;
  $("wintitle").textContent = w ? w.net + " " + w.name : "";
  $("tools").hidden = !(w && w.name.startsWith("#"));
  $("chatMenuBtn").hidden = !isMod();
  const on = w && state.connected[w.net];
  $("conn").textContent = on ? "connected" : "offline";
  $("conn").className = "conn " + (on ? "on" : "off");
}

async function refreshState() {
  const s = await api("/api/state");
  state.windows = s.windows;
  state.connected = s.connected;
  if (!state.cur || !state.windows.some((w) => same(w, state.cur))) {
    state.cur = state.windows.find((w) => w.name.startsWith("#")) || state.windows[0] || null;
    renderWindows();
    await loadLines();
  }
  renderWindows();
  refreshNicks();
  if (state.cur && !state.scopes[state.cur.net]) fetchScopes(state.cur.net);
}

async function switchTo(w) {
  if (same(w, state.cur)) return;
  state.cur = { net: w.net, name: w.name };
  const info = state.windows.find((x) => same(x, w));
  if (info) { info.unread = 0; info.highlights = 0; }
  renderWindows();
  api("/api/read", { net: w.net, name: w.name });
  refreshNicks();
  await loadLines();
  $("input").focus();
}

async function refreshNicks() {
  const el = $("nicks");
  const w = state.cur;
  el.hidden = !(state.showNicks && w && w.name.startsWith("#"));
  if (el.hidden) return;
  const members = await api("/api/nicks?net=" + encodeURIComponent(w.net) + "&name=" + encodeURIComponent(w.name));
  if (!state.cur || !same(w, state.cur)) return;
  el.replaceChildren(span("dim", members.length + " here"));
  for (const m of members) {
    const n = span("nick", m.name);
    n.dataset.nick = m.name;
    n.style.color = nickColor(m.color, m.name);
    el.append(n);
  }
}

function toggleNicks() { state.showNicks = !state.showNicks; refreshNicks(); }
$("nicksBtn").onclick = () => { toggleNicks(); $("input").focus(); };

// Mentions in a background tab: desktop notification (if permitted) and a counter in the tab title.
function notifyMention(w, l) {
  if (!document.hidden && same(w, state.cur)) return;
  if (document.hidden) { state.missed++; document.title = "(" + state.missed + ") girsi"; }
  if ("Notification" in window && Notification.permission === "granted") {
    new Notification(w.name + " - " + l.nick, { body: l.text, tag: "girsi-" + w.name });
  }
}
window.addEventListener("focus", () => { state.missed = 0; document.title = "girsi"; });

function onEvent(ev) {
  const w = { net: ev.net, name: ev.name };
  switch (ev.kind) {
    case "line": {
      if (ev.line.highlight) notifyMention(w, ev.line);
      if (same(w, state.cur)) {
        appendLine(ev.line);
        api("/api/read", w);
      } else {
        const info = state.windows.find((x) => same(x, w));
        const own = ev.line.kind === "own" || ev.line.kind === "ownaction" || ev.line.kind === "status";
        if (info && !own) { info.unread++; if (ev.line.highlight) info.highlights++; renderWindows(); }
      }
      break;
    }
    case "opened": case "closed": case "network": case "role": refreshState(); break;
    case "nicks": if (state.cur && same(w, state.cur)) refreshNicks(); break;
    case "lines": if (state.cur && same(w, state.cur)) loadLines(); break;
    case "theme": loadTheme().then(() => { renderWindows(); loadLines(); refreshNicks(); }); break;
  }
}

function connect() {
  const es = new EventSource("/api/events");
  es.onopen = () => refreshState().then(loadLines);
  es.onmessage = (m) => onEvent(JSON.parse(m.data));
  es.onerror = () => { $("conn").textContent = "reconnecting..."; $("conn").className = "conn off"; };
}

function localWin(arg) {
  const a = arg.trim().toLowerCase();
  const n = /^\d+$/.test(a) ? parseInt(a, 10) : 0;
  const w = n ? state.windows[n - 1] : state.windows.find((x) => x.name.toLowerCase() === a || x.name.toLowerCase() === "#" + a);
  if (w) switchTo(w);
  else if (state.cur) appendLine({ time: new Date().toISOString(), kind: "error", text: "no such window: " + arg });
}

$("form").addEventListener("submit", async (e) => {
  e.preventDefault();
  if ("Notification" in window && Notification.permission === "default") Notification.requestPermission();
  const input = $("input"), text = input.value.trim();
  input.value = "";
  if (!text || !state.cur) return;
  if (state.history[state.history.length - 1] !== text) state.history.push(text);
  state.histPos = state.history.length;
  const m = /^\/win(?:dow)?\s+(.+)$/.exec(text);
  if (m) { localWin(m[1]); return; }
  await execCmd(text);
});

// Runs a command in a window (default: the current one) and handles quit and /join focus.
async function execCmd(text, w = state.cur) {
  if (!w) return null;
  const res = await api("/api/exec", { net: w.net, name: w.name, text });
  if (res && res.quit) document.body.textContent = "girsi has exited.";
  else if (res && res.focus) { await refreshState(); switchTo(res.focus); }
  return res;
}

// Tab completion: the first Tab fetches candidates for the last word, further Tabs cycle (Shift+Tab backwards).
// Any other key ends the cycle. start is a byte offset; the UTF-8 round trip keeps it valid for JS strings.
let comp = null;

async function tabComplete(input, dir) {
  if (!comp) {
    const enc = new TextEncoder(), dec = new TextDecoder();
    const bytes = enc.encode(input.value);
    const res = await api("/api/complete", { net: state.cur.net, name: state.cur.name, text: input.value });
    if (!res.candidates.length) return;
    comp = { base: dec.decode(bytes.slice(0, res.start)), cands: res.candidates, idx: dir > 0 ? -1 : 0 };
  }
  comp.idx = (comp.idx + dir + comp.cands.length) % comp.cands.length;
  input.value = comp.base + comp.cands[comp.idx];
}

$("input").addEventListener("keydown", (e) => {
  if (e.key === "Tab") {
    e.preventDefault();
    if (state.cur) tabComplete(e.target, e.shiftKey ? -1 : 1);
    return;
  }
  if (e.key !== "Shift") comp = null;
  if (e.altKey && /^[1-9]$/.test(e.key)) { const w = state.windows[+e.key - 1]; if (w) { e.preventDefault(); switchTo(w); } return; }
  if (e.altKey && /^[nN]$/.test(e.key)) { e.preventDefault(); toggleNicks(); return; }
  if (e.altKey && /^[wW]$/.test(e.key)) {
    e.preventDefault();
    if (state.cur && state.cur.name.startsWith("#")) api("/api/exec", { net: state.cur.net, name: state.cur.name, text: "/part" });
    return;
  }
  if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
  e.preventDefault();
  if (!state.history.length) return;
  state.histPos = Math.min(Math.max(state.histPos + (e.key === "ArrowUp" ? -1 : 1), 0), state.history.length);
  e.target.value = state.history[state.histPos] || "";
});

function field(label, input, cls) {
  const l = document.createElement("label");
  if (cls) l.className = cls;
  l.append(cls === "check" ? input : label + " ", cls === "check" ? label : input);
  return l;
}

function textInput(value, type, placeholder) {
  const i = document.createElement("input");
  i.type = type || "text";
  i.value = value || "";
  if (placeholder) i.placeholder = placeholder;
  return i;
}

function checkInput(value) {
  const i = document.createElement("input");
  i.type = "checkbox";
  i.checked = !!value;
  return i;
}

let cfgView = null, cfgInputs = [];

async function openSettings() {
  cfgView = await api("/api/config");
  cfgInputs = [];
  $("cfgPath").textContent = cfgView.path;
  $("cfgLogDir").value = cfgView.logDir;
  const box = $("cfgNets");
  box.replaceChildren();
  for (const n of cfgView.chatnets) {
    const fs = document.createElement("fieldset");
    const lg = document.createElement("legend");
    lg.textContent = n.name;
    const add = (key, el, orig) => cfgInputs.push({ net: n.name, key, el, orig });
    const nick = textInput(n.nick, "text", "Twitch login");
    const token = textInput("", "password", n.tokenSet ? "set - leave empty to keep" : "OAuth token (chat:read chat:edit)");
    token.autocomplete = "off";
    const channels = textInput(n.channels.join(", "), "text", "#channel, #other");
    const auto = checkInput(n.autoconnect);
    const addr = textInput(n.address);
    const tls = checkInput(n.tls);
    add("address", addr, n.address); add("tls", tls, n.tls); add("channels", channels, n.channels.join(", "));
    add("autoconnect", auto, n.autoconnect); add("nick", nick, n.nick); add("token", token, "");
    const clientId = textInput(n.clientId, "text", "Twitch app client id (for /auth login)");
    add("client_id", clientId, n.clientId);
    fs.append(lg, field("Nick", nick), field("OAuth token", token), field("Client id", clientId), field("Channels", channels),
      field("Autoconnect", auto, "check"), field("Address", addr), field("TLS", tls, "check"));
    const row = document.createElement("div");
    row.className = "authrow";
    for (const [label, mode, tip] of [["Log in (chat)", "", "chat:read chat:edit"], ["Log in + moderation", " mod", "ban, timeout, delete, chat modes"],
      ["Log in (all features)", " full", "moderation, announce, shoutout, raid, title/game, whispers"], ["Check token", "status", ""]]) {
      const b = document.createElement("button");
      b.type = "button"; b.textContent = label; b.title = tip;
      b.onclick = () => authAction(n.name, mode === "status" ? "/auth status" : "/auth login" + mode);
      row.append(b);
    }
    fs.append(row);
    box.append(fs);
  }
  const sel = $("cfgTheme");
  sel.replaceChildren(...((state.theme && state.theme.themes) || []).map((name) => {
    const o = document.createElement("option");
    o.value = o.textContent = name;
    o.selected = state.theme.name === name;
    return o;
  }));
  setCfgMsg("", "");
  if (!$("settings").open) $("settings").showModal();
}

function setCfgMsg(text, cls) { const m = $("cfgMsg"); m.textContent = text; m.className = cls; }

async function saveSettings() {
  const changes = [];
  if ($("cfgLogDir").value.trim() !== cfgView.logDir) changes.push({ key: "log_dir", value: $("cfgLogDir").value });
  for (const f of cfgInputs) {
    const v = f.el.type === "checkbox" ? f.el.checked : f.el.value.trim();
    if (v !== f.orig && !(f.key === "token" && v === "")) changes.push({ key: f.net + "." + f.key, value: String(v) });
  }
  const msgs = [];
  for (const c of changes) {
    const res = await api("/api/config", c);
    if (res.error) { setCfgMsg(c.key + ": " + res.error, "err"); return; }
    msgs.push(res.message);
  }
  await openSettings();
  setCfgMsg(msgs.length ? msgs.join("; ") : "No changes.", "ok");
  refreshState();
}

$("settingsBtn").onclick = () => openSettings();
$("cfgTheme").onchange = (e) => execCmd("/theme " + e.target.value, state.cur || state.windows[0]);

// Runs an /auth command in the chatnet's status window and shows it (the device code is printed there).
async function authAction(net, cmd) {
  const w = state.windows.find((x) => x.net === net && x.name === "(status)");
  if (!w) return;
  $("settings").close();
  await switchTo(w);
  await execCmd(cmd, w);
  state.scopes = {};
}
$("cfgClose").onclick = () => $("settings").close();
$("settingsForm").addEventListener("submit", (e) => { e.preventDefault(); saveSettings(); });

// ---- Popup menus and prompts: buttons and dropdowns for the commands (everything goes through /api/exec) ----

let menuOpen = false;

function closeMenu() { $("menu").hidden = true; menuOpen = false; }

// items: {hdr}, {sep: true}, or {label, run, danger}. at: an element (opens below it) or a mouse event.
function showMenu(at, items) {
  const menu = $("menu");
  menu.replaceChildren();
  for (const it of items) {
    if (it.sep) { menu.append(Object.assign(document.createElement("div"), { className: "sep" })); continue; }
    if (it.hdr) { menu.append(span("hdr", it.hdr)); continue; }
    const b = document.createElement("button");
    b.type = "button"; b.textContent = it.label; b.setAttribute("role", "menuitem");
    if (it.danger) b.className = "danger";
    b.onclick = () => { closeMenu(); it.run(); };
    menu.append(b);
  }
  menu.hidden = false;
  menuOpen = true;
  const r = at.getBoundingClientRect ? at.getBoundingClientRect() : { left: at.clientX, bottom: at.clientY };
  menu.style.left = Math.max(0, Math.min(r.left, innerWidth - menu.offsetWidth - 4)) + "px";
  menu.style.top = Math.max(0, Math.min(r.bottom, innerHeight - menu.offsetHeight - 4)) + "px";
  const first = menu.querySelector("button");
  if (first) first.focus();
}

document.addEventListener("mousedown", (e) => { if (menuOpen && !$("menu").contains(e.target)) closeMenu(); });
document.addEventListener("keydown", (e) => { if (e.key === "Escape" && menuOpen) { closeMenu(); $("input").focus(); } });
window.addEventListener("resize", closeMenu);
$("menu").addEventListener("keydown", (e) => {
  if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
  e.preventDefault();
  const bs = [...$("menu").querySelectorAll("button")];
  const i = bs.indexOf(document.activeElement);
  bs[(i + (e.key === "ArrowDown" ? 1 : -1) + bs.length) % bs.length].focus();
});

// Modal prompt with text fields; resolves to {name: value} or null. confirm-only when fields is empty.
function ask(title, fields, opts = {}) {
  const dlg = $("prompt");
  $("promptTitle").textContent = title;
  $("promptText").textContent = opts.text || "";
  $("promptOk").textContent = opts.ok || "OK";
  $("promptOk").className = opts.danger ? "danger" : "";
  const box = $("promptFields");
  box.replaceChildren();
  const inputs = fields.map((f) => {
    const l = document.createElement("label");
    const i = f.options ? document.createElement("select") : textInput(f.value, "text", f.placeholder);
    if (f.options) for (const o of f.options) i.append(new Option(o, o));
    if (f.value && f.options) i.value = f.value;
    if (f.required) i.required = true;
    l.append(f.label + " ", i);
    box.append(l);
    return [f.name, i];
  });
  return new Promise((resolve) => {
    const done = () => {
      dlg.removeEventListener("close", done);
      resolve(dlg.returnValue === "ok" ? Object.fromEntries(inputs.map(([n, i]) => [n, i.value.trim()])) : null);
    };
    dlg.addEventListener("close", done);
    dlg.returnValue = "";
    dlg.showModal();
    if (inputs.length) inputs[0][1].focus();
  });
}
$("promptCancel").onclick = () => $("prompt").close("cancel");

const cmdNick = (n) => n.replace(/^@/, "");

// ---- Capability gating: the user's role in the channel (from IRC USERSTATE) and the token's OAuth scopes ----

const SC = {
  bans: "moderator:manage:banned_users", chat: "moderator:manage:chat_messages", modes: "moderator:manage:chat_settings",
  announce: "moderator:manage:announcements", shout: "moderator:manage:shoutouts",
  raid: "channel:manage:raids", broadcast: "channel:manage:broadcast", whisper: "user:manage:whispers",
};

function curRole() {
  const w = state.cur && state.windows.find((x) => same(x, state.cur));
  return (w && w.role) || "";
}
const isMod = () => curRole() !== "";

async function fetchScopes(net, force) {
  try {
    const r = await api("/api/scopes?net=" + encodeURIComponent(net) + (force ? "&force=1" : ""));
    if (r.scopes) { state.scopes[net] = r.scopes; renderWindows(); }
  } catch (e) { /* leave unknown */ }
}
// Unknown scopes (not fetched yet) are treated as granted so menus are not hidden spuriously.
const hasScope = (s) => !state.cur || !state.scopes[state.cur.net] || state.scopes[state.cur.net].includes(s);

// g(role, scope, item): role "mod" = moderator or broadcaster, "bc" = broadcaster only.
const g = (role, scope, item) => ({ ...item, role, scope });
const roleOk = (r) => !r || r === "any" || (r === "bc" ? curRole() === "broadcaster" : isMod());

// Drops items the user cannot use; headers/separators left without items go too. Adds a login hint when only scopes are missing.
function gate(items) {
  let lacking = false;
  const kept = items.filter((it) => {
    if (it.sep || it.hdr || !it.role) return true;
    if (!roleOk(it.role)) return false;
    if (it.scope && !hasScope(it.scope)) { lacking = true; return false; }
    return true;
  });
  const out = [];
  kept.forEach((it, i) => {
    if (it.sep || it.hdr) {
      const next = kept[i + 1];
      if (!next || next.sep || (it.sep && out.length === 0)) return;
      if (it.hdr && next.hdr) return;
    }
    out.push(it);
  });
  while (out.length && out[out.length - 1].sep) out.pop();
  if (lacking) {
    if (out.length) out.push({ sep: true });
    out.push({ label: "Log in with more permissions…", run: () => authAction(state.cur.net, "/auth login full") });
  }
  return out;
}

// Slash-command runners for the current channel window.
const run = (text) => () => execCmd(text);
function runAsk(title, fields, build, opts) {
  return async () => {
    const v = await ask(title, fields, opts);
    if (v) { const text = build(v); if (text) execCmd(text); }
  };
}

function chatMenu() {
  const mod = (scope, item) => g("mod", scope, item);
  return gate([
    mod(SC.modes, { hdr: "Slow mode" }),
    ...[["Off", "off"], ["5 seconds", "5"], ["30 seconds", "30"], ["2 minutes", "120"]].map(([l, a]) => mod(SC.modes, { label: l, run: run("/slow " + a) })),
    { sep: true }, { hdr: "Followers-only" },
    ...[["Off", "off"], ["All followers", ""], ["10 minutes", "10m"], ["1 hour", "1h"], ["1 day", "1d"]].map(([l, a]) => mod(SC.modes, { label: l, run: run("/followers " + a) })),
    { sep: true }, { hdr: "Other modes" },
    mod(SC.modes, { label: "Subscribers-only on", run: run("/subscribers on") }), mod(SC.modes, { label: "Subscribers-only off", run: run("/subscribers off") }),
    mod(SC.modes, { label: "Emote-only on", run: run("/emoteonly on") }), mod(SC.modes, { label: "Emote-only off", run: run("/emoteonly off") }),
    mod(SC.modes, { label: "Unique chat on", run: run("/uniquechat on") }), mod(SC.modes, { label: "Unique chat off", run: run("/uniquechat off") }),
    { sep: true },
    mod(SC.chat, { label: "Clear chat…", danger: true, run: async () => { if (await ask("Clear chat", [], { text: "Remove all messages from " + state.cur.name + " for everyone?", ok: "Clear", danger: true })) execCmd("/clear"); } }),
  ]);
}

function channelMenu() {
  const bc = (scope, item) => g("bc", scope, item);
  const mod = (scope, item) => g("mod", scope, item);
  return gate([
    { label: "Stream info", run: run("/stream") },
    { label: "Show title", run: run("/title") }, { label: "Show category", run: run("/game") },
    { sep: true },
    bc(SC.broadcast, { label: "Set title…", run: runAsk("Set title", [{ name: "t", label: "Title", required: true }], (v) => "/title " + v.t) }),
    bc(SC.broadcast, { label: "Set category…", run: runAsk("Set category", [{ name: "g", label: "Category", required: true }], (v) => "/game " + v.g) }),
    { sep: true },
    mod(SC.announce, { label: "Announcement…", run: runAsk("Announcement", [{ name: "c", label: "Colour", options: ["primary", "blue", "green", "orange", "purple"] }, { name: "t", label: "Text", required: true }], (v) => "/announce " + v.c + " " + v.t) }),
    mod(SC.shout, { label: "Shoutout…", run: runAsk("Shoutout", [{ name: "n", label: "Channel", required: true }], (v) => "/shoutout " + cmdNick(v.n)) }),
    { sep: true },
    bc(SC.raid, { label: "Raid…", run: runAsk("Raid", [{ name: "n", label: "Target channel", required: true }], (v) => "/raid " + cmdNick(v.n), { text: "Only works from your own channel.", ok: "Raid" }) }),
    bc(SC.raid, { label: "Cancel raid", run: run("/unraid") }),
  ]);
}

function userMenu(nick) {
  const input = $("input");
  const mod = (scope, item) => g("mod", scope, item);
  return gate([
    { hdr: nick },
    { label: "Mention", run: () => { input.value += (input.value && !input.value.endsWith(" ") ? " " : "") + "@" + nick + " "; input.focus(); } },
    { label: "Whisper…", scope: SC.whisper, role: "any", run: runAsk("Whisper to " + nick, [{ name: "t", label: "Message", required: true }], (v) => "/w " + nick + " " + v.t) },
    { label: "Open on twitch.tv", run: () => window.open("https://www.twitch.tv/" + encodeURIComponent(nick.toLowerCase()), "_blank", "noopener,noreferrer") },
    { sep: true }, { hdr: "Moderation" },
    ...[["Timeout 1 minute", "1m"], ["Timeout 10 minutes", "10m"], ["Timeout 1 hour", "1h"], ["Timeout 1 day", "1d"]].map(([l, d]) => mod(SC.bans, { label: l, run: run("/timeout " + nick + " " + d) })),
    mod(SC.bans, { label: "Timeout…", run: runAsk("Timeout " + nick, [{ name: "d", label: "Duration (e.g. 600, 10m, 2h, 1d)", value: "10m", required: true }, { name: "r", label: "Reason" }], (v) => "/timeout " + nick + " " + v.d + " " + v.r) }),
    mod(SC.bans, { label: "Ban…", danger: true, run: runAsk("Ban " + nick, [{ name: "r", label: "Reason" }], (v) => "/ban " + nick + " " + v.r, { ok: "Ban", danger: true }) }),
    mod(SC.bans, { label: "Unban / untimeout", run: run("/unban " + nick) }),
    mod(SC.chat, { label: "Delete latest message", run: run("/delete " + nick) }),
    mod(SC.shout, { label: "Shoutout", run: run("/shoutout " + nick) }),
    { sep: true },
    { label: "Ignore", run: run("/ignore " + nick) }, { label: "Stop ignoring", run: run("/unignore " + nick) },
  ]);
}

$("chatMenuBtn").onclick = (e) => showMenu(e.currentTarget, chatMenu());
$("chanMenuBtn").onclick = (e) => showMenu(e.currentTarget, channelMenu());
for (const area of [$("log"), $("nicks")]) {
  area.addEventListener("click", (e) => {
    const n = e.target.closest(".nick[data-nick]");
    if (n && state.cur && state.cur.name.startsWith("#")) { e.stopPropagation(); showMenu(e, userMenu(n.dataset.nick)); }
  });
}

function joinDialog() {
  const net = (state.cur || state.windows[0] || {}).net;
  if (!net) return;
  ask("Join channel", [{ name: "c", label: "Channel", placeholder: "#channel", required: true }]).then((v) => {
    if (v) execCmd("/join " + v.c, state.windows.find((w) => w.net === net && w.name === "(status)") || state.cur);
  });
}

async function firstRunSetup() {
  const cfg = await api("/api/config");
  if (cfg.chatnets.some((n) => !n.nick || !n.tokenSet)) openSettings();
}

loadTheme().then(refreshState).then(connect).then(firstRunSetup);
