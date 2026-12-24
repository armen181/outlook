"use strict";

/* ---------- settings ---------- */
function applySettings() {
  const { theme, listWidth } = state.settings.appearance;
  const root = document.documentElement;
  if (theme === "auto") delete root.dataset.theme;
  else root.dataset.theme = theme;
  root.dataset.listWidth = listWidth;
  scheduleMailRefresh();
}

async function loadSettings() {
  const data = await api("/api/settings");
  mergeSettings(state.settings, data.settings);
  applySettings();
}

let settingsQueue = Promise.resolve();
let settingsWaiting = 0;

// saveSettings stores the settings. Changes made in quick succession are saved
// one after the other; an earlier answer must not undo a later change.
function saveSettings(message) {
  settingsWaiting++;
  settingsQueue = settingsQueue.then(async () => {
    try {
      const data = await sendJSON("PUT", "/api/settings", state.settings);
      if (settingsWaiting === 1) mergeSettings(state.settings, data.settings);
      applySettings();
      if (message) toast(message);
    } catch (e) {
      toastError(e);
      // Show what is really in effect instead of the rejected value.
      await loadSettings().catch(() => {});
      const body = document.querySelector("#overlay-card .settings-body");
      if (body) {
        const top = body.scrollTop;
        openSettings();
        document.querySelector("#overlay-card .settings-body").scrollTop = top;
      }
    } finally {
      settingsWaiting--;
    }
  });
  return settingsQueue;
}

const SAVED = "Settings saved";

