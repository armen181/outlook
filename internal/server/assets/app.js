"use strict";

/* ---------- state ---------- */
const state = {
  accounts: [],
  settings: null,
  account: null,
  view: "mail",
  folders: [],
  folder: "inbox",
  messages: [],
  unreadOnly: false,
  search: "",
  selectedMessage: null,
  calMonth: startOfMonth(new Date()),
  calView: "week",
  calWeekStart: startOfWeek(new Date()),
  calEvents: [],
  calSyncedAt: null,
  calStale: false,
  calSelectedDay: new Date(),
  calRefreshTimer: null,
  nextCursor: "",
  loadingMore: false,
  compose: null,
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
  b.title = title;
  b.setAttribute("aria-label", title);
  b.appendChild(icon(name));
  return b;
}

/* ---------- settings ---------- */
const DEFAULT_SETTINGS = {
  notifications: { desktop: true, mail: true, calendar: true, calendarMinutes: 10, sound: true, soundFile: "", preview: true, pollSeconds: 30 },
  appearance: { theme: "auto", listWidth: "full", windowControls: "auto" },
  mail: { refreshSeconds: 60, confirmDelete: true, cacheMinutes: 5, offlineDays: 30, loadRemoteImages: false, signature: "" },
  desktop: { trayIcon: true, closeToTray: true, startMinimized: false },
  auth: { clientId: "" },
  calendar: { defaultView: "week" },
  mcp: { enabled: false, token: "", allowWrite: false, maxResults: 50 },
};

function mergedSettings(raw) {
  const base = JSON.parse(JSON.stringify(DEFAULT_SETTINGS));
  if (!raw) return base;
  for (const section of Object.keys(base)) {
    Object.assign(base[section], raw[section] || {});
  }
  return base;
}

function applySettings() {
  const s = state.settings || DEFAULT_SETTINGS;
  const root = document.documentElement;
  if (s.appearance.theme === "auto") delete root.dataset.theme;
  else root.dataset.theme = s.appearance.theme;
  root.dataset.listWidth = s.appearance.listWidth;
  scheduleMailRefresh();
}

async function saveSettings(toastMsg) {
  try {
    const data = await api("/api/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(state.settings),
    });
    state.settings = mergedSettings(data.settings);
    applySettings();
    if (toastMsg) toast(toastMsg);
  } catch (e) {
    toast(e.message, true);
  }
}

let mailRefreshTimer = null;
function scheduleMailRefresh() {
  if (mailRefreshTimer) clearInterval(mailRefreshTimer);
  const seconds = (state.settings || DEFAULT_SETTINGS).mail.refreshSeconds || 60;
  mailRefreshTimer = setInterval(() => {
    if (!document.hidden && state.view === "mail" && state.account) loadMessages();
  }, seconds * 1000);
}

function openSettings() {
  const s = state.settings || DEFAULT_SETTINGS;
  openOverlay((card) => {
    const head = el("div", "sheet-head");
    addWindowControls(head, card, {});
    head.appendChild(el("div", "sheet-title", "Settings"));
    card.appendChild(head);

    const body = el("div", "sheet-body");

    const section = (title) => {
      const sec = el("div", "settings-section");
      sec.appendChild(el("h3", "settings-section-title", title));
      body.appendChild(sec);
      return sec;
    };

    const row = (sec, label, hint, control) => {
      const r = el("div", "settings-row");
      const main = el("div", "settings-main");
      main.appendChild(el("div", "settings-label", label));
      if (hint) main.appendChild(el("div", "settings-hint", hint));
      r.appendChild(main);
      const ctrl = el("div", "settings-control");
      if (Array.isArray(control)) control.forEach((c) => ctrl.appendChild(c));
      else ctrl.appendChild(control);
      r.appendChild(ctrl);
      sec.appendChild(r);
      return r;
    };

    const toggle = (value, onChange) => {
      const label = el("label", "toggle");
      const input = document.createElement("input");
      input.type = "checkbox";
      input.checked = !!value;
      input.addEventListener("change", () => { onChange(input.checked); saveSettings("Settings saved"); });
      label.appendChild(input);
      const track = el("span", "toggle-track");
      track.appendChild(el("span", "toggle-thumb"));
      label.appendChild(track);
      return label;
    };

    const select = (value, options, onChange) => {
      const sel = document.createElement("select");
      for (const [val, label] of options) {
        const o = el("option", null, label);
        o.value = val;
        if (val === value) o.selected = true;
        sel.appendChild(o);
      }
      sel.addEventListener("change", () => { onChange(sel.value); saveSettings("Settings saved"); });
      return sel;
    };

    // ---- Sign-in ----
    const signin = section("Sign-in");
    let customClient = el("input");
    customClient.type = "text";
    customClient.placeholder = "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx";
    const isPresetClient = ["", "graph", "outlook", "office"].includes(s.auth.clientId);
    customClient.value = isPresetClient ? "" : s.auth.clientId;
    customClient.disabled = isPresetClient;
    customClient.addEventListener("change", () => {
      s.auth.clientId = customClient.value.trim();
      saveSettings("Settings saved");
    });
    row(signin, "Default sign-in app", "App identity used for new sign-ins (some companies require admin approval for the default)",
      select(isPresetClient ? s.auth.clientId : "custom", [
        ["", "Automatic (Microsoft Graph CLI)"],
        ["outlook", "Outlook Mobile app — usually pre-approved"],
        ["office", "Microsoft Office"],
        ["custom", "Custom app registration…"],
      ], (v) => {
        if (v === "custom") {
          customClient.disabled = false;
          s.auth.clientId = customClient.value.trim();
        } else {
          customClient.disabled = true;
          s.auth.clientId = v;
        }
      }));
    row(signin, "Custom client ID", "Used when the option above is set to Custom", customClient);
    row(signin, "API resource", "Which Microsoft API to use — automatic follows the sign-in app",
      select(s.auth.resource || "", [
        ["", "Automatic (Microsoft Graph, or Outlook for first-party apps)"],
        ["graph", "Microsoft Graph"],
        ["outlook", "Outlook (legacy REST API)"],
      ], (v) => { s.auth.resource = v; }));

    // ---- Calendar ----
    const calendar = section("Calendar");
    row(calendar, "Opens in", "The view the calendar shows first (Month / Week can be switched any time in the toolbar)",
      select(s.calendar.defaultView, [["week", "Week"], ["month", "Month"]],
        (v) => { s.calendar.defaultView = v; }));

    // ---- Appearance ----
    const appearance = section("Appearance");
    row(appearance, "Theme", "Follow the system or force light/dark",
      select(s.appearance.theme, [["auto", "Automatic"], ["light", "Light"], ["dark", "Dark"]],
        (v) => { s.appearance.theme = v; }));
    row(appearance, "List width", "Full window width or a centered column",
      select(s.appearance.listWidth, [["full", "Full width"], ["comfortable", "Comfortable"]],
        (v) => { s.appearance.listWidth = v; }));
    row(appearance, "Window buttons", "Where minimize / maximize / close sit on message and compose windows",
      select(s.appearance.windowControls || "auto",
        [["auto", "Automatic (follow the operating system)"], ["left", "Left (macOS style)"], ["right", "Right (Windows/Linux style)"]],
        (v) => { s.appearance.windowControls = v; }));

    // ---- Mail ----
    const mail = section("Mail");
    row(mail, "Auto refresh", "How often the message list reloads",
      select(String(s.mail.refreshSeconds), [["15", "15 seconds"], ["30", "30 seconds"], ["60", "1 minute"], ["120", "2 minutes"], ["300", "5 minutes"]],
        (v) => { s.mail.refreshSeconds = parseInt(v, 10); }));
    row(mail, "Confirm before delete", null,
      toggle(s.mail.confirmDelete, (v) => { s.mail.confirmDelete = v; }));
    row(mail, "Serve from cache for", "Folders and message lists load instantly from disk for this long before asking Microsoft again",
      select(String(s.mail.cacheMinutes), [["0", "Always fetch fresh (no caching)"], ["1", "1 minute"], ["5", "5 minutes"], ["15", "15 minutes"], ["30", "30 minutes"], ["60", "1 hour"]],
        (v) => { s.mail.cacheMinutes = parseInt(v, 10); }));
    const signatureInput = el("textarea", "settings-signature");
    signatureInput.rows = 3;
    signatureInput.placeholder = "Kind regards,\nYour name";
    signatureInput.value = s.mail.signature || "";
    signatureInput.addEventListener("change", () => { s.mail.signature = signatureInput.value; saveSettings("Settings saved"); });
    row(mail, "Signature", "Appended to new messages (plain text or HTML)", signatureInput);
    row(mail, "Keep message copies", "Opened messages stay readable offline for this long",
      select(String(s.mail.offlineDays), [["0", "Don't keep copies"], ["7", "7 days"], ["30", "30 days"], ["90", "90 days"], ["365", "1 year"]],
        (v) => { s.mail.offlineDays = parseInt(v, 10); }));

    // ---- AI access (MCP) ----
    const ai = section("AI access (MCP)");
    row(ai, "Let AI agents read this mailbox", "Off by default. Agents connect to this app only (loopback) and must present the access token below.",
      toggle(s.mcp.enabled, (v) => { s.mcp.enabled = v; renderMCPBlock(); }));
    const mcpBox = el("div", "mcp-box");
    ai.appendChild(mcpBox);
    row(ai, "Allow changes", "Adds tools that can send mail, reply, mark read and move messages. Leave off for read-only access.",
      toggle(s.mcp.allowWrite, (v) => { s.mcp.allowWrite = v; renderMCPBlock(); }));
    row(ai, "Max results per call", "Upper bound for list tools (protects the agent's context window)",
      select(String(s.mcp.maxResults || 50), [["25", "25"], ["50", "50"], ["100", "100"], ["200", "200"]],
        (v) => { s.mcp.maxResults = parseInt(v, 10); }));

    function renderMCPBlock() {
      mcpBox.innerHTML = "";
      if (!s.mcp.enabled) {
        mcpBox.appendChild(el("div", "mcp-hint", "AI access is off — the /mcp endpoint refuses every request."));
        return;
      }
      const endpoint = location.origin + "/mcp";
      const token = s.mcp.token || "";
      const line = (label, value, copyValue) => {
        const rowEl = el("div", "mcp-line");
        rowEl.appendChild(el("span", "mcp-label", label));
        rowEl.appendChild(el("code", "mcp-value", value));
        if (copyValue) {
          const b = el("button", "btn small ghost", "Copy");
          b.type = "button";
          b.addEventListener("click", async () => {
            try { await navigator.clipboard.writeText(copyValue); toast("Copied"); }
            catch (e) { toast("Copy failed — select the text manually", true); }
          });
          rowEl.appendChild(b);
        }
        return rowEl;
      };
      mcpBox.appendChild(line("Endpoint", endpoint, endpoint));
      const tokenRow = line("Access token", token ? token : "(none)", token);
      const regen = el("button", "btn small ghost", "Regenerate");
      regen.type = "button";
      regen.addEventListener("click", async () => {
        if (!confirm("Regenerate the access token? Agents using the old token lose access immediately.")) return;
        try {
          const res = await api("/api/mcp/token", { method: "POST" });
          s.mcp.token = res.token || "";
          renderMCPBlock();
          toast("New token generated");
        } catch (e) { toast(e.message, true); }
      });
      tokenRow.appendChild(regen);
      mcpBox.appendChild(tokenRow);

      const snippet = (label, json) => {
        mcpBox.appendChild(el("div", "mcp-label", label));
        const pre = el("pre", "mcp-snippet", json);
        mcpBox.appendChild(pre);
        const b = el("button", "btn small ghost", "Copy config");
        b.type = "button";
        b.addEventListener("click", async () => {
          try { await navigator.clipboard.writeText(json); toast("Configuration copied"); }
          catch (e) { toast("Copy failed", true); }
        });
        mcpBox.appendChild(b);
      };
      snippet("Streamable HTTP (agents that connect to a URL)", JSON.stringify({
        mcpServers: {
          outlookgo: { type: "http", url: endpoint, headers: { Authorization: "Bearer " + (token || "<token>") } },
        },
      }, null, 2));
      snippet("stdio (agents that launch a command)", JSON.stringify({
        mcpServers: { outlookgo: { command: "outlookgo", args: ["mcp"] } },
      }, null, 2));

      const tools = ["list_accounts", "list_folders", "list_messages", "get_message", "list_events", "get_event"];
      if (s.mcp.allowWrite) tools.push("send_email", "reply_message", "mark_read", "move_message");
      mcpBox.appendChild(el("div", "mcp-hint", "Tools exposed: " + tools.join(", ")));
    }
    renderMCPBlock();

    // ---- Notifications ----
    const note = el("div", "settings-desktop-note");
    note.appendChild(icon("alert"));
    note.appendChild(el("span", null, "These options control the desktop app (outlookgo-desktop): popups near the tray icon and notification sounds."));
    body.appendChild(note);

    const notifications = section("Notifications");
    row(notifications, "Desktop notifications", "Show popups near the tray icon",
      toggle(s.notifications.desktop, (v) => { s.notifications.desktop = v; }));
    row(notifications, "New mail", "Notify when unread mail arrives",
      toggle(s.notifications.mail, (v) => { s.notifications.mail = v; }));
    row(notifications, "Show message preview", "Include sender and text in the popup",
      toggle(s.notifications.preview, (v) => { s.notifications.preview = v; }));
    row(notifications, "Calendar reminders", "Notify before events start",
      toggle(s.notifications.calendar, (v) => { s.notifications.calendar = v; }));
    row(notifications, "Remind me before", "Minutes before the event",
      select(String(s.notifications.calendarMinutes), [["5", "5 minutes"], ["10", "10 minutes"], ["15", "15 minutes"], ["30", "30 minutes"]],
        (v) => { s.notifications.calendarMinutes = parseInt(v, 10); }));
    row(notifications, "Play sound", "Play the notification sound",
      toggle(s.notifications.sound, (v) => { s.notifications.sound = v; }));
    row(notifications, "Sound file", "Custom audio file (empty = system sound)", (() => {
      const input = document.createElement("input");
      input.type = "text";
      input.placeholder = "/usr/share/sounds/…";
      input.value = s.notifications.soundFile || "";
      input.addEventListener("change", () => { s.notifications.soundFile = input.value.trim(); saveSettings("Settings saved"); });
      return input;
    })());
    row(notifications, "Check every", "How often new mail is checked",
      select(String(s.notifications.pollSeconds), [["10", "10 seconds"], ["30", "30 seconds"], ["60", "1 minute"], ["120", "2 minutes"], ["300", "5 minutes"]],
        (v) => { s.notifications.pollSeconds = parseInt(v, 10); }));

    // ---- Desktop app ----
    const desktop = section("Desktop app");
    row(desktop, "Tray icon", "Show the app in the system tray",
      toggle(s.desktop.trayIcon, (v) => { s.desktop.trayIcon = v; }));
    row(desktop, "Close button hides to tray", "Off: the X button quits the app. On: it keeps running in the tray (quit from the tray menu)",
      toggle(s.desktop.closeToTray, (v) => { s.desktop.closeToTray = v; }));
    row(desktop, "Start minimized", "Open without showing the window",
      toggle(s.desktop.startMinimized, (v) => { s.desktop.startMinimized = v; }));

    card.appendChild(body);
  });
}

