"use strict";

/* ---------- view switching ---------- */
function setView(view, load) {
  state.view = view;
  const mail = view === "mail";
  hideLogin();
  $("view-mail").hidden = !mail;
  $("view-calendar").hidden = mail;
  const fab = $("compose-fab");
  fab.hidden = !mail && !isGraph();
  fab.replaceChildren(icon(mail ? "compose" : "plus"));
  fab.title = mail ? "New message (Ctrl+N)" : "New event (Ctrl+N)";
  fab.setAttribute("aria-label", fab.title);
  // Mail search only makes sense in the mail view.
  $("topbar-search").hidden = !mail;
  for (const b of document.querySelectorAll(".view-tab")) {
    const on = b.dataset.view === view;
    b.classList.toggle("active", on);
    b.setAttribute("aria-selected", String(on));
  }
  renderSyncStatus();
  closeDayPopover();
  if (!mail) loadCalendar();
  else if (load || !state.messages.length) loadMessages(load);
  else autoRefresh();
}

function refresh() {
  if (!state.account) return;
  if (state.view === "calendar") { syncCalendar(); return; }
  loadMessages({ force: true });
  loadFolders(true).catch(() => {});
}

function createNew() {
  if (!state.account) return;
  if (state.view === "calendar") openEventForm(null);
  else openCompose("new");
}

/* ---------- keyboard ---------- */
const SHORTCUTS = [
  ["Everywhere", [
    ["Ctrl+N", "New message, or new event in the calendar"],
    ["Ctrl+F or /", "Search mail"],
    ["Ctrl+R or F5", "Refresh"],
    ["Ctrl+1 / Ctrl+2", "Mail / Calendar"],
    ["Ctrl+,", "Settings"],
    ["Esc", "Close a window, clear the selection"],
  ]],
  ["Message list", [
    ["↑ ↓ or K J", "Move through the list"],
    ["Enter", "Open the message"],
    ["Space", "Select (Shift: extend the selection)"],
    ["Ctrl+A", "Select all loaded messages"],
  ]],
  ["Messages, open or selected", [
    ["R / A / F", "Reply / Reply all / Forward"],
    ["E", "Archive"],
    ["Delete", "Delete"],
    ["V", "Move to a folder"],
    ["U", "Mark as read or unread"],
    ["← →", "Previous / next message"],
  ]],
  ["Writing", [["Ctrl+Enter", "Send"], ["Ctrl+B / I / U", "Bold / italic / underlined"]]],
  ["Calendar", [["← →", "Previous / next"], ["T", "Today"], ["M / W", "Month / week"]]],
];

function openShortcuts() {
  openOverlay((card) => {
    sheetHead(card, "Keyboard shortcuts");
    const body = el("div", "sheet-body shortcuts");
    for (const [title, keys] of SHORTCUTS) {
      const sec = el("section");
      sec.appendChild(el("h3", "settings-section-title", title));
      for (const [key, what] of keys) {
        const line = el("div", "shortcut");
        line.append(el("kbd", null, key), el("span", null, what));
        sec.appendChild(line);
      }
      body.appendChild(sec);
    }
    card.appendChild(body);
  });
}

function focusSearch() {
  if (state.view !== "mail") setView("mail");
  $("search-input").focus();
  $("search-input").select();
}

// shortcutKey names the pressed key. Layouts without Latin letters (Armenian,
// Cyrillic, Greek…) go by the position of the key.
function shortcutKey(e) {
  if (e.key.length !== 1) return e.key;
  const at = /^(?:Key|Digit)(.)$/.exec(e.code || "");
  if (e.key > "~" && at) return at[1].toLowerCase();
  if (e.key > "~" && e.code === "Comma") return ",";
  return e.key.toLowerCase();
}

