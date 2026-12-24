"use strict";

/* ---------- settings model ---------- */
const DEFAULT_SETTINGS = {
  notifications: { desktop: true, mail: true, calendar: true, calendarMinutes: 10, sound: true, soundFile: "", preview: true, pollSeconds: 30 },
  appearance: { theme: "auto", listWidth: "full", windowControls: "auto" },
  mail: { refreshSeconds: 60, confirmDelete: true, cacheMinutes: 5, offlineDays: 30, loadRemoteImages: false, markReadOnOpen: true, signature: "" },
  desktop: { trayIcon: true, closeToTray: true, startMinimized: false, freeMemory: true, hardwareAcceleration: false },
  auth: { clientId: "", resource: "" },
  calendar: { defaultView: "week", weekStart: "auto" },
  mcp: { enabled: false, token: "", allowWrite: false, maxResults: 50, port: 8485 },
};

// mergeSettings copies stored values into target. The object is kept: open
// controls refer to it.
function mergeSettings(target, raw) {
  for (const section of Object.keys(target)) Object.assign(target[section], (raw && raw[section]) || {});
  return target;
}

/* ---------- state ---------- */
const state = {
  accounts: [],
  settings: mergeSettings(JSON.parse(JSON.stringify(DEFAULT_SETTINGS)), null),
  account: null,
  platform: "",
  view: "mail",
  folders: [],
  folder: "inbox", // folder ID, or "inbox" for the inbox of any account
  messages: [],
  selected: new Set(),
  selectAnchor: null,
  unreadOnly: false,
  search: "",
  selectedMessage: null,
  nextCursor: "",
  cursorStale: false, // messages were removed, so the cursor no longer fits
  pagesStale: false, // later pages must not come from the cache
  loadingMore: false,
  listLoadedAt: 0,
  calMonth: startOfMonth(new Date()),
  calView: "week",
  calWeekStart: null,
  calEvents: [],
  calSyncedAt: null,
  calStale: false,
  calSelectedDay: new Date(),
  calScroll: null,
};

const $ = (id) => document.getElementById(id);
const el = (tag, cls, text) => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
};

const SVG_NS = "http://www.w3.org/2000/svg";

function icon(name, cls) {
  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("class", "icon" + (cls ? " " + cls : ""));
  svg.setAttribute("aria-hidden", "true");
  const use = document.createElementNS(SVG_NS, "use");
  use.setAttribute("href", "#i-" + name);
  svg.appendChild(use);
  return svg;
}

function iconBtn(name, title, cls) {
  const b = el("button", "icon-btn" + (cls ? " " + cls : ""));
  b.type = "button";
  b.title = title;
  b.setAttribute("aria-label", title);
  b.appendChild(icon(name));
  return b;
}

// textBtn is a labelled button, with an icon when one is named.
function textBtn(label, cls, iconName, onClick) {
  const b = el("button", "btn " + (cls || ""));
  b.type = "button";
  if (iconName) b.appendChild(icon(iconName));
  b.appendChild(el("span", null, label));
  if (onClick) b.addEventListener("click", onClick);
  return b;
}

/* ---------- backend ---------- */
let sessionToken = "";

// The native desktop shell embeds WebKitGTK; there window.open() cannot create
// browser windows, so sign-in pages are opened by the Go process instead.
// The desktop shell marks itself with ?shell=desktop (WebKitGTK's user agent
// does not reliably say WebKitGTK). The flag survives redirects via
// sessionStorage.
if (new URLSearchParams(location.search).get("shell") === "desktop") {
  try { sessionStorage.setItem("ogShell", "desktop"); } catch (e) { /* the flag is optional */ }
}
let shellFlag = "";
try { shellFlag = sessionStorage.getItem("ogShell") || ""; } catch (e) { /* the flag is optional */ }
const EMBEDDED = shellFlag === "desktop" || /WebKitGTK/i.test(navigator.userAgent);

async function startSession() {
  const s = await fetch("/api/session").then((r) => r.json());
  sessionToken = s.token || "";
  state.platform = s.platform || "";
}

async function request(path, opts) {
  const options = Object.assign({}, opts);
  const send = () => {
    options.headers = Object.assign({}, (opts && opts.headers) || {}, { "X-Auth-Token": sessionToken });
    return fetch(path, options);
  };
  let res = await send();
  if (res.status === 401) {
    // The program was restarted behind an open browser tab.
    await startSession();
    res = await send();
  }
  if (!res.ok) {
    let data = null;
    try { data = await res.json(); } catch { /* no details */ }
    throw new Error((data && data.error) || `HTTP ${res.status}`);
  }
  return res;
}