let sessionToken = "";
let loginPollTimer = null;

// The native desktop shell embeds WebKitGTK; there window.open() cannot create
// browser windows, so sign-in pages are opened by the Go process instead.
// The desktop shell marks itself with ?shell=desktop (WebKitGTK's user agent
// does not reliably say WebKitGTK). The flag survives redirects via
// sessionStorage.
if (new URLSearchParams(location.search).get("shell") === "desktop") {
  try { sessionStorage.setItem("ogShell", "desktop"); } catch (e) {}
}
let shellFlag = "";
try { shellFlag = sessionStorage.getItem("ogShell") || ""; } catch (e) {}
const EMBEDDED = shellFlag === "desktop" || /WebKitGTK/i.test(navigator.userAgent);

/* ---------- utils ---------- */
function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
}

async function api(path, opts) {
  const options = Object.assign({}, opts);
  options.headers = Object.assign({ "X-Auth-Token": sessionToken }, options.headers || {});
  const res = await fetch(path, options);
  let data = null;
  try { data = await res.json(); } catch { /* empty body */ }
  if (!res.ok) {
    throw new Error((data && data.error) || `HTTP ${res.status}`);
  }
  return data;
}

function q(params) {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== "") u.set(k, v);
  }
  return u.toString();
}

let toastTimer = null;
function toast(msg, isError) {
  const t = $("toast");
  t.textContent = "";
  t.appendChild(icon(isError ? "alert" : "check"));
  t.appendChild(el("span", null, msg));
  t.className = "toast" + (isError ? " error" : "");
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, isError ? 5000 : 2500);
}

function startOfMonth(d) { return new Date(d.getFullYear(), d.getMonth(), 1); }
function addDays(d, n) { const x = new Date(d); x.setDate(x.getDate() + n); return x; }
function dayKey(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}
function fmtListTime(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  const now = new Date();
  if (dayKey(d) === dayKey(now)) return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  if (d.getFullYear() === now.getFullYear()) return d.toLocaleDateString([], { month: "short", day: "numeric" });
  return d.toLocaleDateString([], { year: "numeric", month: "short", day: "numeric" });
}
function fmtFull(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  return d.toLocaleString([], { weekday: "short", year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}
function fmtClock(iso) {
  const d = new Date(iso);
  if (isNaN(d)) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}
function fmtSize(n) {
  if (!n && n !== 0) return "";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}
function initials(name, email) {
  const src = (name || email || "?").trim();
  if (src.includes("@")) {
    return src.slice(0, 2).toUpperCase();
  }
  const parts = src.split(/\s+/);
  return ((parts[0][0] || "") + (parts[1] ? parts[1][0] : "")).toUpperCase();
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
function localInputValue(d) {
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/* ---------- overlay ---------- */
// restoreCardSize applies the saved sheet size (the user can drag the
// bottom-right corner; the size sticks between sessions).
function restoreCardSize(card) {
  let size = null;
  try { size = JSON.parse(localStorage.getItem("ogCardSize") || "null"); } catch (e) {}
  if (size && size.w > 300 && size.h > 260) {
    card.style.width = size.w + "px";
    card.style.height = size.h + "px";
  }
}

let cardSizeObserver = null;

function rememberCardSize(card) {
  if (cardSizeObserver) { cardSizeObserver.disconnect(); cardSizeObserver = null; }
  if (!window.ResizeObserver) return;
  cardSizeObserver = new ResizeObserver(() => {
    const w = card.offsetWidth, h = card.offsetHeight;
    if (w < 300 || h < 260) return;
    try { localStorage.setItem("ogCardSize", JSON.stringify({ w, h })); } catch (e) {}
  });
  cardSizeObserver.observe(card);
}

function openOverlay(render) {
  const card = $("overlay-card");
  card.innerHTML = "";
  render(card);
  restoreCardSize(card);
  rememberCardSize(card);
  $("overlay").hidden = false;
}
function closeOverlay() {
  $("overlay").hidden = true;
  const card = $("overlay-card");
  card.innerHTML = "";
  card.style.width = "";
  card.style.height = "";
  state.selectedMessage = null;
  state.compose = null;
}

/* ---------- accounts ---------- */
async function loadAccounts() {
  const data = await api("/api/accounts");
  state.accounts = data.accounts || [];
  const sel = $("account-select");
  sel.innerHTML = "";
  for (const a of state.accounts) {
    const o = el("option", null, `${a.name || a.email}`);
    o.value = a.email;
    sel.appendChild(o);
    if (a.default) o.selected = true;
  }
  const add = el("option", null, "＋ Add account…");
  add.value = "__add__";
  sel.appendChild(add);
  if (state.accounts.length) {
    const manage = el("option", null, "Manage accounts…");
    manage.value = "__manage__";
    sel.appendChild(manage);
  }
  const current = state.accounts.find((a) => a.email === sel.value) || state.accounts[0];
  state.account = current || null;
  const badge = $("account-protocol");
  if (current) {
    badge.hidden = false;
    badge.textContent = current.protocol === "graph" ? "Microsoft 365" : "IMAP/SMTP";
  } else {
    badge.hidden = true;
  }
}

/* ---------- login ---------- */
// applyLoginDefaults seeds the login form from the configured sign-in app.
function applyLoginDefaults() {
  const s = state.settings || DEFAULT_SETTINGS;
  const preset = s.auth.clientId;
  const isPreset = ["", "graph", "outlook", "office"].includes(preset);
  $("l-client").value = isPreset ? preset : "custom";
  $("l-clientid").value = isPreset ? "" : preset;
  $("l-client-custom-field").hidden = isPreset;
}

function showLogin() {
  applyLoginDefaults();
  $("l-app-panel").hidden = true;
  $("l-pkce-panel").hidden = true;
  $("l-device-panel").hidden = true;
  // Remember the account in use so "Back to mailbox" returns to it (adding an
  // account must never strand you on the sign-in screen).
  state.loginReturnAccount = state.account;
  $("l-back").hidden = state.accounts.length === 0;
  state.account = null;
  $("view-login").hidden = false;
  $("view-mail").hidden = true;
  $("view-calendar").hidden = true;
  $("compose-fab").hidden = true;
  document.querySelector(".view-switch")?.setAttribute("hidden", "");
  $("topbar-search").hidden = true;
  $("view-title").textContent = "Sign in";
  $("sync-status").textContent = "";
}

function hideLogin() {
  $("view-login").hidden = true;
  document.querySelector(".view-switch")?.removeAttribute("hidden");
  $("topbar-search").hidden = state.view !== "mail";
}

// backFromLogin returns to the mailbox after starting to add an account.
function backFromLogin() {
  stopLoginPoll();
  hideLogin();
  if (state.loginReturnAccount) {
    state.account = state.loginReturnAccount;
    state.loginReturnAccount = null;
    setView(state.view === "calendar" ? "calendar" : "mail");
    loadFolders(true).catch(() => {});
    loadMessages();
    return;
  }
  if (state.accounts.length) {
    afterLogin();
  }
}

function loginStatus(id, msg, cls) {
  const s = $(id);
  s.textContent = msg || "";
  s.className = "login-status" + (cls ? " " + cls : "");
}

function stopLoginPoll() {
  if (loginPollTimer) {
    clearInterval(loginPollTimer);
    loginPollTimer = null;
  }
  state.identitySwitched = false;
}

function pollLogin(sessionId, statusEl, panel, onDone) {
  stopLoginPoll();
  let failures = 0;
  let polls = 0;
  loginPollTimer = setInterval(async () => {
    polls++;
    try {
      const data = await api(`/api/auth/device/status?${q({ id: sessionId })}`);
      failures = 0;
      if (data.status === "complete") {
        stopLoginPoll();
        panel.hidden = true;
        loginStatus(statusEl, "Signed in!", "ok");
        toast("Signed in");
        if (onDone) onDone();
      } else if (data.status === "error") {
        stopLoginPoll();
        panel.hidden = true;
        const msg = data.error || "Sign-in failed";
        loginStatus(statusEl, msg + (isConsentError(msg) ? consentGuidance() : ""), "error");
      } else {
        // The identity rejected the browser callback (AADSTS50011): the server
        // switched the session to the device code flow mid-flight.
        if (data.flow === "device" && data.userCode && $("l-device-panel").hidden) {
          stopLoginPoll();
          toast("This sign-in app needs the code flow — code ready");
          continueWithDeviceCode(data);
          return;
        }
        if (data.switched && !state.identitySwitched) {
          state.identitySwitched = true;
          toast("Switched to the Outlook Mobile app (approved by your organization)");
          loginStatus(statusEl, "Waiting for sign-in… (using the Outlook Mobile app)");
        } else {
          loginStatus(statusEl, "Waiting for sign-in…");
          // If the tenant showed an approval page instead of redirecting back,
          // offer a one-click switch to the identity most tenants approve.
          if (!data.switched && polls >= 10 && !panel.querySelector(".switch-app")) {
            loginStatus(statusEl, "Still waiting. If Microsoft showed “Approval required”, switch apps and retry:", "error");
            const retry = el("button", "btn small primary switch-app");
            retry.appendChild(icon("external"));
            retry.appendChild(el("span", null, "Switch to Outlook Mobile app"));
            retry.addEventListener("click", () => {
              stopLoginPoll();
              panel.hidden = true;
              const picker = $("l-client");
              picker.value = "outlook";
              picker.dispatchEvent(new Event("change"));
              startPKCELogin();
            });
            panel.appendChild(retry);
          }
        }
      }
    } catch (e) {
      // Tolerate transient errors, but give up on repeated failures.
      if (++failures >= 5) {
        stopLoginPoll();
        loginStatus(statusEl, e.message, "error");
      }
    }
  }, 2000);
}

function loginFormValues() {
  const preset = $("l-client").value;
  const clientId = preset === "custom" ? $("l-clientid").value.trim() : preset;
  return {
    email: $("l-email").value.trim(),
    tenant: $("l-tenant").value,
    cloud: $("l-cloud").value.trim() || "public",
    clientId,
  };
}

// finishCapturedLogin hands an intercepted redirect to the backend and reacts
// to whatever comes back (completed, switched to a code, or an error).
async function finishCapturedLogin(url, sessionId) {
  try {
    const res = await api("/api/auth/capture", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url, sessionId: sessionId || "" }),
    });
    if (res.status === "complete") {
      toast("Signed in");
      await afterLogin();
      return;
    }
    if (res.flow === "device") {
      showDevicePanel(res);
      pollLogin(res.id || sessionId || "", "l-device-status", $("l-device-panel"), afterLogin);
      return;
    }
    if (res.error) toast(shortAuthError(res.error), true);
  } catch (e) {
    toast(e.message, true);
  }
}

// plainText returns a readable text version of a message body (used when the
// HTML frame cannot render).
function plainText(html, fallback) {
  if (fallback && fallback.trim()) return fallback;
  const div = document.createElement("div");
  div.innerHTML = html || "";
  const text = (div.textContent || "").replace(/\n{3,}/g, "\n\n").trim();
  return text || "(no content)";
}

// shortAuthError trims long AADSTS descriptions for toasts.
function shortAuthError(msg) {
  const m = (msg || "").match(/AADSTS\d+[^.]*/);
  return m ? m[0] : msg;
}

// isConsentError detects tenant admin-approval blocks (AADSTS65001 and friends).
function isConsentError(msg) {
  return /AADSTS65001|admin approval|consent_required|requires admin consent|approval required/i.test(msg || "");
}

// consentGuidance returns the actionable hint shown under sign-in failures.
function consentGuidance() {
  return " Your organization hasn't approved this sign-in app. Under Advanced, switch “Sign-in app” to “Outlook Mobile app” (most companies already approve it) and retry — or ask your IT admin to grant consent for this app.";
}

async function afterLogin() {
  hideLogin();
  await loadAccounts();
  if (!state.account) return;
  setView("mail");
  try {
    await loadFolders();
    await loadMessages();
  } catch (e) {
    toast(e.message, true);
  }
}

// showDevicePanel renders a device-code challenge (code + verification link).
function showDevicePanel(data) {
  $("l-app-panel").hidden = true;
  $("l-code").textContent = data.userCode || "————";
  const link = $("l-verify");
  link.href = data.verificationUriComplete || data.verificationUri || "#";
  link.textContent = data.verificationUri || "the sign-in page";
  $("l-device-panel").hidden = false;
  $("l-pkce-panel").hidden = true;
  loginStatus("l-device-status", "Waiting for sign-in…");
  return $("l-device-panel");
}

// continueWithDeviceCode polls a session that uses (or switched to) the
// device code flow.
function continueWithDeviceCode(data) {
  const panel = showDevicePanel(data);
  openSignInPage(null, data.verificationUriComplete || data.verificationUri, data.id);
  pollLogin(data.id, "l-device-status", panel, afterLogin);
}

async function startDeviceLogin() {
  const v = loginFormValues();
  if (!v.email) { toast("Enter your email address", true); return; }
  const win = EMBEDDED ? null : window.open("about:blank", "_blank");
  try {
    loginStatus("l-device-status", "Requesting a code…");
    $("l-device-panel").hidden = false;
    $("l-pkce-panel").hidden = true;
    const data = await api("/api/auth/device/start", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(v),
    });
    showDevicePanel(data);
    openSignInPage(win, data.verificationUriComplete || data.verificationUri, data.id);
    pollLogin(data.id, "l-device-status", $("l-device-panel"), afterLogin);
  } catch (e) {
    if (win) win.close();
    $("l-device-panel").hidden = true;
    toast(e.message, true);
  }
}