// onKey handles the shortcuts. It returns true when the key was used.
function onKey(e) {
  const key = shortcutKey(e);
  const typing = !!e.target.closest && !!e.target.closest("input:not([type=checkbox]), textarea, select, [contenteditable=true]");
  const dialog = !$("overlay").hidden && !$("overlay").classList.contains("docked");

  if (e.key === "Escape") {
    if (!$("cal-popover").hidden) closeDayPopover();
    else if (dialog) closeOverlay();
    else if (state.selected.size) clearSelection();
    else if (e.target === $("search-input") && state.search) { clearSearch(); loadMessages({ reset: true }); } else if (typing) e.target.blur();
    else return false;
    return true;
  }
  if (e.ctrlKey || e.metaKey) {
    if (e.altKey || e.shiftKey) return false;
    if (dialog) return key === "r"; // reloading the page would lose what is open
    if (key === "a" && !typing && state.view === "mail" && state.account) {
      state.messages.forEach((m) => state.selected.add(m.id));
      renderSelection();
      return true;
    }
    const run = {
      n: createNew, f: focusSearch, r: refresh, ",": openSettings,
      1: () => setView("mail"), 2: () => setView("calendar"),
    }[key];
    if (!run || (!state.account && key !== ",")) return key === "r";
    run();
    return true;
  }
  if (e.altKey || typing) return false;
  if (key === "F5") { if (!dialog) refresh(); return true; }
  if (e.key === "?") { if (!dialog) openShortcuts(); return true; }
  if (dialog) return messageKey(key);
  if (!state.account) return false;
  if (key === "/") { focusSearch(); return true; }
  return state.view === "mail" ? listKey(key, e) : calendarKey(key, e);
}

// messageKey handles keys while a message is open.
function messageKey(key) {
  const d = state.selectedMessage;
  if (!d || d.loading) return false;
  const run = {
    r: () => openCompose("reply", d, false),
    a: () => openCompose("reply", d, true),
    f: () => openCompose("forward", d, false),
    e: () => messageAction(d, "archive"),
    Delete: () => messageAction(d, "delete"),
    v: () => openMovePicker([d.id], d),
    u: () => messageAction(d, d.read ? "unread" : "read"),
    ArrowLeft: () => openNeighbour(-1), k: () => openNeighbour(-1),
    ArrowRight: () => openNeighbour(1), j: () => openNeighbour(1),
  }[key];
  if (!run) return false;
  run();
  return true;
}

// listKey handles keys in the message list.
function listKey(key, e) {
  const row = document.activeElement.closest("#message-list .row");
  const id = row && row.dataset.id;
  const step = { ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 }[key];
  if (step) {
    const to = id ? neighbour(id, step) : state.messages[0] && state.messages[0].id;
    if (to) focusRow(to);
    if (to && e.shiftKey) { state.selected.add(to); renderSelection(); }
    return true;
  }
  if (key === "Enter" && id) { openMessage(id); return true; }
  if (key === " " && id) { selectRow(id, e.shiftKey); return true; }
  if (e.shiftKey) return false;

  const ids = state.selected.size ? selectedIDs() : id ? [id] : [];
  if (!ids.length) return false;
  const next = neighbour(ids[ids.length - 1], 1) || neighbour(ids[0], -1);
  const m = state.messages.find((x) => x.id === ids[0]);
  if (key === "u") doAction(m.read ? "unread" : "read", ids);
  else if (key === "v") openMovePicker(ids);
  else if (key === "e") doAction("archive", ids);
  else if (key === "Delete") deleteMessages(ids);
  else if (/^[raf]$/.test(key) && ids.length === 1) answer(ids[0], key);
  else return false;
  if (id && !listRows.has(id)) focusRow(next);
  return true;
}

// answer replies to or forwards a message from the list.
async function answer(id, key) {
  await openMessage(id);
  const d = state.selectedMessage;
  if (d && d.id === id && !d.loading) openCompose(key === "f" ? "forward" : "reply", d, key === "a");
}

function calendarKey(key, e) {
  if (e.shiftKey) return false;
  const run = {
    ArrowLeft: () => moveCalendar(-1), ArrowRight: () => moveCalendar(1), t: () => moveCalendar(0),
    m: () => showCalendarView("month"), w: () => showCalendarView("week"),
  }[key];
  if (!run) return false;
  run();
  return true;
}