async function api(path, opts) {
  const res = await request(path, opts);
  try { return await res.json(); } catch { return null; }
}

function sendJSON(method, path, body) {
  return api(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

function q(params) {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== "") u.set(k, v);
  }
  return u.toString();
}

// explain turns a technical error into something a person can act on.
function explain(e) {
  const msg = String((e && e.message) || e || "");
  if (isSignedOut(msg)) return "Your sign-in has expired. Sign in again to continue.";
  if (isOffline(msg)) return "The mail server cannot be reached. Check your internet connection.";
  return msg;
}

function isOffline(msg) {
  return /no such host|network is unreachable|no route to host|connection (refused|reset)|i\/o timeout|deadline exceeded|TLS handshake|Load failed|Failed to fetch/i.test(msg);
}

function isSignedOut(msg) {
  return /not signed in|no credentials|invalid_grant|AADSTS(50173|700082|70008|50078)/i.test(msg || "");
}

/* ---------- utils ---------- */
function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
}

let toastTimer = null;
// toast shows a short message, optionally with one action ({label, run}).
function toast(msg, isError, action) {
  const t = $("toast");
  t.textContent = "";
  t.appendChild(icon(isError ? "alert" : "check"));
  t.appendChild(el("span", "toast-text", msg));
  if (action) {
    const b = el("button", "toast-action", action.label);
    b.type = "button";
    b.addEventListener("click", () => { t.hidden = true; action.run(); });
    t.appendChild(b);
  }
  t.className = "toast" + (isError ? " error" : "");
  t.setAttribute("role", isError ? "alert" : "status");
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, isError || action ? 6000 : 2500);
}

function toastError(e) { toast(explain(e), true); }

// copyText also works where the clipboard API is missing, as on the desktop
// app's own address scheme.
async function copyText(text, done) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const area = el("textarea", "offscreen");
    area.value = text;
    document.body.appendChild(area);
    area.select();
    const copied = document.execCommand("copy");
    area.remove();
    if (!copied) { toast("Copying did not work. Select the text and press Ctrl+C.", true); return; }
  }
  toast(done || "Copied");
}

function hasFiles(e) { return !!e.dataTransfer && Array.from(e.dataTransfer.types || []).includes("Files"); }

// debounce delays a call until the input settles, but not longer than
// `longest`; cancel() drops it.
function debounce(fn, ms, longest) {
  let timer = null;
  let since = 0;
  const run = (...args) => {
    if (timer === null) since = Date.now();
    clearTimeout(timer);
    const wait = longest ? Math.min(ms, Math.max(0, since + longest - Date.now())) : ms;
    timer = setTimeout(() => { timer = null; fn(...args); }, wait);
  };
  run.cancel = () => { clearTimeout(timer); timer = null; };
  return run;
}