// startAppLogin replicates the Android app: the Microsoft sign-in page opens
// in this window and the app's own redirect (msauth://…) brings us back.
async function startAppLogin() {
  const v = loginFormValues();
  if (!v.email) { toast("Enter your email address", true); return; }
  try {
    $("l-app-panel").hidden = false;
    $("l-pkce-panel").hidden = true;
    $("l-device-panel").hidden = true;
    loginStatus("l-app-status", EMBEDDED ? "Opening the Microsoft sign-in page…" : "Waiting for sign-in…");
    const data = await api("/api/auth/app/start", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(v),
    });
    state.appLogin = true;
    if (EMBEDDED) {
      loginStatus("l-app-status", "Signing in inside the app window…");
      window.location = data.authUrl; // the shell intercepts the return
      return;
    }
    // Plain browser: the custom-scheme redirect cannot be captured, so offer
    // the sign-in page plus a paste-back box.
    $("l-app-paste").hidden = false;
    $("l-app-open").href = data.authUrl;
    $("l-app-open").textContent = "Open the Microsoft sign-in page";
    loginStatus("l-app-status", "Finish sign-in, then paste the msauth:// address below");
    window.open(data.authUrl, "_blank");
  } catch (e) {
    toast(e.message, true);
  }
}

// usesAppLogin picks the Android-style flow: embedded window + an identity
// whose redirect the app itself is registered for.
function usesAppLogin(v) {
  if (!EMBEDDED) return false;
  return v.clientId === "outlook" || v.clientId === "office" || !!v.clientId;
}

async function startPKCELogin() {
  const v = loginFormValues();
  if (!v.email) { toast("Enter your email address", true); return; }
  if (usesAppLogin(v)) { await startAppLogin(); return; }
  // Open the tab synchronously — after an await the browser would treat it as
  // a popup and block it.
  const win = EMBEDDED ? null : window.open("about:blank", "_blank");
  try {
    const data = await api("/api/auth/pkce/start", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(v),
    });
    // First-party app identities (Outlook/Office) have no loopback redirect:
    // the server answers with a device code instead.
    if (data.flow === "device" || (!data.authUrl && data.userCode)) {
      showDevicePanel(data);
      openSignInPage(win, data.verificationUriComplete || data.verificationUri, data.id);
      pollLogin(data.id, "l-device-status", $("l-device-panel"), afterLogin);
      return;
    }
    $("l-reopen").href = data.authUrl;
    $("l-pkce-panel").hidden = false;
    $("l-device-panel").hidden = true;
    $("l-app-panel").hidden = true;
    loginStatus("l-pkce-status", "Waiting for sign-in…");
    openSignInPage(win, data.authUrl, data.id);
    pollLogin(data.id, "l-pkce-status", $("l-pkce-panel"), afterLogin);
  } catch (e) {
    if (win) win.close();
    toast(e.message, true);
  }
}

// openSignInPage navigates the pre-opened tab, or asks the server to launch
// the system browser (embedded window, or popup blocked).
function openSignInPage(win, url, sessionId) {
  if (win && !win.closed) {
    win.location = url;
    return;
  }
  api("/api/auth/open", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ id: sessionId }),
  }).catch((e) => toast("Could not open the browser: " + e.message, true));
}

async function submitIMAPLogin() {
  const payload = {
    email: $("li-email").value.trim(),
    imapHost: $("li-imap-host").value.trim(),
    imapPort: parseInt($("li-imap-port").value, 10) || 993,
    smtpHost: $("li-smtp-host").value.trim(),
    smtpPort: parseInt($("li-smtp-port").value, 10) || 465,
    username: $("li-username").value.trim(),
    password: $("li-password").value,
    starttls: $("li-tls").value === "starttls",
    implicitTls: $("li-tls").value === "implicit",
  };
  if (!payload.email || !payload.password || !payload.imapHost) {
    loginStatus("li-status", "Email, host and password are required", "error");
    return;
  }
  const btn = $("li-submit");
  btn.disabled = true;
  loginStatus("li-status", "Connecting…");
  try {
    await api("/api/auth/imap", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    $("li-password").value = "";
    loginStatus("li-status", "Signed in!", "ok");
    await afterLogin();
  } catch (e) {
    loginStatus("li-status", e.message + (isConsentError(e.message) ? consentGuidance() : ""), "error");
  } finally {
    btn.disabled = false;
  }
}

async function loadProviders() {
  try {
    const data = await api("/api/auth/providers");
    const sel = $("li-provider");
    for (const [key, p] of Object.entries(data.providers || {})) {
      const o = el("option", null, p.Name || key);
      o.value = key;
      sel.appendChild(o);
    }
    sel.addEventListener("change", () => {
      const p = (data.providers || {})[sel.value];
      if (!p) return;
      $("li-imap-host").value = p.IMAPHost || "";
      $("li-imap-port").value = p.IMAPPort || 993;
      $("li-smtp-host").value = p.SMTPHost || "";
      $("li-smtp-port").value = p.SMTPPort || 465;
      $("li-tls").value = (p.IMAPPort === 143) ? "starttls" : "implicit";
    });
  } catch {
    /* presets are optional */
  }
}

function openManageAccounts() {
  openOverlay((card) => {
    const head = el("div", "sheet-head");
    head.appendChild(el("div", "sheet-title", "Accounts"));
    addWindowControls(head, card, {});
    card.appendChild(head);
    const body = el("div", "sheet-body");

    for (const a of state.accounts) {
      const row = el("div", "manage-row");
      row.appendChild(avatar(a.name, a.email));
      const main = el("div", "manage-main");
      main.appendChild(el("div", "manage-name", a.name || a.email));
      main.appendChild(el("div", "manage-email",
        `${a.email} · ${a.protocol === "graph" ? "Microsoft 365" : "IMAP"}${a.default ? " · default" : ""}${a.signedIn ? "" : " · signed out"}`));
      row.appendChild(main);

      if (!a.default) {
        const star = el("button", "btn small ghost");
        star.appendChild(icon("check"));
        star.appendChild(el("span", null, "Default"));
        star.addEventListener("click", async () => {
          try {
            await api("/api/auth/default", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ email: a.email }),
            });
            toast("Default account updated");
            closeOverlay();
            await loadAccounts();
          } catch (e) { toast(e.message, true); }
        });
        row.appendChild(star);
      }
      const out = el("button", "btn small danger");
      out.appendChild(icon("logout"));
      out.appendChild(el("span", null, "Sign out"));
      out.addEventListener("click", async () => {
        if (!confirm(`Sign out and remove ${a.email}?`)) return;
        try {
          await api("/api/auth/logout", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ email: a.email }),
          });
          toast("Signed out");
          closeOverlay();
          await loadAccounts();
          if (!state.accounts.length) {
            showLogin();
          } else {
            await loadFolders();
            await loadMessages();
          }
        } catch (e) { toast(e.message, true); }
      });
      row.appendChild(out);
      body.appendChild(row);
    }

    const add = el("button", "btn primary");
    add.appendChild(icon("plus"));
    add.appendChild(el("span", null, "Add account"));
    add.addEventListener("click", () => {
      closeOverlay();
      showLogin();
    });
    body.appendChild(add);
    card.appendChild(body);
  });
}

/* ---------- mail ---------- */
async function loadFolders(force) {
  const data = await api(`/api/mail/folders?${q({ account: state.account.email, refresh: force ? 1 : "" })}`);
  state.folders = data.folders || [];
  if (!state.folders.some((f) => f.id === state.folder)) {
    const inbox = state.folders.find((f) => folderKey(f) === "inbox");
    state.folder = inbox ? inbox.id : (state.folders[0] ? state.folders[0].id : "inbox");
  }
  renderChips();
}

function renderChips() {
  const wrap = $("folder-chips");
  wrap.innerHTML = "";
  for (const f of visibleFolders()) {
    const key = folderKey(f);
    const c = el("button", "chip" + (f.id === state.folder ? " active" : ""));
    c.title = f.name;
    if (folderIcons[key]) c.appendChild(icon(folderIcons[key]));
    c.appendChild(el("span", null, f.name));
    if (f.unreadCount > 0) c.appendChild(el("span", "count", String(f.unreadCount)));
    c.setAttribute("aria-pressed", f.id === state.folder ? "true" : "false");
    c.addEventListener("click", () => {
      state.folder = f.id;
      state.search = "";
      $("search-input").value = "";
      closeDayPopover();
      renderChips();
      loadMessages();
    });
    wrap.appendChild(c);
  }
}

async function loadMessages(force) {
  $("mail-loading").hidden = false;
  $("mail-empty").hidden = true;
  state.loadingMore = false;
  try {
    const data = await api(`/api/mail/messages?${q({
      account: state.account.email,
      folder: state.folder,
      unread: state.unreadOnly ? 1 : "",
      search: state.search,
      top: 60,
      refresh: force ? 1 : "",
    })}`);
    state.messages = data.messages || [];
    state.nextCursor = data.next || "";
    renderMessages();
  } catch (e) {
    toast(e.message, true);
    state.messages = [];
    state.nextCursor = "";
    renderMessages();
  } finally {
    $("mail-loading").hidden = true;
  }
}