function openSettings() {
  const s = state.settings;
  openOverlay((card) => {
    sheetHead(card, "Settings");
    const body = el("div", "sheet-body settings-body");
    const nav = el("div", "settings-nav");
    body.appendChild(nav);

    const section = (title, hint) => {
      const sec = el("div", "settings-section");
      sec.appendChild(el("h3", "settings-section-title", title));
      if (hint) sec.appendChild(el("p", "settings-hint", hint));
      body.appendChild(sec);
      const jump = el("button", "chip", title);
      jump.type = "button";
      jump.addEventListener("click", () => sec.scrollIntoView({ behavior: "smooth", block: "start" }));
      nav.appendChild(jump);
      return sec;
    };
    const row = (sec, label, hint, control) => {
      const r = el("div", "settings-row");
      const main = el("div", "settings-main");
      main.appendChild(el("div", "settings-label", label));
      if (hint) main.appendChild(el("div", "settings-hint", hint));
      r.appendChild(main);
      const ctrl = el("div", "settings-control");
      ctrl.appendChild(control);
      const input = control.matches("input,select,textarea") ? control : control.querySelector("input");
      if (input) input.setAttribute("aria-label", label);
      r.appendChild(ctrl);
      sec.appendChild(r);
      return r;
    };
    // Every control writes into `s`, saves, and may react to the saved state.
    const store = async (group, key, value, after) => {
      s[group][key] = value;
      await saveSettings(SAVED);
      if (after) after();
    };
    const toggle = (group, key, after) => {
      const label = el("label", "toggle");
      const input = el("input");
      input.type = "checkbox";
      input.checked = !!s[group][key];
      input.addEventListener("change", () => store(group, key, input.checked, after));
      label.appendChild(input);
      const track = el("span", "toggle-track");
      track.appendChild(el("span", "toggle-thumb"));
      label.appendChild(track);
      return label;
    };
    const select = (group, key, options, after) => {
      const sel = el("select");
      const current = String(s[group][key] ?? "");
      const known = options.some(([value]) => String(value) === current);
      // A value set outside this dialog stays visible instead of looking like another one.
      for (const [value, label] of known ? options : [...options, [current, current]]) {
        const o = el("option", null, label);
        o.value = value;
        o.selected = String(value) === current;
        sel.appendChild(o);
      }
      const number = typeof s[group][key] === "number";
      sel.addEventListener("change", () => store(group, key, number ? parseInt(sel.value, 10) : sel.value, after));
      return sel;
    };
    const text = (group, key, placeholder) => {
      const input = el("input");
      input.type = "text";
      input.placeholder = placeholder;
      input.value = s[group][key] || "";
      input.addEventListener("change", () => store(group, key, input.value.trim()));
      return input;
    };

    const appearance = section("Appearance");
    row(appearance, "Theme", "Follow the system or force light/dark",
      select("appearance", "theme", [["auto", "Automatic"], ["light", "Light"], ["dark", "Dark"]]));
    row(appearance, "List width", "Full window width or a centered column",
      select("appearance", "listWidth", [["full", "Full width"], ["comfortable", "Comfortable"]]));
    row(appearance, "Window buttons", "Where minimize / maximize / close sit on message and compose windows",
      select("appearance", "windowControls",
        [["auto", "Automatic (follow the operating system)"], ["left", "Left (macOS style)"], ["right", "Right (Windows/Linux style)"]]));
    row(appearance, "Keyboard shortcuts", "Press ? at any time to see them", textBtn("Show", "small ghost", null, openShortcuts));

    const mail = section("Mail");
    row(mail, "Mark as read when opened", "Off: messages stay unread until you mark them", toggle("mail", "markReadOnOpen"));
    row(mail, "Load pictures from the internet", "Senders can see when you open a message with such pictures. Off: a button in the message loads them.",
      toggle("mail", "loadRemoteImages"));
    row(mail, "Confirm before delete", null, toggle("mail", "confirmDelete"));
    const signature = el("textarea", "settings-signature");
    signature.rows = 3;
    signature.placeholder = "Kind regards,\nYour name";
    signature.value = s.mail.signature || "";
    signature.addEventListener("change", () => store("mail", "signature", signature.value));
    row(mail, "Signature", "Appended to new messages (plain text or HTML)", signature).classList.add("wide");
    row(mail, "Auto refresh", "How often the open message list looks for new mail",
      select("mail", "refreshSeconds", [["15", "15 seconds"], ["30", "30 seconds"], ["60", "1 minute"], ["120", "2 minutes"], ["300", "5 minutes"]]));
    row(mail, "Serve from cache for", "Folders and message lists load instantly from disk for this long before asking the server again",
      select("mail", "cacheMinutes", [["0", "Always fetch fresh (no caching)"], ["1", "1 minute"], ["5", "5 minutes"], ["15", "15 minutes"], ["30", "30 minutes"], ["60", "1 hour"]]));
    row(mail, "Keep message copies", "Opened messages stay readable offline for this long",
      select("mail", "offlineDays", [["0", "Don't keep copies"], ["7", "7 days"], ["30", "30 days"], ["90", "90 days"], ["365", "1 year"]]));

    const calendar = section("Calendar");
    row(calendar, "Opens in", "The view the calendar shows first",
      select("calendar", "defaultView", [["week", "Week"], ["month", "Month"]]));
    row(calendar, "Week starts on", null,
      select("calendar", "weekStart", [["auto", "Automatic (by language)"], ["monday", "Monday"], ["sunday", "Sunday"], ["saturday", "Saturday"]], () => {
        state.calWeekStart = startOfWeek(state.calSelectedDay);
        if (state.view === "calendar") loadCalendar();
      }));

    const notifications = section("Notifications", "Popups and sounds of the desktop app.");
    row(notifications, "Desktop notifications", "Show popups near the tray icon", toggle("notifications", "desktop"));
    row(notifications, "New mail", "Notify when unread mail arrives", toggle("notifications", "mail"));
    row(notifications, "Show message preview", "Include sender and text in the popup", toggle("notifications", "preview"));
    row(notifications, "Calendar reminders", "Notify before events start", toggle("notifications", "calendar"));
    row(notifications, "Remind me before", "Minutes before the event",
      select("notifications", "calendarMinutes", [["5", "5 minutes"], ["10", "10 minutes"], ["15", "15 minutes"], ["30", "30 minutes"]]));
    row(notifications, "Play sound", null, toggle("notifications", "sound"));
    row(notifications, "Sound file", "Custom audio file (empty = system sound)", text("notifications", "soundFile", "/usr/share/sounds/…"));
    row(notifications, "Check every", "How often new mail is checked in the background",
      select("notifications", "pollSeconds", [["10", "10 seconds"], ["30", "30 seconds"], ["60", "1 minute"], ["120", "2 minutes"], ["300", "5 minutes"]]));

    const desktop = section("Desktop app");
    row(desktop, "Tray icon", "Show the app in the system tray", toggle("desktop", "trayIcon"));
    row(desktop, "Close button hides to tray", "Off: the X button quits the app. On: it keeps running in the tray (quit from the tray menu)",
      toggle("desktop", "closeToTray"));
    row(desktop, "Start minimized", "Open without showing the window", toggle("desktop", "startMinimized"));
    row(desktop, "Free memory while hidden", "Unloads the window five minutes after it is hidden. Opening it again takes about a second.",
      toggle("desktop", "freeMemory"));
    row(desktop, "Hardware acceleration", "Draws the window with the graphics card. Uses more memory; try it if scrolling is not smooth. Takes effect at the next start.",
      toggle("desktop", "hardwareAcceleration"));

    const signin = section("Sign-in", "Used for accounts you add from now on.");
    const presets = ["", "graph", "outlook", "office"];
    const custom = text("auth", "clientId", "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx");
    const isPreset = presets.includes(s.auth.clientId);
    if (isPreset) custom.value = "";
    const app = el("select");
    for (const [value, label] of [
      ["", "Automatic (Microsoft Graph CLI)"],
      ["outlook", "Outlook Mobile app — usually pre-approved"],
      ["office", "Microsoft Office"],
      ["custom", "Custom app registration…"],
    ]) {
      const o = el("option", null, label);
      o.value = value;
      app.appendChild(o);
    }
    app.value = !isPreset ? "custom" : s.auth.clientId === "graph" ? "" : s.auth.clientId;
    row(signin, "Default sign-in app", "Some companies require admin approval for the default", app);
    const customRow = row(signin, "Custom client ID", "The ID of your own app registration", custom);
    customRow.hidden = isPreset;
    app.addEventListener("change", () => {
      customRow.hidden = app.value !== "custom";
      if (app.value === "custom") custom.focus(); // saved once an ID is entered
      else store("auth", "clientId", app.value);
    });
    row(signin, "API resource", "Which Microsoft API to use — automatic follows the sign-in app",
      select("auth", "resource", [
        ["", "Automatic (Microsoft Graph, or Outlook for first-party apps)"],
        ["graph", "Microsoft Graph"],
        ["outlook", "Outlook (legacy REST API)"],
      ]));

    const ai = section("AI access (MCP)");
    const box = el("div", "mcp-box");
    const showAccess = () => renderAIAccess(box);
    row(ai, "Let AI agents read this mailbox", "Off by default. Agents connect to this computer only (loopback) and must present the access token below.",
      toggle("mcp", "enabled", showAccess));
    ai.appendChild(box);
    row(ai, "Allow changes", "Adds tools that can send mail, reply, mark read and move messages. Leave off for read-only access.",
      toggle("mcp", "allowWrite", showAccess));
    row(ai, "Max results per call", "Upper bound for list tools (protects the agent's context window)",
      select("mcp", "maxResults", [["25", "25"], ["50", "50"], ["100", "100"], ["200", "200"]]));
    const port = el("input");
    port.type = "number";
    port.min = 1024;
    port.max = 65535;
    port.value = s.mcp.port;
    port.addEventListener("change", () => store("mcp", "port", parseInt(port.value, 10) || 0, showAccess));
    row(ai, "Port", "Used by the desktop app. Agents keep working after a restart because the address stays the same.", port);
    showAccess();

    card.appendChild(body);
  });
}