/* ---------- desktop shell ---------- */
// The native window calls these functions, see cmd/outlookgo-desktop/window.go.
window.ogShell = {
  // canUnload tells whether the hidden page may be discarded to free memory.
  canUnload() {
    if (!$("overlay").hidden || !$("view-login").hidden || settingsWaiting || state.selected.size) return false;
    try {
      sessionStorage.setItem("ogView", JSON.stringify({
        account: state.account && state.account.email, view: state.view, folder: state.folder,
      }));
    } catch (e) { /* the inbox is shown instead */ }
    return true;
  },
  // escape is called for every Esc key: the page does not see it while the
  // frame with the message text has the focus.
  escape() {
    const at = document.activeElement;
    if (at && at.localName === "iframe" && !$("overlay").hidden) closeOverlay();
  },
  openSettings() { openSettings(); },
  async openInbox() {
    if (!state.account || !closeOverlay()) return;
    clearSearch();
    if (state.view !== "mail") setView("mail");
    if (state.folder !== "inbox") openFolder("inbox");
    else loadMessages({ silent: true });
  },
  async openMessage(account, id) {
    if (!(await showAccountFor(account))) return;
    if (state.view !== "mail") setView("mail");
    if (state.folder !== "inbox") openFolder("inbox");
    openMessage(id);
  },
  async openEvent(account, id, start) {
    if (!(await showAccountFor(account))) return;
    const day = parseTime(start);
    if (!isNaN(day)) state.calSelectedDay = day;
    state.calMonth = startOfMonth(state.calSelectedDay);
    state.calWeekStart = startOfWeek(state.calSelectedDay);
    setView("calendar");
    try {
      openEventSheet(await api(`/api/calendar/events?${q({ account: state.account.email, id })}`));
    } catch (e) { toastError(e); }
  },
  // refresh is called after "Sync now" in the tray menu.
  refresh() {
    if (document.hidden) state.listLoadedAt = 0; // done when somebody looks
    else autoRefresh();
  },
};

// showAccountFor closes what is open and switches to an account.
async function showAccountFor(email) {
  if (!closeOverlay()) return false; // unsaved input stays
  const account = state.accounts.find((a) => a.email === email) || state.account;
  if (!account) return false;
  if (state.account !== account) await useAccount(account);
  return true;
}

/* ---------- wiring ---------- */
function bind() {
  $("account-select").addEventListener("change", (e) => {
    const value = e.target.value;
    showAccount(); // the entries that open a dialog are never "selected"
    if (value === "__add__") showLogin();
    else if (value === "__manage__") openManageAccounts();
    else useAccount(state.accounts.find((a) => a.email === value) || state.account);
  });
  for (const b of document.querySelectorAll(".view-tab")) b.addEventListener("click", () => setView(b.dataset.view));
  $("settings-btn").addEventListener("click", openSettings);
  $("refresh-btn").addEventListener("click", refresh);
  $("compose-fab").addEventListener("click", createNew);
  bindLogin();

  // mail
  const list = $("message-list");
  list.addEventListener("click", (e) => {
    const row = e.target.closest(".row");
    if (!row) return;
    if (e.target.closest(".avatar") || e.ctrlKey || e.metaKey || e.shiftKey) selectRow(row.dataset.id, e.shiftKey);
    else openMessage(row.dataset.id);
  });
  // Shift-clicking selects messages, not text.
  list.addEventListener("mousedown", (e) => { if (e.shiftKey) e.preventDefault(); });
  // Infinite scroll: fetch the next page as the list nears its end.
  list.addEventListener("scroll", () => {
    if (list.scrollTop + list.clientHeight >= list.scrollHeight - 600) loadMore();
  }, { passive: true });
  const search = debounce(() => {
    const text = $("search-input").value.trim();
    if (text === state.search || !state.account) return;
    state.search = text;
    clearSelection();
    loadMessages();
  }, 350);
  $("search-input").addEventListener("input", search);
  $("unread-toggle").addEventListener("change", (e) => {
    state.unreadOnly = e.target.checked;
    clearSelection();
    loadMessages();
  });

  // calendar
  $("cal-prev").addEventListener("click", () => moveCalendar(-1));
  $("cal-next").addEventListener("click", () => moveCalendar(1));
  $("cal-today").addEventListener("click", () => moveCalendar(0));
  $("cal-view-month").addEventListener("click", () => showCalendarView("month"));
  $("cal-view-week").addEventListener("click", () => showCalendarView("week"));
  $("new-event-btn").addEventListener("click", () => openEventForm(null));
  document.addEventListener("click", (e) => {
    if ($("cal-popover").contains(e.target) || e.target.closest(".cal-day, .wk-day-head")) return;
    closeDayPopover();
  });

  bindFocusGuards();
  document.querySelector(".overlay-backdrop").addEventListener("click", () => {
    // The second click of a double click on a row lands here.
    if (Date.now() - overlay.openedAt > 400) closeOverlay();
  });
  document.addEventListener("keydown", (e) => {
    if (e.defaultPrevented) return;
    if (e.key === "Tab" && !$("overlay").hidden && !$("overlay").classList.contains("docked")) keepFocusInside(e);
    else if (onKey(e)) e.preventDefault();
  });
  // A file dropped next to the editor must not replace the page. Text may be
  // dragged into the fields.
  for (const type of ["dragover", "drop"]) {
    document.addEventListener(type, (e) => {
      if (hasFiles(e) || !e.target.closest("input, textarea, [contenteditable=true]")) e.preventDefault();
    });
  }

  document.addEventListener("visibilitychange", () => {
    if (document.hidden) return;
    if (state.view === "calendar" && state.account) loadCalendar();
    else if (Date.now() - state.listLoadedAt > state.settings.mail.refreshSeconds * 1000) autoRefresh();
  });
  setInterval(() => { if (!document.hidden && state.view === "calendar" && state.account) loadCalendar(); }, 5 * 60000);
}