// loadMore appends the next page when the list is scrolled to the end.
async function loadMore() {
  if (!state.nextCursor || state.loadingMore) return;
  state.loadingMore = true;
  setLoadingMore(true);
  try {
    const data = await api(`/api/mail/messages?${q({
      account: state.account.email,
      folder: state.folder,
      unread: state.unreadOnly ? 1 : "",
      top: 60,
      cursor: state.nextCursor,
    })}`);
    const more = data.messages || [];
    state.nextCursor = data.next || "";
    if (more.length) {
      state.messages = state.messages.concat(more);
      renderMessages(true);
    }
  } catch (e) {
    toast(e.message, true);
  } finally {
    state.loadingMore = false;
    updateListMore();
  }
}

// setLoadingMore shows a floating pill while the next page is loading; the
// list loads automatically near the end, so no row is reserved.
function setLoadingMore(on) {
  const pill = $("list-loading");
  if (pill) pill.hidden = !on;
}

function updateListMore() {
  setLoadingMore(!!state.loadingMore);
}

function renderMessages(append) {
  const list = $("message-list");
  if (!append) list.innerHTML = "";
  if (!state.messages.length) {
    $("mail-empty").hidden = false;
    return;
  }
  $("mail-empty").hidden = true;
  const start = append ? list.childElementCount : 0;
  for (const m of state.messages.slice(start)) {
    const row = el("div", "row" + (m.read ? "" : " unread"));
    row.setAttribute("role", "listitem");
    row.appendChild(avatar(m.fromName, m.from));
    const main = el("div", "row-main");
    const top = el("div", "row-top");
    top.appendChild(el("div", "row-sender", m.fromName || m.from || "(unknown)"));
    top.appendChild(el("div", "row-time", fmtListTime(m.date)));
    main.appendChild(top);
    main.appendChild(el("div", "row-subject", m.subject || "(no subject)"));
    if (m.preview) main.appendChild(el("div", "row-preview", m.preview));
    const meta = el("div", "row-meta");
    if (m.hasAttachments) meta.appendChild(icon("paperclip", "clip"));
    main.appendChild(meta);
    row.appendChild(main);
    row.tabIndex = 0;
    row.setAttribute("role", "button");
    row.setAttribute("aria-label", `${m.fromName || m.from || "unknown"} — ${m.subject || "no subject"}`);
    row.addEventListener("click", () => openMessage(m.id));
    row.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        openMessage(m.id);
      }
    });
    list.appendChild(row);
  }
  updateListMore();
}

async function openMessage(id) {
  openOverlay((card) => {
    const head = el("div", "sheet-head");
    head.appendChild(iconBtn("back", "Back")).addEventListener("click", closeOverlay);
    head.appendChild(el("div", "sheet-title", "Message"));
    card.appendChild(head);
    const body = el("div", "sheet-body");
    body.appendChild(el("div", "loading")).appendChild(el("div", "spinner"));
    card.appendChild(body);
  });
  try {
    const d = await api(`/api/mail/message?${q({
      account: state.account.email, folder: state.folder, id,
    })}`);
    state.selectedMessage = d;
    renderMessageSheet(d);
  } catch (e) {
    toast(e.message, true);
    closeOverlay();
  }
}

function renderMessageSheet(d) {
  openOverlay((card) => {
    const head = el("div", "sheet-head");
    const back = iconBtn("back", "Back");
    back.addEventListener("click", closeOverlay);
    head.appendChild(back);
    head.appendChild(el("div", "sheet-title", d.subject || "(no subject)"));
    addWindowControls(head, card, {});
    card.appendChild(head);

    // Action bar: grouped, roomy targets, thin dividers between groups.
    const bar = el("div", "sheet-actionbar");
    const act = (name, title, fn, cls) => {
      const b = iconBtn(name, title, cls);
      b.addEventListener("click", fn);
      bar.appendChild(b);
      return b;
    };
    act("reply", "Reply", () => openCompose("reply", d, false));
    act("reply-all", "Reply all", () => openCompose("reply", d, true));
    act("forward", "Forward", () => openCompose("forward", d, false));
    bar.appendChild(el("div", "divider"));
    act(d.read ? "mail-open" : "mail-unread", d.read ? "Mark as unread" : "Mark as read", async () => {
      await doAction(d.read ? "unread" : "read", [d.id]);
      closeOverlay();
    });
    act("folder", "Move to folder", () => openMovePicker([d.id]));
    bar.appendChild(el("div", "divider"));
    act("archive", "Archive", async () => { await doAction("archive", [d.id]); closeOverlay(); });
    act("trash", "Delete", async () => {
      const confirmDelete = (state.settings || DEFAULT_SETTINGS).mail.confirmDelete;
      if (confirmDelete && !confirm("Move this message to Deleted Items?")) return;
      await doAction("delete", [d.id]);
      closeOverlay();
    }, "danger");
    bar.appendChild(el("div", "spacer"));
    if (d.webLink) {
      const open = iconBtn("external", "Open in Outlook");
      open.addEventListener("click", () => window.open(d.webLink, "_blank", "noopener"));
      bar.appendChild(open);
    }
    card.appendChild(bar);

    const body = el("div", "sheet-body msg-body");
    const meta = el("div", "msg-meta");
    meta.appendChild(avatar(null, d.from));
    const mm = el("div", "msg-meta-main");
    mm.appendChild(el("div", "msg-from", d.from || "(unknown sender)"));
    const addr = el("div", "msg-addr");
    const toLine = el("div");
    toLine.appendChild(el("span", "label", "To "));
    toLine.appendChild(document.createTextNode(d.to || "-"));
    addr.appendChild(toLine);
    if (d.cc) {
      const ccLine = el("div");
      ccLine.appendChild(el("span", "label", "Cc "));
      ccLine.appendChild(document.createTextNode(d.cc));
      addr.appendChild(ccLine);
    }
    mm.appendChild(addr);
    meta.appendChild(mm);
    meta.appendChild(el("div", "msg-date", fmtFull(d.date)));
    body.appendChild(meta);
    body.appendChild(el("h2", "msg-subject", d.subject || "(no subject)"));

    if (d.html) {
      // Rendered from a blob URL inside a fully sandboxed frame: WebKitGTK does
      // not reliably render srcdoc frames, so blob: is used (see the CSP).
      const frame = el("iframe", "msg-body-html");
      frame.setAttribute("sandbox", "");
      frame.setAttribute("referrerpolicy", "no-referrer");
      const doc = `<!doctype html><html><head><meta charset="utf-8">` +
        `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data: cid:; style-src 'unsafe-inline' 'self'">` +
        `<style>body{font:14px/1.5 -apple-system,'Segoe UI',Roboto,sans-serif;margin:0;color:#1a1d21;word-wrap:break-word}` +
        `img{max-width:100%;height:auto}table{max-width:100%}a{color:#0F6CBD}</style></head><body>${d.html}</body></html>`;
      const url = URL.createObjectURL(new Blob([doc], { type: "text/html" }));
      frame.src = url;
      let rendered = false;
      frame.addEventListener("load", () => { rendered = true; });
      body.appendChild(frame);
      // If the engine refuses to render the frame, show the plain-text version
      // instead of an empty white pane.
      setTimeout(() => {
        if (rendered) return;
        URL.revokeObjectURL(url);
        frame.remove();
        body.appendChild(el("div", "msg-body-text", plainText(d.html, d.text)));
      }, 1500);
    } else {
      body.appendChild(el("div", "msg-body-text", d.text || "(no content)"));
    }

    if (d.attachments && d.attachments.length) {
      const att = el("div", "msg-attachments");
      const h = el("h4");
      h.appendChild(icon("paperclip"));
      h.appendChild(document.createTextNode(`Attachments (${d.attachments.length})`));
      att.appendChild(h);
      for (const a of d.attachments) {
        const link = el("a", "attach-item");
        link.href = `/api/mail/attachment?${q({
          account: state.account.email, folder: state.folder, id: d.id, attId: a.id, name: a.name,
        })}`;
        link.appendChild(icon("paperclip"));
        link.appendChild(el("span", "attach-name", a.name || "attachment"));
        link.appendChild(el("span", "attach-size", fmtSize(a.size)));
        link.appendChild(icon("download", "dl"));
        att.appendChild(link);
      }
      body.appendChild(att);
    }
    card.appendChild(body);
  });
}

function openMovePicker(ids) {
  openOverlay((card) => {
    const head = el("div", "sheet-head");
    head.appendChild(el("div", "sheet-title", "Move to folder"));
    addWindowControls(head, card, {});
    card.appendChild(head);
    const body = el("div", "sheet-body");
    for (const f of state.folders) {
      const item = el("div", "attach-item");
      item.appendChild(icon("folder"));
      item.appendChild(el("span", null, f.name));
      item.style.cursor = "pointer";
      item.addEventListener("click", async () => {
        await doAction("move", ids, f.id);
        closeOverlay();
      });
      body.appendChild(item);
    }
    card.appendChild(body);
  });
}

async function doAction(action, ids, dest) {
  try {
    await api("/api/mail/action", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ account: state.account.email, folder: state.folder, ids, action, dest: dest || "" }),
    });
    toast(action === "delete" ? "Deleted" : action === "archive" ? "Archived" : "Done");
    await loadMessages();
    loadFolders().catch(() => {});
  } catch (e) {
    toast(e.message, true);
  }
}

/* ---------- compose ---------- */
// ---- sheet window buttons -------------------------------------------------
// Sheets get native-looking window controls. Their side follows the OS
// convention (macOS: left, Windows/Linux: right) unless the user picks a side
// in Settings → Appearance.

function windowControlsSide() {
  const s = state.settings || DEFAULT_SETTINGS;
  const pref = (s.appearance && s.appearance.windowControls) || "auto";
  if (pref === "left" || pref === "right") return pref;
  return state.platform === "darwin" ? "left" : "right";
}

// addWindowControls renders minimize/maximize/close into a sheet header. The
// side is applied through CSS order, so call order does not matter.
function addWindowControls(head, card, opts) {
  opts = opts || {};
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

  const close = button("close", "Close", "✕", () => (opts.onClose || closeOverlay)());
  const min = button("min", "Minimize", "—", () => {
    card.classList.toggle("sheet-minimized");
    const off = card.classList.contains("sheet-minimized");
    min.title = off ? "Restore" : "Minimize";
    min.setAttribute("aria-label", min.title);
  });
  const max = button("max", "Maximize", "▢", () => {
    card.classList.toggle("sheet-max");
    const on = card.classList.contains("sheet-max");
    max.title = on ? "Restore" : "Maximize";
    max.setAttribute("aria-label", max.title);
  });

  for (const b of (mac ? [close, min, max] : [min, max, close])) wrap.appendChild(b);
  head.appendChild(wrap);
  // Clicking the (collapsed) title bar restores the window, like a taskbar.
  head.addEventListener("click", (e) => {
    if (e.target.closest(".win-btn") || e.target.closest(".icon-btn")) return;
    if (card.classList.contains("sheet-minimized")) {
      card.classList.remove("sheet-minimized");
      min.title = "Minimize";
      min.setAttribute("aria-label", "Minimize");
    }
  });
  return wrap;
}