// renderAIAccess shows how an agent connects.
async function renderAIAccess(box) {
  if (!state.settings.mcp.enabled) {
    box.replaceChildren(el("div", "mcp-hint", "AI access is off — every request is refused."));
    return;
  }
  let info;
  try { info = await api("/api/mcp/info"); } catch (e) {
    box.replaceChildren(el("div", "mcp-hint", explain(e)));
    return;
  }
  const line = (label, value, ...buttons) => {
    const r = el("div", "mcp-line");
    r.appendChild(el("span", "mcp-label", label));
    r.appendChild(el("code", "mcp-value", value));
    r.appendChild(textBtn("Copy", "small ghost", null, () => copyText(value)));
    for (const b of buttons) r.appendChild(b);
    return r;
  };
  const regenerate = textBtn("Regenerate", "small ghost", null, async () => {
    if (!confirm("Regenerate the access token? Agents using the old token lose access immediately.")) return;
    try {
      const res = await api("/api/mcp/token", { method: "POST" });
      state.settings.mcp.token = res.token || "";
      await renderAIAccess(box);
      toast("New token generated");
    } catch (e) { toastError(e); }
  });
  const snippet = (label, config) => {
    const json = JSON.stringify(config, null, 2);
    const d = el("details", "extra");
    d.appendChild(el("summary", null, label));
    d.appendChild(el("pre", "mcp-snippet", json));
    d.appendChild(textBtn("Copy config", "small ghost", null, () => copyText(json, "Configuration copied")));
    return d;
  };
  box.replaceChildren(
    line("Endpoint", info.endpoint),
    line("Access token", info.token, regenerate),
    snippet("Configuration for agents that connect to a URL", {
      mcpServers: { outlookgo: { type: "http", url: info.endpoint, headers: { Authorization: "Bearer " + info.token } } },
    }),
    snippet("Configuration for agents that launch a command", { mcpServers: { outlookgo: { command: "outlookgo", args: ["mcp"] } } }),
    el("div", "mcp-hint", "Tools exposed: " + (info.toolNames || []).join(", ")),
  );
}

