"use strict";
// girsi web UI. All remote text is inserted with textContent / createTextNode, never innerHTML.

const MAX_LINES = 1000;
const MARKS = [["broadcaster", "~"], ["moderator", "@"], ["vip", "%"], ["subscriber", "+"], ["founder", "+"]];
const PALETTE = ["#FF4500", "#2E8B57", "#1E90FF", "#DAA520", "#FF69B4", "#00CED1", "#9ACD32", "#B22222", "#8A2BE2", "#5F9EA0"]; // until the theme is loaded

const $ = (id) => document.getElementById(id);
const state = { windows: [], connected: {}, cur: null, history: [], histPos: 0, showNicks: false, missed: 0, theme: null };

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

// Black or white text for a #rrggbb background.
function contrast(bg) {
  const n = parseInt(bg.slice(1), 16);
  return (299 * (n >> 16) + 587 * ((n >> 8) & 255) + 114 * (n & 255)) / 1000 > 140 ? "#000000" : "#ffffff";
}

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

// Renders message text, replacing emote ranges (rune offsets) with images from Twitch's CDN.
function renderText(text, emotes) {
  const out = span("text");
  const runes = Array.from(text);
  let pos = 0;
  for (const e of emotes || []) {
    if (e.start < pos || e.end >= runes.length || !/^[A-Za-z0-9_]+$/.test(e.id)) continue;
    out.append(runes.slice(pos, e.start).join(""));
    const img = document.createElement("img");
    img.className = "emote";
    img.alt = runes.slice(e.start, e.end + 1).join("");
    img.title = img.alt;
    img.src = "https://static-cdn.jtvnw.net/emoticons/v2/" + e.id + "/default/dark/1.0";
    out.append(img);
    pos = e.end + 1;
  }
  out.append(runes.slice(pos).join(""));
  return out;
}

function renderLine(l) {
  const row = document.createElement("div");
  row.className = "line " + l.kind + (l.highlight ? " hl" : "");
  const d = new Date(l.time);
  row.append(span("ts", String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0")));
  const marks = (l.badges || []).map((b) => (MARKS.find((m) => m[0] === b.name) || [, ""])[1]).join("");
  const nick = () => { const n = span("nick", l.nick); n.style.color = l.kind.startsWith("own") ? "" : nickColor(l.color, l.nick); return n; };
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

// Tabs as in the TUI: own background per tab from the theme, the Twitch status tab is purple text without background.
function renderWindows() {
  const nav = $("windows");
  nav.replaceChildren();
  const multi = new Set(state.windows.map((w) => w.net)).size > 1;
  const t = state.theme;
  state.windows.forEach((w, i) => {
    const b = document.createElement("button");
    b.className = (same(w, state.cur) ? "current " : "") + (w.highlights ? "hl" : "");
    const name = w.name === "(status)" ? w.net : multi ? w.net + "/" + w.name : w.name;
    const mark = w.highlights ? " !" + w.highlights : w.unread ? " +" + w.unread : "";
    b.textContent = (i + 1) + ":" + name + mark;
    if (w.name === "(status)" && w.net.toLowerCase() === "twitch") {
      b.style.color = t ? t.twitchPurple : "#9146FF";
    } else if (t && t.tabs.length) {
      const bg = t.tabs[i % t.tabs.length];
      b.style.background = bg;
      b.style.color = contrast(bg);
    }
    b.onclick = () => switchTo(w);
    nav.append(b);
  });
  const w = state.cur;
  $("wintitle").textContent = w ? w.net + " " + w.name : "";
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
    case "opened": case "closed": case "network": refreshState(); break;
    case "nicks": if (state.cur && same(w, state.cur)) refreshNicks(); break;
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
  const res = await api("/api/exec", { net: state.cur.net, name: state.cur.name, text });
  if (res && res.quit) document.body.textContent = "girsi has exited.";
  else if (res && res.focus) { await refreshState(); switchTo(res.focus); }
});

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
    box.append(fs);
  }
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
$("cfgClose").onclick = () => $("settings").close();
$("settingsForm").addEventListener("submit", (e) => { e.preventDefault(); saveSettings(); });

async function firstRunSetup() {
  const cfg = await api("/api/config");
  if (cfg.chatnets.some((n) => !n.nick || !n.tokenSet)) openSettings();
}

loadTheme().then(refreshState).then(connect).then(firstRunSetup);