// attachSuggestions adds an address autocomplete dropdown to a recipient
// input (people taken from the user's own mailbox).
function attachSuggestions(input) {
  const wrap = el("div", "suggest");
  wrap.hidden = true;
  const holder = input.parentElement;
  holder.classList.add("has-suggest");
  holder.appendChild(wrap);

  let items = [];
  let idx = -1;
  let timer = null;

  const close = () => { wrap.hidden = true; idx = -1; };
  const highlight = () => {
    Array.from(wrap.children).forEach((c, i) => c.classList.toggle("active", i === idx));
  };
  const pick = (it) => {
    const parts = input.value.split(",");
    parts[parts.length - 1] = " " + it.address;
    input.value = parts.join(",").trimStart() + ", ";
    close();
    input.focus();
  };

  input.addEventListener("input", () => {
    clearTimeout(timer);
    const token = input.value.split(",").pop().trim();
    if (token.length < 2) { close(); return; }
    timer = setTimeout(async () => {
      try {
        const res = await api(`/api/contacts/suggest?${q({ account: state.account.email, q: token })}`);
        items = res.suggestions || [];
        if (!items.length) { close(); return; }
        wrap.innerHTML = "";
        items.forEach((it, i) => {
          const row = el("button", "suggest-item");
          row.type = "button";
          row.appendChild(avatar(it.name || it.address, it.address));
          const main = el("div", "suggest-main");
          main.appendChild(el("div", "suggest-name", it.name || it.address));
          if (it.name) main.appendChild(el("div", "suggest-addr", it.address));
          row.appendChild(main);
          row.addEventListener("mousedown", (e) => { e.preventDefault(); idx = i; pick(it); });
          wrap.appendChild(row);
        });
        idx = -1;
        wrap.hidden = false;
      } catch (e) {
        close();
      }
    }, 160);
  });

  input.addEventListener("keydown", (e) => {
    if (wrap.hidden) return;
    if (e.key === "ArrowDown") { idx = Math.min(idx + 1, items.length - 1); highlight(); e.preventDefault(); }
    else if (e.key === "ArrowUp") { idx = Math.max(idx - 1, 0); highlight(); e.preventDefault(); }
    else if (e.key === "Enter" || e.key === "Tab") {
      if (idx >= 0 && items[idx]) { pick(items[idx]); e.preventDefault(); }
    } else if (e.key === "Escape") { close(); }
  });
  input.addEventListener("blur", () => setTimeout(close, 150));
}

function openCompose(mode, msg, all) {
  const isForward = mode === "forward";
  const settings = state.settings || DEFAULT_SETTINGS;
  const draft = {
    mode,
    to: isForward ? "" : (msg ? (all ? [msg.from, msg.to, msg.cc].filter(Boolean).join(", ") : msg.from || "") : ""),
    cc: "",
    bcc: "",
    subject: msg ? (mode === "reply" ? (/^re:/i.test(msg.subject || "") ? msg.subject : "Re: " + (msg.subject || "")) : (/^fwd:/i.test(msg.subject || "") ? msg.subject : "Fwd: " + (msg.subject || ""))) : "",
    body: "",
    html: false,
    source: msg || null,
  };

  openOverlay((card) => {
    card.classList.add("sheet-compose");
    const head = el("div", "sheet-head");
    addWindowControls(head, card, {});
    head.appendChild(el("div", "sheet-title",
      mode === "reply" ? "Reply" : mode === "forward" ? "Forward" : "New message"));
    card.appendChild(head);

    const body = el("div", "sheet-body compose");
    const attachments = [];

    // ---------- recipients ----------
    const fields = el("div", "compose-fields");
    const fieldRow = (label, input, extra) => {
      const row = el("div", "compose-field");
      row.appendChild(el("label", null, label));
      row.appendChild(input);
      if (extra) row.appendChild(extra);
      fields.appendChild(row);
      return row;
    };

    const to = el("input");
    to.type = "text";
    to.value = draft.to;
    to.placeholder = "Start typing a name or address…";
    const ccToggle = el("button", "compose-cc-toggle", "Cc/Bcc");
    ccToggle.type = "button";
    fieldRow("To", to, ccToggle);

    const cc = el("input");
    cc.type = "text";
    cc.placeholder = "name@example.com";
    const ccRow = fieldRow("Cc", cc);
    const bcc = el("input");
    bcc.type = "text";
    bcc.placeholder = "name@example.com";
    const bccRow = fieldRow("Bcc", bcc);
    ccRow.hidden = true;
    bccRow.hidden = true;
    ccToggle.addEventListener("click", () => {
      const show = ccRow.hidden;
      ccRow.hidden = !show;
      bccRow.hidden = !show;
      ccToggle.classList.toggle("active", show);
      if (show) cc.focus();
    });

    const subject = el("input");
    subject.type = "text";
    subject.value = draft.subject;
    subject.placeholder = "Subject";
    fieldRow("Subject", subject);
    body.appendChild(fields);

    // ---------- toolbar ----------
    const toolbar = el("div", "compose-toolbar");

    // Letter-style labels read better than glyphs in a text editor.
    const toolbarTools = [
      ["bold", "B", "Bold (Ctrl+B)", "fmt-bold"],
      ["italic", "I", "Italic (Ctrl+I)", "fmt-italic"],
      ["underline", "U", "Underline (Ctrl+U)", "fmt-underline"],
      ["strikeThrough", "S", "Strikethrough", "fmt-strike"],
      ["insertUnorderedList", "•", "Bulleted list", "fmt-list"],
      ["insertOrderedList", "1.", "Numbered list", "fmt-number"],
      ["formatBlock:blockquote", "❝", "Quote", "fmt-quote"],
      ["formatBlock:pre", "</>", "Code block", "fmt-code"],
    ];

    const toolButtons = [];
    const addTool = (cmd, label, title, cls) => {
      const b = el("button", "compose-tool " + cls);
      b.type = "button";
      b.title = title;
      b.dataset.cmd = cmd;
      b.appendChild(el("span", "compose-tool-label", label));
      b.addEventListener("mousedown", (e) => e.preventDefault());
      b.addEventListener("click", () => {
        execEditor(cmd, editor);
        syncToolState();
      });
      toolbar.appendChild(b);
      toolButtons.push(b);
      return b;
    };
    toolbarTools.forEach(([cmd, label, title, cls]) => addTool(cmd, label, title, cls));

    const divider = el("div", "compose-tool-divider");
    toolbar.appendChild(divider);

    const linkBtn = el("button", "compose-tool");
    linkBtn.type = "button";
    linkBtn.title = "Insert link";
    linkBtn.appendChild(icon("link"));
    linkBtn.addEventListener("mousedown", (e) => e.preventDefault());
    linkBtn.addEventListener("click", () => {
      const url = prompt("Link address", "https://");
      if (!url) return;
      execEditor("createLink", editor, url);
    });
    toolbar.appendChild(linkBtn);

    // insert image (inline attachment, referenced as cid:)
    const imageBtn = el("button", "compose-tool");
    imageBtn.type = "button";
    imageBtn.title = "Insert image";
    imageBtn.appendChild(icon("image"));
    imageBtn.addEventListener("mousedown", (e) => e.preventDefault());
    imageBtn.addEventListener("click", () => pickFiles(true));
    toolbar.appendChild(imageBtn);

    // HTML source (advanced)
    const sourceBtn = el("button", "compose-tool");
    sourceBtn.type = "button";
    sourceBtn.title = "Edit HTML source";
    sourceBtn.appendChild(icon("code"));
    sourceBtn.addEventListener("click", () => toggleSource());
    toolbar.appendChild(sourceBtn);

    const clearBtn = el("button", "compose-tool");
    clearBtn.type = "button";
    clearBtn.title = "Clear formatting";
    clearBtn.appendChild(icon("eraser"));
    clearBtn.addEventListener("mousedown", (e) => e.preventDefault());
    clearBtn.addEventListener("click", () => {
      execEditor("removeFormat", editor);
      execEditor("formatBlock", editor, "div");
    });
    toolbar.appendChild(clearBtn);

    const spacer = el("div", "compose-tool-spacer");
    toolbar.appendChild(spacer);

    const attachBtn = el("button", "btn small ghost");
    attachBtn.type = "button";
    attachBtn.appendChild(icon("paperclip"));
    attachBtn.appendChild(el("span", null, "Attach"));
    attachBtn.addEventListener("click", () => pickFiles(false));
    toolbar.appendChild(attachBtn);
    body.appendChild(toolbar);

    // ---------- editor ----------
    const editorWrap = el("div", "compose-editor-wrap");
    const editor = el("div", "compose-editor");
    editor.setAttribute("contenteditable", "true");
    editor.setAttribute("role", "textbox");
    editor.setAttribute("aria-multiline", "true");
    editor.dataset.placeholder = "Write your message…";
    editorWrap.appendChild(editor);

    const source = document.createElement("textarea");
    source.className = "compose-source";
    source.hidden = true;
    editorWrap.appendChild(source);
    body.appendChild(editorWrap);

    const attachRow = el("div", "compose-attachments");
    body.appendChild(attachRow);

    // ---------- footer ----------
    const foot = el("div", "compose-foot");
    const hint = el("span", "compose-hint", "Ctrl+Enter to send");
    foot.appendChild(hint);
    const cancel = el("button", "btn ghost", "Discard");
    cancel.type = "button";
    const send = el("button", "btn primary");
    send.appendChild(icon("send"));
    send.appendChild(el("span", null, "Send"));
    foot.appendChild(cancel);
    foot.appendChild(send);
    body.appendChild(foot);
    card.appendChild(body);

    // ---------- behaviour ----------
    const filePicker = document.createElement("input");
    filePicker.type = "file";
    filePicker.multiple = true;
    filePicker.hidden = true;
    body.appendChild(filePicker);
    let imagePick = false;
    filePicker.addEventListener("change", async () => {
      const files = Array.from(filePicker.files || []);
      filePicker.value = "";
      await addFiles(files, imagePick);
    });
    function pickFiles(inline) {
      imagePick = !!inline;
      filePicker.accept = inline ? "image/*" : "";
      filePicker.click();
    }

    async function addFiles(files, inline) {
      for (const file of files) {
        if (file.size > 20 * 1024 * 1024) {
          toast(`${file.name} is larger than 20 MB`, true);
          continue;
        }
        const data = await fileToBase64(file);
        const att = {
          id: `a${attachments.length}-${Date.now()}`,
          name: file.name || (inline ? "image.png" : "attachment"),
          contentType: file.type || "application/octet-stream",
          size: file.size,
          dataBase64: data,
          inline: !!inline,
          contentId: inline ? `img${attachments.length}${Date.now().toString(36)}` : "",
        };
        attachments.push(att);
        if (inline) {
          execEditor("insertHTML", editor,
            `<img src="data:${att.contentType};base64,${att.dataBase64}" data-cid="cid:${att.contentId}" alt="${esc(att.name)}" style="max-width:100%">`);
        }
        renderAttachments();
      }
    }

    function renderAttachments() {
      attachRow.innerHTML = "";
      attachRow.hidden = attachments.length === 0;
      for (const att of attachments) {
        const chip = el("div", "attach-chip" + (att.inline ? " inline" : ""));
        chip.appendChild(icon(att.inline ? "image" : "paperclip"));
        chip.appendChild(el("span", "attach-chip-name", att.name));
        chip.appendChild(el("span", "attach-chip-size", fmtSize(att.size)));
        const rm = el("button", "attach-chip-remove", "✕");
        rm.type = "button";
        rm.title = "Remove";
        rm.addEventListener("click", () => {
          const idx = attachments.indexOf(att);
          if (idx >= 0) attachments.splice(idx, 1);
          if (att.inline) editor.querySelectorAll(`img[data-cid="cid:${att.contentId}"]`).forEach((n) => n.remove());
          renderAttachments();
        });
        chip.appendChild(rm);
        attachRow.appendChild(chip);
      }
    }

    // drag & drop + paste images
    ["dragover", "drop"].forEach((type) => editor.addEventListener(type, async (e) => {
      e.preventDefault();
      if (type !== "drop") return;
      await addFiles(Array.from(e.dataTransfer?.files || []), false);
    }));
    editor.addEventListener("paste", async (e) => {
      const items = Array.from(e.clipboardData?.items || []);
      const images = items.filter((i) => i.type.startsWith("image/"));
      if (!images.length) return;
      e.preventDefault();
      await addFiles(images.map((i) => i.getAsFile()).filter(Boolean), true);
    });

    // signature for new messages
    if (mode === "new" && settings.mail.signature && settings.mail.signature.trim()) {
      const sig = esc(settings.mail.signature).replace(/\n/g, "<br>");
      editor.innerHTML = `<div><br></div><div class="og-signature">${sig}</div>`;
    }

    // draft autosave (new messages only)
    const draftKey = `ogDraft:${state.account ? state.account.email : ""}`;
    if (mode === "new") {
      const saved = loadDraft(draftKey);
      if (saved && (saved.subject || saved.body) && !editor.textContent.trim()) {
        to.value = saved.to || to.value;
        cc.value = saved.cc || "";
        bcc.value = saved.bcc || "";
        subject.value = saved.subject || "";
        editor.innerHTML = saved.body || "";
        if (saved.attachments && saved.attachments.length) {
          saved.attachments.forEach((att) => attachments.push(att));
          renderAttachments();
        }
        toast("Restored your unsent draft");
      }
      const saveDraft = debounce(() => {
        const payload = {
          to: to.value, cc: cc.value, bcc: bcc.value, subject: subject.value,
          body: editor.innerHTML,
          attachments: attachments.filter((a) => a.size < 2 * 1024 * 1024),
        };
        try {
          if (subject.value || editor.textContent.trim()) localStorage.setItem(draftKey, JSON.stringify(payload));
          else localStorage.removeItem(draftKey);
        } catch (e) { /* quota — drafts are best effort */ }
      }, 800);
      editor.addEventListener("input", saveDraft);
      subject.addEventListener("input", saveDraft);
    }

    function toggleSource() {
      if (source.hidden) {
        source.value = prettifyHTML(editor.innerHTML);
        source.hidden = false;
        editor.hidden = true;
        sourceBtn.classList.add("active");
        source.focus();
      } else {
        editor.innerHTML = source.value;
        source.hidden = true;
        editor.hidden = false;
        sourceBtn.classList.remove("active");
      }
    }

    function syncToolState() {
      toolButtons.forEach((b) => {
        const cmd = b.dataset.cmd;
        if (!cmd) return;
        try {
          b.classList.toggle("active", document.queryCommandState(cmd.replace(/^formatBlock:.*/, "formatBlock")));
        } catch (e) { /* unsupported */ }
      });
    }

    async function sendMessage() {
      const toList = splitAddresses(to.value);
      if (!toList.length) {
        toast("Add at least one recipient", true);
        to.focus();
        return;
      }
      if (source.hidden === false) {
        editor.innerHTML = source.value;
        source.hidden = true;
        editor.hidden = false;
      }
      const html = prepareBodyHTML(editor);
      const text = editor.innerText || "";
      send.disabled = true;
      try {
        if (mode === "reply" && draft.source) {
          await api("/api/mail/reply", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              account: state.account.email, folder: state.folder, id: draft.source.id,
              all: !!all, body: text,
            }),
          });
        } else if (mode === "forward" && draft.source) {
          await api("/api/mail/forward", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              account: state.account.email, folder: state.folder, id: draft.source.id,
              to: toList, body: text,
            }),
          });
        } else {
          await api("/api/mail/send", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              account: state.account.email,
              to: toList, cc: splitAddresses(cc.value), bcc: splitAddresses(bcc.value),
              subject: subject.value, body: html, html: true,
              attachments: serializeAttachments(attachments),
            }),
          });
        }
        try { localStorage.removeItem(draftKey); } catch (e) {}
        toast("Message sent");
        closeOverlay();
        reloadFolders(false, false);
        loadMessages();
      } catch (e) {
        toast(e.message, true);
        send.disabled = false;
      }
    }

    function closeWithConfirm() {
      const dirty = (subject.value || editor.textContent.trim()) && mode !== "reply" && mode !== "forward";
      if (dirty && !confirm("Discard this draft?")) return;
      closeOverlay();
    }
    cancel.addEventListener("click", closeWithConfirm);
    send.addEventListener("click", sendMessage);
    editor.addEventListener("keydown", (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
        e.preventDefault();
        sendMessage();
      }
    });
    to.addEventListener("keydown", (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "Enter") sendMessage();
    });

    attachSuggestions(to);
    attachSuggestions(cc);
    attachSuggestions(bcc);
    editor.focus();
  });
}