function bindLogin() {
  $("l-back").addEventListener("click", backFromLogin);
  $("ltab-ms").addEventListener("click", () => selectLoginTab(false));
  $("ltab-imap").addEventListener("click", () => selectLoginTab(true));
  $("l-client").addEventListener("change", () => { $("l-client-custom-field").hidden = $("l-client").value !== "custom"; });
  // The way that needs the fewest steps here comes first.
  const [first, second] = EMBEDDED ? [$("l-app"), $("l-pkce")] : [$("l-pkce"), $("l-app")];
  first.className = "btn primary";
  second.className = "btn ghost";
  $("l-main-action").prepend(first);
  $("l-other-actions").prepend(second);
  $("l-app").addEventListener("click", startAppLogin);
  $("l-pkce").addEventListener("click", startPKCELogin);
  $("l-device").addEventListener("click", startDeviceLogin);
  $("lform-ms").addEventListener("submit", (e) => { e.preventDefault(); first.click(); });

  for (const id of ["l-cancel", "l-cancel-pkce", "l-cancel-app"]) {
    $(id).addEventListener("click", () => { stopLoginPoll(); showLoginPanel(null); });
  }
  $("l-app-finish").addEventListener("click", () => {
    const url = $("l-app-url").value.trim();
    if (url) finishCapturedLogin(url);
    else toast("Paste the msauth:// address from the browser", true);
  });
  $("l-copy").addEventListener("click", () => copyText($("l-code").textContent.trim(), "Code copied"));
  $("lform-imap").addEventListener("submit", submitIMAPLogin);
  $("li-provider").addEventListener("change", applyProvider);
  $("li-email").addEventListener("change", guessProvider);
}

async function init() {
  bind();
  const params = new URLSearchParams(location.search);
  if (location.search) history.replaceState(null, "", location.pathname);
  try {
    await startSession();
    await Promise.all([loadSettings(), loadAccounts()]);
  } catch (e) {
    showStartupError(e);
    return;
  }
  state.calView = state.settings.calendar.defaultView === "month" ? "month" : "week";
  state.calWeekStart = startOfWeek(state.calSelectedDay);

  // The browser PKCE flow redirects back to "/?login=complete|error".
  const login = params.get("login");
  if (login) toast(login === "complete" ? "Signed in" : "Sign-in failed — try again", login !== "complete");
  // The Android-style flow returns here with the intercepted msauth:// redirect.
  if (params.get("captured")) {
    if (!state.account) showLogin();
    $("mail-loading").hidden = false;
    if (await finishCapturedLogin(params.get("captured"))) return;
  }
  if (!state.account) {
    showLogin();
    if (params.get("settings")) openSettings();
    return;
  }
  openStartView(params);
}

// openStartView shows what the shell asks for, the view from before the page
// was unloaded, or the inbox.
function openStartView(params) {
  let last = null;
  try {
    last = JSON.parse(sessionStorage.getItem("ogView") || "null");
    sessionStorage.removeItem("ogView");
  } catch (e) { /* start with the inbox */ }
  const email = params.get("account") || (last && last.account);
  state.account = state.accounts.find((a) => a.email === email) || state.account;
  showAccount();
  const asked = params.get("open") || params.get("event");
  if (last && !asked) state.folder = last.folder || "inbox";
  setView(last && !asked ? last.view : "mail", { reset: true });
  loadFolders().catch(() => { /* the list explains what is wrong */ });
  if (params.get("settings")) openSettings();
  if (params.get("open")) openMessage(params.get("open"));
  if (params.get("event")) window.ogShell.openEvent(params.get("account"), params.get("event"), params.get("start"));
}

function showStartupError(e) {
  $("mail-loading").hidden = true;
  const box = $("mail-empty");
  box.hidden = false;
  box.replaceChildren(
    el("div", "empty-title", "The app could not start"),
    el("div", "empty-sub", String((e && e.message) || e)),
    textBtn("Try again", "small", "refresh", () => location.reload()),
  );
}

document.addEventListener("DOMContentLoaded", init);