/* ---------- accounts ---------- */
// loadAccounts fills the account picker and selects `prefer`, the account in
// use, or the default one.
async function loadAccounts(prefer) {
  const data = await api("/api/accounts");
  state.accounts = data.accounts || [];
  const find = (email) => state.accounts.find((a) => a.email === email);
  state.account = find(prefer) || (state.account && find(state.account.email)) ||
    state.accounts.find((a) => a.default) || state.accounts[0] || null;

  const sel = $("account-select");
  sel.innerHTML = "";
  const option = (value, label) => {
    const o = el("option", null, label);
    o.value = value;
    sel.appendChild(o);
  };
  for (const a of state.accounts) option(a.email, (a.name || a.email) + (a.signedIn ? "" : " (signed out)"));
  option("__add__", "＋ Add account…");
  if (state.accounts.length) option("__manage__", "Manage accounts…");
  showAccount();
}

function showAccount() {
  const badge = $("account-protocol");
  badge.hidden = !state.account;
  if (!state.account) return;
  $("account-select").value = state.account.email;
  $("account-select").title = state.account.email;
  badge.textContent = isGraph() ? "Microsoft 365" : "IMAP/SMTP";
}

function isGraph() { return !!state.account && state.account.protocol === "graph"; }

// useAccount shows another account's mailbox.
async function useAccount(account) {
  // An open message belongs to the other account; what is being written stays.
  if (!overlay.leave) closeOverlay();
  dropListRequests();
  calSeq++;
  state.account = account;
  state.folder = "inbox";
  state.folders = [];
  state.messages = []; // also when the calendar is shown now
  state.nextCursor = "";
  state.calEvents = [];
  state.calSyncedAt = null;
  clearSearch();
  clearSelection();
  showAccount();
  renderChips();
  renderMessages();
  setView(state.view, { reset: true });
  await loadFolders().catch(() => { /* the list explains what is wrong */ });
}

function openManageAccounts() {
  openOverlay((card) => {
    sheetHead(card, "Accounts");
    const body = el("div", "sheet-body");
    for (const a of state.accounts) {
      const row = el("div", "manage-row");
      row.appendChild(avatar(a.name, a.email));
      const main = el("div", "manage-main");
      main.appendChild(el("div", "manage-name", a.name || a.email));
      main.appendChild(el("div", "manage-email",
        `${a.email} · ${a.protocol === "graph" ? "Microsoft 365" : "IMAP"}${a.default ? " · default" : ""}${a.signedIn ? "" : " · signed out"}`));
      row.appendChild(main);

      if (!a.signedIn) row.appendChild(textBtn("Sign in", "small primary", "key", () => { closeOverlay(); showLogin(a); }));
      if (!a.default) {
        row.appendChild(textBtn("Make default", "small ghost", "check", async () => {
          try {
            await sendJSON("POST", "/api/auth/default", { email: a.email });
            await loadAccounts();
            toast("Default account updated");
            openManageAccounts();
          } catch (e) { toastError(e); }
        }));
      }
      row.appendChild(textBtn("Sign out", "small danger", "logout", async () => {
        if (!confirm(`Sign out and remove ${a.email} from this app? Your mailbox itself is not changed.`)) return;
        try {
          await sendJSON("POST", "/api/auth/logout", { email: a.email });
          const current = state.account && state.account.email === a.email;
          closeOverlay();
          await loadAccounts();
          toast("Signed out");
          if (!state.accounts.length) showLogin();
          else if (current) await useAccount(state.account);
        } catch (e) { toastError(e); }
      }));
      body.appendChild(row);
    }
    body.appendChild(textBtn("Add account", "primary", "plus", () => { closeOverlay(); showLogin(); }));
    card.appendChild(body);
  });
}