// execEditor runs a formatting command on the compose editor.
function execEditor(cmd, editor, value) {
  editor.focus();
  const [name, arg] = cmd.split(":");
  try {
    document.execCommand(name, false, arg !== undefined ? arg : value);
  } catch (e) { /* unsupported command */ }
}

// prepareBodyHTML serialises the editor for sending: inline previews
// (data: URLs) become cid: references to the inline attachments.
function prepareBodyHTML(editor) {
  const clone = editor.cloneNode(true);
  clone.querySelectorAll("img[data-cid]").forEach((img) => img.setAttribute("src", img.dataset.cid));
  return clone.innerHTML;
}

// splitAddresses turns a comma/semicolon separated field into addresses.
function splitAddresses(value) {
  return String(value || "")
    .split(/[,;]/)
    .map((s) => s.trim())
    .filter(Boolean);
}

// serializeAttachments prepares uploaded files for the API.
function serializeAttachments(list) {
  return list.map((a) => ({
    name: a.name,
    contentType: a.contentType,
    dataBase64: a.dataBase64,
    inline: !!a.inline,
    contentId: a.contentId || "",
  }));
}

// fileToBase64 reads a File into base64 (without the data: prefix).
function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const result = String(reader.result || "");
      resolve(result.slice(result.indexOf(",") + 1));
    };
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}

// prettifyHTML indents the source view (readability only).
function prettifyHTML(html) {
  return html
    .replace(/></g, ">\n<")
    .split("\n")
    .map((line, i) => line.trim())
    .join("\n");
}

// debounce delays a call until the input settles.
function debounce(fn, ms) {
  let timer = null;
  return (...args) => {
    if (timer) clearTimeout(timer);
    timer = setTimeout(() => { timer = null; fn(...args); }, ms);
  };
}

// loadDraft reads a locally autosaved draft.
function loadDraft(key) {
  try {
    const raw = localStorage.getItem(key);
    return raw ? JSON.parse(raw) : null;
  } catch (e) {
    return null;
  }
}

/* ---------- calendar ---------- */

function startOfWeek(d) {
  const x = new Date(d);
  x.setHours(0, 0, 0, 0);
  x.setDate(x.getDate() - x.getDay());
  return x;
}

function sameDay(a, b) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

// systemFolders are mailbox plumbing that only adds noise to the chip row.
const systemFolders = new Set(["conflicts", "localfailures", "serverfailures", "syncissues", "conversationhistory", "quickstepsettings", "rsssubscriptions", "scheduled"]);
const folderIcons = { inbox: "mail", drafts: "edit", sentitems: "send", deleteditems: "trash", archive: "archive", junkemail: "alert" };

function folderKey(f) {
  return (f.wellKnownName || f.name || "").toLowerCase().replace(/ /g, "");
}

function visibleFolders() {
  return state.folders.filter((f) => !systemFolders.has(folderKey(f)));
}
async function loadCalendar() {
  if (!state.account || state.account.protocol !== "graph") {
    $("cal-grid").innerHTML = "";
    $("agenda-list").innerHTML = "";
    showCalStatus("Calendar requires a Microsoft 365 (Graph) account.", false);
    return;
  }
  if (!state.calEvents.length) showCalStatus("Loading calendar…", false, true);
  let from, to;
  if (state.calView === "week") {
    from = addDays(state.calWeekStart, -1);
    to = addDays(state.calWeekStart, 8);
  } else {
    from = addDays(startOfMonth(state.calMonth), -7);
    to = addDays(addDays(startOfMonth(state.calMonth), 42), 7);
  }
  try {
    const data = await api(`/api/calendar?${q({
      account: state.account.email,
      from: dayKey(from),
      to: dayKey(to),
    })}`);
    state.calEvents = data.events || [];
    state.calSyncedAt = data.syncedAt || null;
    state.calStale = !!data.stale;
    if (data.refreshing) {
      // Stale copy shown immediately; the backend is refreshing it now.
      showCalStatus("Updating calendar…", false, true);
      if (!state.calRefreshTimer) {
        state.calRefreshTimer = setTimeout(() => {
          state.calRefreshTimer = null;
          if (state.view === "calendar") loadCalendar();
        }, 2500);
      }
    } else if (data.stale) {
      showCalStatus(`Offline — showing last synced data (${fmtListTime(data.syncedAt)}). ${data.warning || ""}`, true);
    } else {
      showCalStatus("", false);
      if (state.calRefreshTimer) { clearTimeout(state.calRefreshTimer); state.calRefreshTimer = null; }
    }
    renderCalendar();
    renderAgenda();
    renderSyncStatus();
  } catch (e) {
    if (state.calEvents.length) {
      showCalStatus(`Sync failed: ${e.message}. Showing cached data.`, true);
    } else {
      showCalStatus(`Calendar unavailable: ${e.message}`, true);
    }
  }
}

function showCalStatus(msg, warn, busy) {
  const s = $("cal-status");
  s.innerHTML = "";
  if (!msg) { s.hidden = true; return; }
  s.hidden = false;
  if (busy) s.appendChild(el("span", "spinner small"));
  s.appendChild(document.createTextNode(msg));
  s.style.color = warn ? "var(--warn)" : "var(--text-dim)";
}

function renderCalendar() {
  closeDayPopover();
  const month = state.calView !== "week";
  $("cal-grid").hidden = !month;
  $("cal-week").hidden = month;
  $("cal-view-month").classList.toggle("active", month);
  $("cal-view-week").classList.toggle("active", !month);
  $("cal-view-month").setAttribute("aria-selected", String(month));
  $("cal-view-week").setAttribute("aria-selected", String(!month));

  if (month) {
    renderMonth();
    $("cal-title").textContent = state.calMonth.toLocaleDateString([], { month: "long", year: "numeric" });
  } else {
    renderWeek();
    const end = addDays(state.calWeekStart, 6);
    $("cal-title").textContent = state.calWeekStart.toLocaleDateString([], { month: "short", day: "numeric" }) +
      " – " + end.toLocaleDateString([], { month: "short", day: "numeric", year: "numeric" });
  }
}

// eventsByDay groups the loaded events per calendar day.
function eventsByDay() {
  const map = new Map();
  for (const ev of state.calEvents) {
    if (ev.isCancelled) continue;
    const key = dayKey(new Date(ev.start));
    if (!map.has(key)) map.set(key, []);
    map.get(key).push(ev);
  }
  for (const list of map.values()) list.sort((a, b) => new Date(a.start) - new Date(b.start));
  return map;
}

function renderMonth() {
  const grid = $("cal-grid");
  grid.innerHTML = "";
  const dows = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  for (const d of dows) grid.appendChild(el("div", "cal-dow", d));

  const first = startOfMonth(state.calMonth);
  const start = addDays(first, -first.getDay());
  const todayKey = dayKey(new Date());
  const byDay = eventsByDay();

  for (let i = 0; i < 42; i++) {
    const day = addDays(start, i);
    const key = dayKey(day);
    const cell = el("div", "cal-day");
    if (day.getMonth() !== state.calMonth.getMonth()) cell.classList.add("other");
    if (key === todayKey) cell.classList.add("today");
    if (key === dayKey(state.calSelectedDay)) cell.classList.add("selected");
    cell.appendChild(el("div", "cal-daynum", String(day.getDate())));
    const wrap = el("div", "cal-events");
    const events = byDay.get(key) || [];
    for (const ev of events.slice(0, 2)) {
      const chip = el("div", "cal-event");
      chip.appendChild(el("span", "t", ev.allDay ? "All day" : fmtClock(ev.start)));
      chip.appendChild(el("span", "s", ev.subject || "(no subject)"));
      if (ev.myResponse === "declined") chip.classList.add("declined");
      wrap.appendChild(chip);
    }
    if (events.length > 2) wrap.appendChild(el("div", "cal-more", `+${events.length - 2} more`));
    cell.appendChild(wrap);
    cell.tabIndex = 0;
    cell.setAttribute("role", "button");
    cell.setAttribute("aria-label", day.toLocaleDateString([], { weekday: "long", month: "long", day: "numeric" }));
    const pick = () => {
      state.calSelectedDay = day;
      if (day.getMonth() !== state.calMonth.getMonth()) {
        state.calMonth = startOfMonth(day);
        loadCalendar();
        return;
      }
      renderMonth();
      renderAgenda();
      showDayPopover(cell, day);
    };
    cell.addEventListener("click", pick);
    cell.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(); }
    });
    grid.appendChild(cell);
  }
}