function startOfMonth(d) { return new Date(d.getFullYear(), d.getMonth(), 1); }
function startOfDay(d) { return new Date(d.getFullYear(), d.getMonth(), d.getDate()); }
function addDays(d, n) { const x = new Date(d); x.setDate(x.getDate() + n); return x; }
function dayKey(d) {
  return `${String(d.getFullYear()).padStart(4, "0")}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}
function sameDay(a, b) { return dayKey(a) === dayKey(b); }

// parseTime reads a date with or without a time. A plain date means that day
// here, not midnight in Greenwich.
function parseTime(value) {
  const day = /^(\d{4})-(\d\d)-(\d\d)$/.exec(value || "");
  return day ? new Date(+day[1], day[2] - 1, +day[3]) : new Date(value);
}

function fmtListTime(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  const now = new Date();
  if (sameDay(d, now)) return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (sameDay(d, addDays(now, -1))) return "Yesterday";
  if (d.getFullYear() === now.getFullYear()) return d.toLocaleDateString([], { month: "short", day: "numeric" });
  return d.toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" });
}
function fmtFull(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  return d.toLocaleString([], { weekday: "short", year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}
function fmtClock(value) {
  const d = new Date(value);
  if (isNaN(d)) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}
function fmtSize(n) {
  if (!n && n !== 0) return "";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}
function localInputValue(d) {
  const pad = (n) => String(n).padStart(2, "0");
  return `${dayKey(d)}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function initials(name, email) {
  const src = (name || email || "?").trim() || "?";
  if (src.includes("@")) return src.slice(0, 2).toUpperCase();
  const parts = src.replace(/["',]/g, " ").trim().split(/\s+/);
  const first = (s) => Array.from(s || "")[0] || "";
  return (first(parts[0]) + first(parts[1])).toUpperCase() || "?";
}
const AVATAR_COLORS = ["#0f6cbd", "#498205", "#8764b8", "#c239b3", "#ca5010", "#038387", "#4f6bed", "#986f0b"];
function avatarColor(seed) {
  let h = 0;
  for (const c of String(seed || "")) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return AVATAR_COLORS[h % AVATAR_COLORS.length];
}
function avatar(name, email, cls) {
  const a = el("div", "avatar " + (cls || ""), initials(name, email));
  a.style.background = avatarColor(email || name || "?");
  return a;
}

/* ---------- addresses ---------- */
// splitAddresses turns a recipient field into addresses. Commas also occur in
// names: quoted ("Doe, Jane" <…>) and, from Outlook, unquoted (Doe, Jane <…>).
function splitAddresses(value) {
  const parts = [];
  let part = "";
  let quoted = false;
  let angle = false;
  for (const c of String(value || "")) {
    if (c === '"') quoted = !quoted;
    else if (!quoted && c === "<") angle = true;
    else if (!quoted && c === ">") angle = false;
    if (!quoted && !angle && /[,;\n]/.test(c)) { parts.push([part, c]); part = ""; } else part += c;
  }
  parts.push([part, ""]);

  const out = [];
  let name = ""; // the start of an unquoted name that contains a comma
  for (const [raw, separator] of parts) {
    const text = raw.trim();
    if (!text) continue;
    const full = name ? name + ", " + text : text;
    if (separator === "," && !text.includes("@") && !text.includes('"')) { name = full; continue; }
    if (name && /<[^>]*>$/.test(text)) out.push(formatAddress(parseAddress(full)));
    else out.push(...(name ? [name, text] : [text]));
    name = "";
  }
  if (name) out.push(name);
  return out;
}

function parseAddress(text) {
  const m = /^(.*?)<([^>]*)>\s*$/s.exec(text || "");
  if (!m) return { name: "", address: String(text || "").trim() };
  return { name: m[1].trim().replace(/^"(.*)"$/s, "$1").replace(/\\(.)/g, "$1"), address: m[2].trim() };
}

function formatAddress({ name, address }) {
  if (!name || name === address) return address;
  const safe = /[^\p{L}\p{N}\s.'’&-]/u.test(name) ? `"${name.replace(/(["\\])/g, "\\$1")}"` : name;
  return `${safe} <${address}>`;
}

function isAddress(text) { return /^[^\s@<>,;"]+@[^\s@<>,;"]+$/.test(parseAddress(text).address); }

function isSelf(text) {
  return !!state.account && parseAddress(text).address.toLowerCase() === state.account.email.toLowerCase();
}

/* ---------- HTML ---------- */
// cleanHTML removes everything from HTML that could run or load code. It parses
// into an inert document, so nothing is loaded while it is checked.
function cleanHTML(html) {
  const doc = new DOMParser().parseFromString(html || "", "text/html");
  doc.querySelectorAll("script,style,iframe,frame,object,embed,link,meta,base,form,input,button,select,textarea,template,noscript,svg,math")
    .forEach((n) => n.remove());
  for (const node of doc.body.querySelectorAll("*")) {
    for (const { name, value } of Array.from(node.attributes)) {
      const url = value.replace(/[\s\u0000-\u001f]/g, "").toLowerCase();
      const unsafeURL = /^(javascript|vbscript|file):/.test(url) || (url.startsWith("data:") && !url.startsWith("data:image/"));
      if (/^on/i.test(name) || name === "srcdoc" || unsafeURL) node.removeAttribute(name);
    }
  }
  return doc.body.innerHTML;
}

// withoutRemotePictures removes from copied text what would be loaded from the
// internet: it tells the sender of a message that somebody works with it. It
// returns null when there is nothing to remove.
function withoutRemotePictures(html) {
  const doc = new DOMParser().parseFromString(html, "text/html");
  let found = !!doc.querySelector("svg,iframe,object,embed") ||
    Array.from(doc.querySelectorAll("style")).some((s) => /url\s*\(|@import|image/i.test(s.textContent));
  for (const n of doc.body.querySelectorAll("*")) {
    for (const name of ["src", "srcset", "background", "poster"]) {
      if (!n.hasAttribute(name) || /^\s*data:[^,]*,[^,]*$/i.test(n.getAttribute(name))) continue;
      n.removeAttribute(name);
      found = true;
    }
    for (const property of Array.from(n.style || [])) {
      if (!/url\(|image/i.test(n.style.getPropertyValue(property))) continue;
      n.style.removeProperty(property);
      found = true;
    }
    if (n.localName === "img" && !n.hasAttribute("src")) n.replaceWith(n.alt || "");
  }
  return found ? cleanHTML(doc.body.innerHTML) : null;
}

// plainText returns a readable text version of a message body.
function plainText(html, fallback) {
  if (fallback && fallback.trim()) return fallback;
  const doc = new DOMParser().parseFromString(html || "", "text/html");
  doc.querySelectorAll("script,style,title").forEach((n) => n.remove());
  doc.querySelectorAll("br").forEach((n) => n.replaceWith("\n"));
  doc.querySelectorAll("p,div,li,tr,h1,h2,h3,h4").forEach((n) => n.append("\n"));
  return doc.body.textContent.replace(/[ \t]+\n/g, "\n").replace(/\n{3,}/g, "\n\n").trim();
}

/* ---------- overlay ---------- */
// One dialog is open at a time. `leave` may veto closing it (unsaved input);
// `closed` cleans up.
const overlay = { seq: 0, leave: null, closed: null, focus: null, openedAt: 0 };

// openOverlay shows a dialog and returns its number, or 0 when the current
// dialog did not want to be closed.
function openOverlay(render, opts) {
  if (!releaseOverlay()) return 0;
  const card = $("overlay-card");
  if ($("overlay").hidden) {
    overlay.focus = document.activeElement;
    overlay.openedAt = Date.now();
  }
  const maximized = card.classList.contains("sheet-max");
  resetCard(card);
  overlay.leave = (opts && opts.leave) || null;
  overlay.closed = (opts && opts.closed) || null;
  const seq = ++overlay.seq;
  $("overlay").hidden = false;
  // Going from message to message keeps a maximized window.
  if (maximized && opts && opts.sameWindow) card.classList.add("sheet-max");
  render(card);
  restoreCardSize(card);
  rememberCardSize(card);
  if (!card.contains(document.activeElement)) card.focus({ preventScroll: true });
  return seq;
}

function overlayIs(seq) { return seq > 0 && seq === overlay.seq && !$("overlay").hidden; }

function releaseOverlay(force) {
  if ($("overlay").hidden) return true;
  if (!force && overlay.leave && overlay.leave() === false) return false;
  const closed = overlay.closed;
  overlay.leave = overlay.closed = null;
  if (closed) closed();
  return true;
}

// finishOverlay closes a dialog whose work is done, unless another one has
// taken its place meanwhile.
function finishOverlay(seq) { if (overlayIs(seq)) closeOverlay(true); }

// closeOverlay returns false when the user wants to keep the dialog open.
function closeOverlay(force) {
  if (!releaseOverlay(force === true)) return false;
  const card = $("overlay-card");
  const read = state.selectedMessage && state.selectedMessage.id;
  const hadFocus = card.contains(document.activeElement) || document.activeElement === document.body;
  overlay.seq++;
  $("overlay").hidden = true;
  resetCard(card);
  state.selectedMessage = null;
  if (hadFocus) returnFocus(overlay.focus, read);
  overlay.focus = null;
  return true;
}

// returnFocus goes back to where the keyboard was: in the message list to the
// message read last. Its row may have been drawn anew.
function returnFocus(from, read) {
  const row = from && from.closest && from.closest(".row");
  const entry = row && (listRows.get(read) || listRows.get(row.dataset.id));
  if (entry) entry.row.focus({ preventScroll: entry.row.dataset.id === row.dataset.id });
  else if (from && from.isConnected) from.focus({ preventScroll: true });
}

function resetCard(card) {
  if (cardSizeObserver) { cardSizeObserver.disconnect(); cardSizeObserver = null; }
  $("overlay").classList.remove("docked");
  card.className = "overlay-card";
  card.innerHTML = "";
  card.style.width = "";
  card.style.height = "";
}

// restoreCardSize applies the saved sheet size (the user can drag the
// bottom-right corner; the size sticks between sessions).
function restoreCardSize(card) {
  let size = null;
  try { size = JSON.parse(localStorage.getItem("ogCardSize") || "null"); } catch (e) { /* use the default size */ }
  if (size && size.w > 300 && size.h > 260) {
    card.style.width = size.w + "px";
    card.style.height = size.h + "px";
  }
}

let cardSizeObserver = null;

function rememberCardSize(card) {
  if (!window.ResizeObserver) return;
  const save = debounce(() => {
    // Dragging the corner sets both; other sizes belong to the window.
    const w = parseFloat(card.style.width), h = parseFloat(card.style.height);
    if (!(w > 300 && h > 260)) return;
    try { localStorage.setItem("ogCardSize", JSON.stringify({ w, h })); } catch (e) { /* not important */ }
  }, 300);
  cardSizeObserver = new ResizeObserver(() => {
    if (!card.classList.contains("sheet-max") && !card.classList.contains("sheet-minimized")) save();
  });
  cardSizeObserver.observe(card);
}

function overlayStops() {
  return Array.from($("overlay-card").querySelectorAll("a[href],button,input,select,textarea,iframe,[contenteditable=true],[tabindex='0']"))
    .filter((n) => !n.disabled && n.offsetParent !== null);
}

// bindFocusGuards catches the focus when it leaves the frame with the message
// text, where the page does not see the Tab key.
function bindFocusGuards() {
  document.querySelectorAll(".focus-guard").forEach((guard, last) => guard.addEventListener("focus", () => {
    const stops = overlayStops();
    (stops[last ? 0 : stops.length - 1] || $("overlay-card")).focus();
  }));
}

// keepFocusInside makes Tab cycle through the open dialog.
function keepFocusInside(e) {
  const stops = overlayStops();
  if (!stops.length) return;
  const at = stops.indexOf(document.activeElement);
  if (e.shiftKey ? at <= 0 : at === stops.length - 1) {
    e.preventDefault();
    stops[e.shiftKey ? stops.length - 1 : 0].focus();
  }
}

// sheetHead builds a dialog's title bar.
function sheetHead(card, title, ...buttons) {
  const head = el("div", "sheet-head");
  const label = el("div", "sheet-title", title);
  label.id = "sheet-title";
  card.setAttribute("aria-labelledby", "sheet-title");
  head.appendChild(label);
  for (const b of buttons) head.appendChild(b);
  addWindowControls(head, card);
  card.appendChild(head);
  return head;
}

// ---- sheet window buttons -------------------------------------------------
// Sheets get native-looking window controls. Their side follows the OS
// convention (macOS: left, Windows/Linux: right) unless the user picks a side
// in Settings → Appearance.
function windowControlsSide() {
  const pref = state.settings.appearance.windowControls;
  if (pref === "left" || pref === "right") return pref;
  return state.platform === "darwin" ? "left" : "right";
}

// addWindowControls renders minimize/maximize/close into a sheet header. The
// side is applied through CSS order, so call order does not matter.
function addWindowControls(head, card) {
  const side = windowControlsSide();
  const mac = side === "left";
  const wrap = el("div", "win-controls " + side + " " + (mac ? "mac" : "win"));
  wrap.setAttribute("role", "group");
  wrap.setAttribute("aria-label", "Window controls");

  const button = (cls, title, glyph, fn) => {
    const b = el("button", "win-btn " + cls, glyph);
    b.type = "button";
    b.title = title;
    b.setAttribute("aria-label", title);
    b.addEventListener("click", fn);
    return b;
  };
  const relabel = (b, title) => { b.title = title; b.setAttribute("aria-label", title); };

  const close = button("close", "Close", "✕", () => closeOverlay());
  // A minimized sheet docks at the bottom, so the list behind it can be used.
  const minimize = (on) => {
    card.classList.toggle("sheet-minimized", on);
    $("overlay").classList.toggle("docked", on);
    relabel(min, on ? "Restore" : "Minimize");
  };
  const min = button("min", "Minimize", "—", () => minimize(!card.classList.contains("sheet-minimized")));
  const max = button("max", card.classList.contains("sheet-max") ? "Restore" : "Maximize", "▢", () => {
    minimize(false);
    relabel(max, card.classList.toggle("sheet-max") ? "Restore" : "Maximize");
  });

  for (const b of (mac ? [close, min, max] : [min, max, close])) wrap.appendChild(b);
  head.appendChild(wrap);
  // Clicking the (collapsed) title bar restores the window, like a taskbar.
  head.addEventListener("click", (e) => {
    if (!e.target.closest("button") && card.classList.contains("sheet-minimized")) minimize(false);
  });
}