// renderWeek draws a 24-hour grid for the selected week with positioned events.
function renderWeek() {
  const wrap = $("cal-week");
  wrap.innerHTML = "";
  const today = new Date();
  const byDay = eventsByDay();

  const head = el("div", "wk-head");
  head.appendChild(el("div", "wk-gutter"));
  const days = [];
  for (let i = 0; i < 7; i++) {
    const day = addDays(state.calWeekStart, i);
    days.push(day);
    const cell = el("div", "wk-day-head");
    if (sameDay(day, today)) cell.classList.add("today");
    if (sameDay(day, state.calSelectedDay)) cell.classList.add("selected");
    cell.appendChild(el("div", "wd-name", day.toLocaleDateString([], { weekday: "short" })));
    cell.appendChild(el("div", "wd-num", String(day.getDate())));
    cell.tabIndex = 0;
    cell.setAttribute("role", "button");
    cell.addEventListener("click", () => {
      state.calSelectedDay = day;
      renderWeek();
      renderAgenda();
    });
    cell.addEventListener("keydown", (e) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        state.calSelectedDay = day;
        renderWeek();
        renderAgenda();
      }
    });
    head.appendChild(cell);
  }
  wrap.appendChild(head);

  // All-day strip.
  const allday = el("div", "wk-allday");
  allday.appendChild(el("div", "wk-gutter"));
  for (const day of days) {
    const cell = el("div", "wk-ad-cell");
    for (const ev of byDay.get(dayKey(day)) || []) {
      if (!ev.allDay) continue;
      const chip = el("button", "wk-ad-chip", ev.subject || "(no subject)");
      chip.addEventListener("click", () => openEventSheet(ev));
      cell.appendChild(chip);
    }
    allday.appendChild(cell);
  }
  wrap.appendChild(allday);

  // Hour grid.
  const body = el("div", "wk-body");
  const gutter = el("div", "wk-gutter");
  for (let h = 0; h < 24; h++) {
    const label = el("div", "wk-hour-label", fmtHour(h));
    label.style.top = h * HOUR_H + "px";
    gutter.appendChild(label);
  }
  body.appendChild(gutter);

  for (const day of days) {
    const col = el("div", "wk-col");
    for (let h = 0; h < 24; h++) col.appendChild(el("div", "wk-slot"));
    col.addEventListener("click", (e) => {
      if (e.target !== col && !e.target.classList.contains("wk-slot")) return;
      const rect = col.getBoundingClientRect();
      const minutes = Math.max(0, Math.min(23 * 60, ((e.clientY - rect.top) / HOUR_H) * 60));
      const hour = Math.floor(minutes / 60);
      state.calSelectedDay = new Date(day.getFullYear(), day.getMonth(), day.getDate(), hour, 0);
      openEventForm(null);
    });

    const timed = (byDay.get(dayKey(day)) || []).filter((ev) => !ev.allDay);
    layoutDay(timed).forEach(({ ev, lane, lanes }) => {
      const start = new Date(ev.start);
      const end = new Date(ev.end || ev.start);
      const startMin = start.getHours() * 60 + start.getMinutes();
      const mins = Math.max(20, (end - start) / 60000);
      const block = el("button", "wk-event" + (ev.myResponse === "declined" ? " declined" : ""));
      block.style.top = (startMin / 60) * HOUR_H + "px";
      block.style.height = Math.max(18, (mins / 60) * HOUR_H - 2) + "px";
      block.style.left = `calc(${(lane / lanes) * 100}% + 3px)`;
      block.style.width = `calc(${(1 / lanes) * 100}% - 6px)`;
      block.appendChild(el("span", "we-time", fmtClock(ev.start)));
      block.appendChild(el("span", "we-subject", ev.subject || "(no subject)"));
      block.title = `${fmtClock(ev.start)}–${fmtClock(ev.end)} ${ev.subject || ""}`;
      block.addEventListener("click", (e) => { e.stopPropagation(); openEventSheet(ev); });
      col.appendChild(block);
    });

    if (sameDay(day, today)) {
      const now = el("div", "wk-now");
      now.style.top = ((today.getHours() * 60 + today.getMinutes()) / 60) * HOUR_H + "px";
      col.appendChild(now);
    }
    body.appendChild(col);
  }
  wrap.appendChild(body);

  // Start the scroll at 07:00 so the working day is visible.
  requestAnimationFrame(() => { body.scrollTop = 7 * HOUR_H; });
}

const HOUR_H = 44;

function fmtHour(h) {
  const d = new Date();
  d.setHours(h, 0, 0, 0);
  return d.toLocaleTimeString([], { hour: "numeric" });
}

// layoutDay assigns overlapping events to side-by-side lanes.
function layoutDay(events) {
  const out = [];
  let cluster = [];
  let clusterEnd = -1;

  const flush = () => {
    const lanes = [];
    for (const ev of cluster) {
      let lane = lanes.findIndex((end) => end <= new Date(ev.start).getTime());
      if (lane === -1) { lanes.push(0); lane = lanes.length - 1; }
      lanes[lane] = new Date(ev.end || ev.start).getTime();
      out.push({ ev, lane, lanes: 0 });
    }
    for (const item of out) {
      if (cluster.includes(item.ev)) item.lanes = Math.max(1, lanes.length);
    }
    cluster = [];
    clusterEnd = -1;
  };

  for (const ev of events) {
    const start = new Date(ev.start).getTime();
    const end = new Date(ev.end || ev.start).getTime();
    if (cluster.length && start >= clusterEnd) flush();
    cluster.push(ev);
    clusterEnd = Math.max(clusterEnd, end);
  }
  if (cluster.length) flush();
  return out;
}

// showDayPopover lists a day's events next to the clicked cell.
function showDayPopover(anchor, day) {
  const pop = $("cal-popover");
  pop.innerHTML = "";
  const events = (eventsByDay().get(dayKey(day)) || []);

  const head = el("div", "pop-head");
  head.appendChild(el("div", "pop-date", day.toLocaleDateString([], { weekday: "long", month: "long", day: "numeric" })));
  const close = iconBtn("close", "Close");
  close.addEventListener("click", closeDayPopover);
  head.appendChild(close);
  pop.appendChild(head);

  const list = el("div", "pop-list");
  if (!events.length) {
    list.appendChild(el("div", "pop-empty", "No events on this day."));
  } else {
    for (const ev of events) {
      const item = el("button", "pop-event");
      const dot = el("span", "pe-dot");
      if (ev.myResponse === "declined") dot.style.background = "var(--danger)";
      item.appendChild(dot);
      item.appendChild(el("span", "pe-time", ev.allDay ? "All day" : fmtClock(ev.start)));
      const main = el("div", "pe-main");
      main.appendChild(el("div", "pe-subject", ev.subject || "(no subject)"));
      if (ev.location) {
        const loc = el("div", "pe-loc");
        loc.appendChild(icon("pin"));
        loc.appendChild(el("span", null, ev.location));
        main.appendChild(loc);
      }
      item.appendChild(main);
      item.addEventListener("click", () => { closeDayPopover(); openEventSheet(ev); });
      list.appendChild(item);
    }
  }
  pop.appendChild(list);

  const actions = el("div", "pop-actions");
  const add = el("button", "btn small primary");
  add.appendChild(icon("plus"));
  add.appendChild(el("span", null, "New event"));
  add.addEventListener("click", () => {
    state.calSelectedDay = day;
    closeDayPopover();
    openEventForm(null);
  });
  actions.appendChild(add);
  const openDay = el("button", "btn small ghost");
  openDay.appendChild(el("span", null, "Day details"));
  openDay.addEventListener("click", () => {
    closeDayPopover();
    renderAgenda();
    $("agenda-title").scrollIntoView({ behavior: "smooth", block: "nearest" });
  });
  actions.appendChild(openDay);
  pop.appendChild(actions);

  // Position near the cell, clamped to the window.
  pop.hidden = false;
  const rect = anchor.getBoundingClientRect();
  const pw = pop.offsetWidth;
  const ph = pop.offsetHeight;
  let left = rect.right + 8;
  if (left + pw > window.innerWidth - 8) left = Math.max(8, rect.left - pw - 8);
  let top = rect.top;
  if (top + ph > window.innerHeight - 8) top = Math.max(8, window.innerHeight - ph - 8);
  pop.style.left = left + "px";
  pop.style.top = top + "px";
}

function closeDayPopover() {
  const pop = $("cal-popover");
  if (pop) pop.hidden = true;
}

function renderAgenda() {
  const list = $("agenda-list");
  list.innerHTML = "";
  const key = dayKey(state.calSelectedDay);
  const events = state.calEvents
    .filter((ev) => dayKey(new Date(ev.start)) === key && !ev.isCancelled)
    .sort((a, b) => new Date(a.start) - new Date(b.start));
  $("agenda-title").textContent = state.calSelectedDay.toLocaleDateString([], {
    weekday: "long", month: "long", day: "numeric",
  });
  $("agenda-empty").hidden = events.length > 0;
  for (const ev of events) {
    const row = el("div", "event-row");
    row.appendChild(el("div", "event-time", ev.allDay ? "All day" : fmtClock(ev.start)));
    const main = el("div", "event-main");
    main.appendChild(el("div", "event-subject", ev.subject || "(no subject)"));
    if (ev.location) {
      const loc = el("div", "event-loc");
      loc.appendChild(icon("pin"));
      loc.appendChild(el("span", null, ev.location));
      main.appendChild(loc);
    }
    const meta = el("div", "row-meta");
    if (ev.myResponse && ev.myResponse !== "organizer") {
      const cls = ev.myResponse === "accepted" ? "accepted" : ev.myResponse === "declined" ? "declined" : ev.myResponse === "tentativelyAccepted" ? "tentative" : "";
      meta.appendChild(el("span", "status-chip " + cls, ev.myResponse));
    }
    if (ev.joinUrl) {
      const tag = el("span", "tag");
      tag.appendChild(icon("video"));
      tag.appendChild(el("span", null, "online"));
      meta.appendChild(tag);
    }
    main.appendChild(meta);
    row.appendChild(main);
    row.addEventListener("click", () => openEventSheet(ev));
    list.appendChild(row);
  }
  updateListMore();
}

function openEventSheet(ev) {
  openOverlay((card) => {
    const head = el("div", "sheet-head");
    head.appendChild(el("div", "sheet-title", ev.subject || "(no subject)"));
    const edit = iconBtn("edit", "Edit event");
    edit.addEventListener("click", () => openEventForm(ev));
    head.appendChild(edit);
    const del = iconBtn("trash", "Delete event", "danger");
    del.addEventListener("click", async () => {
      if (!confirm("Delete this event?")) return;
      try {
        await api(`/api/calendar/events?${q({ account: state.account.email, id: ev.id })}`, { method: "DELETE" });
        toast("Event deleted");
        closeOverlay();
        loadCalendar();
      } catch (e) { toast(e.message, true); }
    });
    head.appendChild(del);
    addWindowControls(head, card, {});
    card.appendChild(head);

    const body = el("div", "sheet-body");
    const line = (label, value) => {
      if (!value) return;
      const row = el("div", "detail-line");
      row.appendChild(el("div", "label", label));
      row.appendChild(el("div", "value", value));
      body.appendChild(row);
    };
    line("When", ev.allDay
      ? new Date(ev.start).toLocaleDateString([], { weekday: "long", year: "numeric", month: "long", day: "numeric" }) + " (all day)"
      : `${fmtFull(ev.start)} → ${fmtClock(ev.end)}`);
    line("Location", ev.location);
    line("Organizer", ev.organizer);
    if (ev.preview) line("Details", ev.preview);

    if (ev.attendees && ev.attendees.length) {
      const row = el("div", "detail-line");
      row.appendChild(el("div", "label", "Attendees"));
      const list = el("div", "value");
      for (const a of ev.attendees) {
        const ar = el("div", "attendee-row");
        ar.appendChild(avatar(a.name, a.address));
        const main = el("div", "attendee-main");
        main.appendChild(el("div", "attendee-name", a.name || a.address));
        if (a.name && a.address) main.appendChild(el("div", "attendee-addr", a.address));
        ar.appendChild(main);
        if (a.status) {
          const cls = a.status === "accepted" ? "accepted" : a.status === "declined" ? "declined"
            : a.status === "tentativelyAccepted" ? "tentative" : "";
          ar.appendChild(el("span", "status-chip " + cls, a.status));
        }
        list.appendChild(ar);
      }
      row.appendChild(list);
      body.appendChild(row);
    }

    if (ev.joinUrl || ev.webLink) {
      const links = el("div", "login-actions");
      if (ev.joinUrl) {
        const join = el("a", "btn primary");
        join.href = ev.joinUrl;
        join.target = "_blank";
        join.rel = "noreferrer";
        join.appendChild(icon("video"));
        join.appendChild(el("span", null, "Join online meeting"));
        links.appendChild(join);
      }
      if (ev.webLink) {
        const open = el("a", "btn ghost");
        open.href = ev.webLink;
        open.target = "_blank";
        open.rel = "noreferrer";
        open.appendChild(icon("external"));
        open.appendChild(el("span", null, "Open in Outlook"));
        links.appendChild(open);
      }
      body.appendChild(links);
    }
    card.appendChild(body);

    const isInvite = !ev.isOrganizer && ev.attendees && ev.attendees.length > 0;
    if (isInvite) {
      const foot = el("div", "sheet-foot");
      const respond = (label, iconName, response, cls) => {
        const b = el("button", "btn " + (cls || ""));
        b.appendChild(icon(iconName));
        b.appendChild(el("span", null, label));
        b.addEventListener("click", async () => {
          try {
            await api("/api/calendar/respond", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ account: state.account.email, id: ev.id, response }),
            });
            toast(`Response sent: ${label}`);
            closeOverlay();
            loadCalendar();
          } catch (e) { toast(e.message, true); }
        });
        foot.appendChild(b);
      };
      respond("Decline", "close", "decline", "danger");
      respond("Tentative", "clock", "tentativelyAccept", "ghost");
      respond("Accept", "check", "accept", "primary");
      card.appendChild(foot);
    }
  });
}

function openEventForm(ev) {
  const isEdit = !!ev;
  const base = ev ? new Date(ev.start) : new Date(state.calSelectedDay);
  if (!ev) {
    const now = new Date();
    base.setHours(now.getHours() + 1, 0, 0, 0);
  }
  const end = ev ? new Date(ev.end) : new Date(base.getTime() + 60 * 60 * 1000);

  openOverlay((card) => {
    const head = el("div", "sheet-head");
    addWindowControls(head, card, {});
    head.appendChild(el("div", "sheet-title", isEdit ? "Edit event" : "New event"));
    card.appendChild(head);

    const body = el("div", "sheet-body");
    const field = (label, input) => {
      const f = el("div", "field");
      f.appendChild(el("label", null, label));
      f.appendChild(input);
      return f;
    };
    const subject = el("input"); subject.type = "text";
    subject.value = ev ? ev.subject || "" : "";
    subject.placeholder = "Event title";
    body.appendChild(field("Title", subject));

    const allDay = document.createElement("input");
    allDay.type = "checkbox";
    allDay.checked = ev ? !!ev.allDay : false;
    const adRow = el("label", "checkbox-row");
    adRow.appendChild(allDay);
    adRow.appendChild(el("span", null, "All day"));
    body.appendChild(adRow);

    const startInput = document.createElement("input");
    startInput.type = "datetime-local";
    startInput.value = localInputValue(base);
    const endInput = document.createElement("input");
    endInput.type = "datetime-local";
    endInput.value = localInputValue(end);
    const row = el("div", "field-row");
    row.appendChild(field("Starts", startInput));
    row.appendChild(field("Ends", endInput));
    body.appendChild(row);

    const location = el("input"); location.type = "text";
    location.value = ev ? ev.location || "" : "";
    body.appendChild(field("Location", location));

    const attendees = el("input"); attendees.type = "text";
    attendees.value = ev && ev.attendees ? ev.attendees.map((a) => a.address).join(", ") : "";
    attendees.placeholder = "name@example.com, other@example.com";
    body.appendChild(field("Attendees", attendees));

    const desc = document.createElement("textarea");
    desc.value = ev && ev.preview ? ev.preview : "";
    body.appendChild(field("Description", desc));
    card.appendChild(body);

    const foot = el("div", "sheet-foot");
    const save = el("button", "btn primary");
    save.appendChild(icon("check"));
    save.appendChild(el("span", null, isEdit ? "Save" : "Create"));
    foot.appendChild(save);
    card.appendChild(foot);

    save.addEventListener("click", async () => {
      const payload = {
        account: state.account.email,
        subject: subject.value,
        start: startInput.value,
        end: endInput.value,
        allDay: allDay.checked,
        location: location.value,
        body: desc.value,
        attendees: attendees.value.split(",").map((s) => s.trim()).filter(Boolean),
      };
      save.disabled = true;
      try {
        if (isEdit) {
          await api(`/api/calendar/events?${q({ account: state.account.email, id: ev.id })}`, {
            method: "PATCH",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload),
          });
          toast("Event updated");
        } else {
          await api("/api/calendar/events", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify(payload),
          });
          toast("Event created");
        }
        closeOverlay();
        loadCalendar();
      } catch (e) {
        toast(e.message, true);
        save.disabled = false;
      }
    });
  });
}

async function syncCalendar() {
  try {
    await api(`/api/calendar/sync?${q({ account: state.account.email })}`, { method: "POST" });
    toast("Calendar synced");
    await loadCalendar();
  } catch (e) {
    toast(e.message, true);
  }
}

function renderSyncStatus() {
  const s = $("sync-status");
  if (state.view !== "calendar" || !state.calSyncedAt) { s.textContent = ""; return; }
  s.textContent = (state.calStale ? "offline · " : "") + "synced " + fmtListTime(state.calSyncedAt);
}

/* ---------- view switching ---------- */
function setView(view) {
  state.view = view;
  $("view-mail").hidden = view !== "mail";
  $("view-calendar").hidden = view !== "calendar";
  const fab = $("compose-fab");
  fab.hidden = false;
  fab.innerHTML = "";
  fab.appendChild(icon(view === "calendar" ? "plus" : "compose"));
  fab.title = view === "calendar" ? "New event" : "New message";
  $("view-title").textContent = view === "mail" ? "Mail" : "Calendar";
  // Mail search only makes sense in the mail view.
  $("topbar-search").hidden = view !== "mail";
  for (const b of document.querySelectorAll(".view-tab")) {
    const on = b.dataset.view === view;
    b.classList.toggle("active", on);
    b.setAttribute("aria-selected", on ? "true" : "false");
  }
  renderSyncStatus();
  if (view === "calendar") loadCalendar();
  if (view === "mail") loadMessages();
}

/* ---------- wiring ---------- */
function bind() {
  $("l-back").addEventListener("click", backFromLogin);
  $("account-select").addEventListener("change", async (e) => {
    const value = e.target.value;
    if (value === "__add__") {
      e.target.value = state.account ? state.account.email : "";
      showLogin();
      return;
    }
    if (value === "__manage__") {
      e.target.value = state.account ? state.account.email : "";
      openManageAccounts();
      return;
    }
    state.account = state.accounts.find((a) => a.email === value) || state.account;
    state.folder = "inbox";
    state.search = "";
    $("search-input").value = "";
    state.calEvents = [];
    state.calSyncedAt = null;
    try {
      await loadFolders();
      await loadMessages();
      if (state.view === "calendar") await loadCalendar();
    } catch (err) {
      toast(err.message, true);
    }
  });

  for (const b of document.querySelectorAll(".view-tab")) {
    b.addEventListener("click", () => setView(b.dataset.view));
  }

  $("settings-btn").addEventListener("click", openSettings);

  $("refresh-btn").addEventListener("click", () => {
    if (state.view === "calendar") syncCalendar();
    else { loadFolders(true).catch(() => {}); loadMessages(true); }
  });

  // login page
  const selectTab = (imap) => {
    $("ltab-ms").classList.toggle("active", !imap);
    $("ltab-imap").classList.toggle("active", imap);
    $("lform-ms").hidden = imap;
    $("lform-imap").hidden = !imap;
  };
  $("ltab-ms").addEventListener("click", () => selectTab(false));
  $("ltab-imap").addEventListener("click", () => selectTab(true));
  $("l-client").addEventListener("change", () => {
    $("l-client-custom-field").hidden = $("l-client").value !== "custom";
  });
  $("l-device").addEventListener("click", startDeviceLogin);
  $("l-pkce").addEventListener("click", startPKCELogin);
  $("l-app").addEventListener("click", startAppLogin);
  $("l-app-open").addEventListener("click", (e) => e.stopPropagation());
  $("l-cancel-app").addEventListener("click", () => {
    $("l-app-panel").hidden = true;
    $("l-app-paste").hidden = true;
    $("l-app-url").value = "";
  });
  $("l-app-finish").addEventListener("click", () => {
    const url = $("l-app-url").value.trim();
    if (!url) { toast("Paste the msauth:// address from the browser", true); return; }
    finishCapturedLogin(url);
  });
  $("l-cancel").addEventListener("click", () => {
    stopLoginPoll();
    $("l-device-panel").hidden = true;
  });
  $("l-cancel-pkce").addEventListener("click", () => {
    stopLoginPoll();
    $("l-pkce-panel").hidden = true;
  });
  $("l-copy").addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText($("l-code").textContent.trim());
      toast("Code copied");
    } catch {
      toast("Copy failed — select the code manually", true);
    }
  });
  $("li-submit").addEventListener("click", submitIMAPLogin);
  $("li-password").addEventListener("keydown", (e) => {
    if (e.key === "Enter") submitIMAPLogin();
  });

  let searchTimer = null;
  $("search-input").addEventListener("input", (e) => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      state.search = e.target.value.trim();
      loadMessages();
    }, 350);
  });
  $("unread-toggle").addEventListener("change", (e) => {
    state.unreadOnly = e.target.checked;
    loadMessages();
  });

  $("compose-fab").addEventListener("click", () => {
    if (state.view === "calendar") openEventForm(null);
    else openCompose("new", null, false);
  });

  $("cal-prev").addEventListener("click", () => {
    if (state.calView === "week") state.calWeekStart = addDays(state.calWeekStart, -7);
    else state.calMonth = new Date(state.calMonth.getFullYear(), state.calMonth.getMonth() - 1, 1);
    loadCalendar();
  });
  $("cal-next").addEventListener("click", () => {
    if (state.calView === "week") state.calWeekStart = addDays(state.calWeekStart, 7);
    else state.calMonth = new Date(state.calMonth.getFullYear(), state.calMonth.getMonth() + 1, 1);
    loadCalendar();
  });
  $("cal-view-month").addEventListener("click", () => {
    state.calView = "month";
    state.calMonth = startOfMonth(state.calSelectedDay);
    loadCalendar();
  });
  $("cal-view-week").addEventListener("click", () => {
    state.calView = "week";
    state.calWeekStart = startOfWeek(state.calSelectedDay);
    loadCalendar();
  });
  document.addEventListener("click", (e) => {
    const pop = $("cal-popover");
    if (pop.hidden) return;
    if (pop.contains(e.target)) return;
    if (e.target.closest && e.target.closest(".cal-day")) return;
    closeDayPopover();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") closeDayPopover();
  });
  $("cal-today").addEventListener("click", () => {
    state.calMonth = startOfMonth(new Date());
    state.calSelectedDay = new Date();
    loadCalendar();
  });
  $("new-event-btn").addEventListener("click", () => openEventForm(null));

  $("overlay").addEventListener("click", (e) => {
    if (e.target.classList.contains("overlay-backdrop")) closeOverlay();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !$("overlay").hidden) closeOverlay();
  });
}

async function init() {
  bind();

  // Bootstrap the API session token (same-origin only).
  try {
    const s = await fetch("/api/session").then((r) => r.json());
    sessionToken = s.token || "";
    state.platform = s.platform || "";
  } catch (e) {
    toast("Cannot reach the app backend", true);
    return;
  }

  // Infinite scroll: fetch the next page as the list nears its end.
  const listEl = $("message-list");
  if (listEl) {
    listEl.addEventListener("scroll", () => {
      if (!state.nextCursor || state.loadingMore) return;
      if (listEl.scrollTop + listEl.clientHeight >= listEl.scrollHeight - 320) loadMore();
    });
  }
  const params = new URLSearchParams(location.search);
  // The browser PKCE flow redirects back to "/?login=complete|error".
  const loginResult = params.get("login");
  if (loginResult) {
    history.replaceState(null, "", location.pathname);
    if (loginResult === "complete") toast("Signed in");
    else toast("Sign-in failed — try again", true);
  }
  // The Android-style flow returns here with the intercepted msauth:// redirect.
  const captured = params.get("captured");
  if (captured) {
    history.replaceState(null, "", location.pathname);
    await finishCapturedLogin(captured);
    if (state.account) return;
  }

  try {
    const raw = await api("/api/settings");
    state.settings = mergedSettings(raw.settings || raw);
  } catch (e) {
    state.settings = mergedSettings(null);
  }
  applySettings();
  if (state.settings && state.settings.calendar && state.settings.calendar.defaultView === "month") {
    state.calView = "month";
  } else {
    state.calView = "week";
  }
  state.calWeekStart = startOfWeek(state.calSelectedDay);

  try {
    await loadAccounts();
  } catch (e) {
    toast("Cannot load accounts: " + e.message, true);
    return;
  }
  if (!state.account) {
    showLogin();
    await loadProviders();
    if (params.get("settings")) openSettings();
    return;
  }
  hideLogin();
  setView("mail");
  if (params.get("settings")) setTimeout(openSettings, 300);
  try {
    await loadFolders();
    await loadMessages();
  } catch (e) {
    // Only fall back to the sign-in page when the account itself is unusable;
    // network/Graph hiccups stay in Mail with a toast.
    if (/not signed in|no credentials/i.test(e.message)) {
      toast(e.message, true);
      showLogin();
      loadProviders();
      return;
    }
    toast(e.message, true);
  }
  scheduleMailRefresh();
  setInterval(() => {
    if (!document.hidden && state.view === "calendar") loadCalendar();
  }, 5 * 60000);
}

document.addEventListener("DOMContentLoaded", init);
