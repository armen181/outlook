"use strict";

/* ---------- folders ---------- */
// systemFolders are mailbox plumbing that only adds noise to the chip row.
const systemFolders = new Set(["conflicts", "localfailures", "serverfailures", "syncissues", "conversationhistory", "quickstepsettings", "rsssubscriptions", "scheduled"]);
const folderIcons = { inbox: "mail", drafts: "edit", sentitems: "send", deleteditems: "trash", archive: "archive", junkemail: "alert" };

function folderKey(f) {
  return (f.wellKnownName || f.name || "").toLowerCase().replace(/ /g, "");
}

function visibleFolders() {
  return state.folders.filter((f) => !systemFolders.has(folderKey(f)));
}

function isFolder(f, id) { return f.id === id || (id === "inbox" && folderKey(f) === "inbox"); }
function isCurrentFolder(f) { return isFolder(f, state.folder); }
function currentFolder() { return state.folders.find(isCurrentFolder); }

// listPlace is where the listed messages are. An open message keeps its own
// `account` and `folder`: the list may show something else by now.
function listPlace() { return { account: state.account.email, folder: state.folder }; }

async function loadFolders(force) {
  const account = state.account;
  if (!account) return;
  const data = await api(`/api/mail/folders?${q({ account: account.email, refresh: force ? 1 : "" })}`);
  if (account !== state.account) return;
  state.folders = data.folders || [];
  if (state.folder !== "inbox" && !currentFolder()) {
    state.folder = "inbox"; // the folder was removed elsewhere
    loadMessages({ reset: true });
  }
  renderChips();
}

function renderChips() {
  const wrap = $("folder-chips");
  const left = wrap.scrollLeft;
  wrap.replaceChildren(...visibleFolders().map((f) => {
    const key = folderKey(f);
    const on = isCurrentFolder(f);
    const c = el("button", "chip" + (on ? " active" : ""));
    c.type = "button";
    c.title = f.unreadCount > 0 ? `${f.name} — ${f.unreadCount} unread` : f.name;
    if (folderIcons[key]) c.appendChild(icon(folderIcons[key]));
    c.appendChild(el("span", null, f.name));
    if (f.unreadCount > 0) c.appendChild(el("span", "count", String(f.unreadCount)));
    c.setAttribute("aria-pressed", String(on));
    c.addEventListener("click", () => openFolder(key === "inbox" ? "inbox" : f.id));
    return c;
  }));
  wrap.scrollLeft = left;
}

function openFolder(folder) {
  state.folder = folder;
  clearSearch();
  renderChips();
  loadMessages({ reset: true });
}

function clearSearch() {
  state.search = "";
  $("search-input").value = "";
}

/* ---------- message list ---------- */
const PAGE_SIZE = 60;
let listSeq = 0; // the newest request; older answers are dropped
let listBusy = false; // a load the user is waiting for
let listChanges = 0; // counts the changes made here, see loadMessages

function setListBusy(busy) {
  listBusy = busy;
  $("mail-loading").hidden = !busy || state.messages.length > 0;
  $("message-list").classList.toggle("busy", busy && state.messages.length > 0);
}

// dropListRequests ignores the answers that are still to come.
function dropListRequests() {
  listSeq++;
  setListBusy(false);
}

function listQuery(extra) {
  return `/api/mail/messages?${q(Object.assign({
    account: state.account.email,
    folder: state.folder,
    unread: state.unreadOnly ? 1 : "",
    search: state.search,
    top: PAGE_SIZE,
  }, extra))}`;
}

// loadMessages loads the first page. With `reset` the old list disappears at
// once (another folder); `force` skips the cache; `silent` updates the list in
// the background and keeps position and loaded pages.
async function loadMessages(opts) {
  const { reset, force, silent } = opts || {};
  if (!state.account || (silent && listBusy)) return false;
  const seq = ++listSeq;
  if (reset) {
    state.messages = [];
    state.nextCursor = "";
    state.cursorStale = state.pagesStale = false;
    clearSelection();
    renderMessages();
    $("message-list").scrollTop = 0;
    showMailStatus("");
  }
  if (!silent) {
    setListBusy(true);
    $("mail-empty").hidden = true;
  }
  const changes = listChanges;
  try {
    const data = await api(listQuery({ refresh: force || silent ? 1 : "" }));
    if (seq !== listSeq) return false;
    // Messages were changed meanwhile, which the answer may not know yet.
    if (changes !== listChanges) {
      if (silent) return loadMessages({ silent });
      setTimeout(() => { if (seq === listSeq) loadMessages({ silent: true }); });
    }
    const changed = applyFirstPage(data, silent);
    state.listLoadedAt = Date.now();
    renderMessages();
    renderEmpty();
    if (data.stale) showStale(data);
    else showMailStatus("");
    if (silent && changed) loadFolders(true).catch(() => {});
    return true;
  } catch (e) {
    if (seq !== listSeq) return false;
    if (state.messages.length) showMailStatus("Could not refresh. " + explain(e), isSignedOut(e.message));
    else renderEmpty(e);
    return false;
  } finally {
    if (seq === listSeq) setListBusy(false);
  }
}

// applyFirstPage replaces the start of the list and reports whether it
// differs. Messages loaded from later pages are kept when `keep` is set.
function applyFirstPage(data, keep) {
  const fresh = data.messages || [];
  const old = state.messages;
  const mark = (list) => list.map((m) => m.id + m.read).join();
  const changed = mark(fresh) !== mark(old.slice(0, fresh.length));
  let list = fresh;
  if (keep && data.next && fresh.length) {
    // What follows the last message both lists have was not asked for again.
    const ids = new Set(fresh.map((m) => m.id));
    let rest = old.length;
    while (rest > 0 && !ids.has(old[rest - 1].id)) rest--;
    if (rest) list = fresh.concat(old.slice(rest));
  }
  state.messages = list;
  const listed = new Set(list.map((m) => m.id));
  for (const id of state.selected) if (!listed.has(id)) state.selected.delete(id);
  renderSelection();
  if (!keep || changed || state.cursorStale || !data.next) {
    // Pages shift when messages come or go: walk them again from the start.
    state.nextCursor = data.next || "";
    state.pagesStale = !!keep;
    state.cursorStale = false;
  }
  return changed;
}

// loadMore appends the next page when the list is scrolled to the end.
async function loadMore() {
  if (!state.nextCursor || state.loadingMore || listBusy) return;
  state.loadingMore = true;
  $("list-loading").hidden = false;
  try {
    if (state.cursorStale && !(await loadMessages({ silent: true }))) return;
    const seq = listSeq;
    for (let added = 0; !added && state.nextCursor;) {
      const data = await api(listQuery({ cursor: state.nextCursor, refresh: state.pagesStale ? 1 : "" }));
      if (seq !== listSeq) return;
      const known = new Set(state.messages.map((m) => m.id));
      const more = (data.messages || []).filter((m) => !known.has(m.id));
      added = more.length;
      state.nextCursor = data.next || "";
      state.messages = state.messages.concat(more);
    }
    renderMessages();
  } catch (e) {
    toastError(e);
  } finally {
    state.loadingMore = false;
    $("list-loading").hidden = true;
  }
}

const listRows = new Map(); // message ID → {row, sig}

// renderMessages brings the rows in line with state.messages. Unchanged rows
// are left alone, so refreshing costs next to nothing.
function renderMessages() {
  const list = $("message-list");
  const box = list.getBoundingClientRect();
  const hit = list.scrollTop > 0 && document.elementFromPoint(box.left + 20, box.top + 2);
  const anchor = hit && hit.closest("#message-list .row");
  const anchorTop = anchor ? anchor.getBoundingClientRect().top : 0;

  const ids = new Set(state.messages.map((m) => m.id));
  for (const [id, { row }] of listRows) {
    if (!ids.has(id)) { row.remove(); listRows.delete(id); }
  }
  let next = list.firstElementChild;
  for (const m of state.messages) {
    const sig = [m.read, m.hasAttachments, rowPerson(m).label, m.subject, m.preview, fmtListTime(m.date)].join("\n");
    let entry = listRows.get(m.id);
    if (!entry || entry.sig !== sig) {
      const row = messageRow(m);
      if (entry) {
        const focused = entry.row === document.activeElement;
        if (next === entry.row) next = row;
        entry.row.replaceWith(row);
        if (focused) row.focus({ preventScroll: true });
      }
      entry = { row, sig };
      listRows.set(m.id, entry);
    }
    if (entry.row === next) next = next.nextElementSibling;
    else list.insertBefore(entry.row, next);
  }
  // The first visible message stays where it is, also when its row is new.
  const same = anchor && listRows.get(anchor.dataset.id);
  if (same) list.scrollTop += same.row.getBoundingClientRect().top - anchorTop;
}

// rowPerson returns who a row is about: the sender or, for mail the user sent,
// the recipients.
function rowPerson(m) {
  const own = !!m.from && !!state.account && m.from.toLowerCase() === state.account.email.toLowerCase();
  if (m.to && (own || ["sentitems", "drafts"].includes(folderKey(currentFolder() || {})))) return { label: "To: " + m.to, name: m.to, seed: m.to };
  return { label: m.fromName || m.from || "(unknown)", name: m.fromName, seed: m.from };
}

function messageRow(m) {
  const person = rowPerson(m), sender = person.label;
  const row = el("div", "row" + (m.read ? "" : " unread") + (state.selected.has(m.id) ? " selected" : ""));
  row.dataset.id = m.id;
  row.tabIndex = 0;
  row.setAttribute("role", "button");
  row.setAttribute("aria-label", `${m.read ? "" : "Unread. "}${sender} — ${m.subject || "no subject"}`);
  const face = avatar(person.name, person.seed);
  face.title = "Select";
  row.appendChild(face);
  const main = el("div", "row-main");
  const top = el("div", "row-top");
  top.appendChild(el("div", "row-sender", sender));
  if (m.hasAttachments) top.appendChild(icon("paperclip", "clip"));
  top.appendChild(el("div", "row-time", fmtListTime(m.date)));
  main.appendChild(top);
  main.appendChild(el("div", "row-subject", m.subject || "(no subject)"));
  if (m.preview) main.appendChild(el("div", "row-preview", m.preview));
  row.appendChild(main);
  return row;
}

// renderEmpty explains an empty list and offers the way out.
function renderEmpty(error) {
  const box = $("mail-empty");
  box.hidden = state.messages.length > 0;
  if (!box.hidden) {
    const show = (iconName, title, text, label, run) => {
      const face = el("div", "empty-icon");
      face.appendChild(icon(iconName));
      box.replaceChildren(face, el("div", "empty-title", title), el("div", "empty-sub", text));
      if (label) box.appendChild(textBtn(label, "small", null, run));
    };
    if (error && isSignedOut(error.message)) {
      show("key", "Please sign in again", explain(error), "Sign in", () => showLogin(state.account));
    } else if (error) {
      show("alert", "Messages could not be loaded", explain(error), "Try again", () => { loadMessages(); loadFolders().catch(() => {}); });
    } else if (state.search) {
      show("search", "No matches", `Nothing was found for “${state.search}”.`, "Clear search", () => { clearSearch(); loadMessages({ reset: true }); });
    } else if (state.unreadOnly) {
      show("check", "All caught up", "There are no unread messages in this folder.", "Show all messages", () => $("unread-toggle").click());
    } else {
      show("inbox", "This folder is empty", "New messages appear here automatically.");
    }
  }
}

function showMailStatus(text, signedOut) {
  const bar = $("mail-status");
  bar.hidden = !text;
  if (!text) return;
  bar.replaceChildren(icon("alert"), el("span", null, text), signedOut
    ? textBtn("Sign in", "small ghost", null, () => showLogin(state.account))
    : textBtn("Try again", "small ghost", null, () => loadMessages({ silent: true })));
}

// showStale tells why stored messages are shown.
function showStale(data) {
  const from = `showing messages from ${fmtListTime(data.syncedAt)}.`;
  if (isSignedOut(data.error)) showMailStatus("Your sign-in has expired — " + from, true);
  else if (!data.error || isOffline(data.error)) showMailStatus("Offline — " + from);
  else showMailStatus(`Could not refresh — ${from} ${data.error}`);
}

let mailRefreshTimer = null;

function scheduleMailRefresh() {
  clearInterval(mailRefreshTimer);
  mailRefreshTimer = setInterval(autoRefresh, (state.settings.mail.refreshSeconds || 60) * 1000);
}

// autoRefresh looks for new mail while somebody can see the list.
function autoRefresh() {
  if (document.hidden || !state.account || state.view !== "mail" || state.search || state.loadingMore) return;
  loadMessages({ silent: true });
}

/* ---------- selection ---------- */
function selectedIDs() {
  return state.messages.filter((m) => state.selected.has(m.id)).map((m) => m.id);
}

// selectRow toggles one message, or adds everything up to it.
function selectRow(id, range) {
  const ids = state.messages.map((m) => m.id);
  const from = ids.indexOf(state.selectAnchor);
  const to = ids.indexOf(id);
  if (range && from >= 0) ids.slice(Math.min(from, to), Math.max(from, to) + 1).forEach((i) => state.selected.add(i));
  else if (!state.selected.delete(id)) state.selected.add(id);
  state.selectAnchor = id;
  renderSelection();
}

function clearSelection() {
  state.selected.clear();
  state.selectAnchor = null;
  renderSelection();
}

function renderSelection() {
  for (const [id, { row }] of listRows) row.classList.toggle("selected", state.selected.has(id));
  const bar = $("selection-bar");
  const n = state.selected.size;
  bar.hidden = n === 0;
  $("mail-toolbar").hidden = n > 0;
  if (!n) return;
  const act = (iconName, title, fn, cls) => {
    const b = iconBtn(iconName, title, cls);
    b.addEventListener("click", fn);
    return b;
  };
  bar.replaceChildren(
    act("close", "Clear selection (Esc)", clearSelection),
    el("span", "selection-count", `${n} selected`),
    act("mail-open", "Mark as read", () => doAction("read", selectedIDs())),
    act("mail-unread", "Mark as unread", () => doAction("unread", selectedIDs())),
    act("folder", "Move to folder", () => openMovePicker(selectedIDs())),
    act("archive", "Archive", () => doAction("archive", selectedIDs())),
    act("trash", "Delete", () => deleteMessages(selectedIDs()), "danger"),
  );
}

/* ---------- actions ---------- */
const ACTION_DONE = { read: "Marked as read", unread: "Marked as unread", archive: "Archived", move: "Moved", delete: "Deleted", junk: "Moved to junk" };

// doAction changes messages. The list shows the result at once and takes it
// back if the server refuses. The messages are in the list, or `at` another
// {account, folder}; `dest` is where they go, and `quiet` leaves out the toast.
async function doAction(action, ids, opts) {
  if (!ids.length) return false;
  const { at, dest, quiet } = opts || {};
  const { account, folder } = at || listPlace();
  const listed = account === state.account.email && folder === state.folder;
  const view = () => [state.account && state.account.email, state.folder, state.search, state.unreadOnly].join("\n");
  const shown = view();
  const before = state.messages;
  const hit = new Set(listed ? ids : []);
  const isFlag = action === "read" || action === "unread";
  const setRead = (value) => (m) => (hit.has(m.id) ? Object.assign({}, m, { read: value(m) }) : m);
  const changed = before.filter((m) => hit.has(m.id));
  const unread = changed.filter((m) => !m.read).length;
  const countBy = action === "unread" ? changed.length - unread : -unread;

  state.messages = isFlag ? before.map(setRead(() => action === "read")) : before.filter((m) => !hit.has(m.id));
  hit.forEach((id) => state.selected.delete(id));
  listChanges++;
  addUnread(folder, countBy);
  renderSelection();
  renderMessages();
  if (!isFlag) renderEmpty();
  try {
    await sendJSON("POST", "/api/mail/action", { account, folder, ids, action, dest: dest || "" });
  } catch (e) {
    if (shown === view()) {
      const was = new Map(changed.map((m) => [m.id, m.read]));
      state.messages = isFlag ? state.messages.map(setRead((m) => (was.has(m.id) ? was.get(m.id) : m.read))) : putBack(changed, before);
      addUnread(folder, -countBy);
      renderMessages();
      renderEmpty();
      if (ids.length > 1) loadMessages({ silent: true }); // some may have been changed
    }
    if (!quiet) toastError(e);
    return false;
  } finally {
    listChanges++;
  }
  if (!quiet) toast(ACTION_DONE[action] + (ids.length > 1 ? ` (${ids.length})` : ""));
  if (listed && shown === view() && (!isFlag || state.unreadOnly)) {
    state.cursorStale = true; // the next pages begin earlier now
    if (!isFlag && state.messages.length < 20) loadMore();
  }
  if (!isFlag || !listed) loadFolders().catch(() => {});
  return true;
}

// putBack inserts removed messages where they were.
function putBack(removed, before) {
  const list = state.messages.slice();
  for (const m of removed.slice().reverse()) {
    if (list.some((x) => x.id === m.id)) continue;
    const later = new Set(before.slice(before.indexOf(m) + 1).map((x) => x.id));
    const at = list.findIndex((x) => later.has(x.id));
    list.splice(at < 0 ? list.length : at, 0, m);
  }
  return list;
}

function addUnread(folder, n) {
  const f = state.folders.find((x) => x.id === folder || (folder === "inbox" && folderKey(x) === "inbox"));
  if (!f || !n) return;
  f.unreadCount = Math.max(0, f.unreadCount + n);
  renderChips();
}

// deleteMessages moves messages to Deleted Items; from there they are removed
// for good. It returns false when the user changes their mind.
function deleteMessages(ids, at) {
  const what = ids.length > 1 ? `these ${ids.length} messages` : "this message";
  const trash = state.folders.find((f) => folderKey(f) === "deleteditems");
  // Without a trash folder an IMAP server can only delete for good.
  const permanent = trash ? isFolder(trash, (at || listPlace()).folder) : !isGraph() && state.folders.length > 0;
  if (permanent && !confirm(`Delete ${what} permanently? This cannot be undone.`)) return false;
  if (!permanent && state.settings.mail.confirmDelete && !confirm(`Move ${what} to Deleted Items?`)) return false;
  doAction("delete", ids, { at, dest: permanent ? "permanent" : "" });
  return true;
}

function openMovePicker(ids, at) {
  const { account, folder } = at || listPlace();
  openOverlay((card) => {
    sheetHead(card, ids.length > 1 ? `Move ${ids.length} messages to` : "Move to folder");
    const body = el("div", "sheet-body");
    const filter = el("input", "picker-filter");
    filter.type = "search";
    filter.placeholder = "Find a folder";
    filter.setAttribute("aria-label", "Find a folder");
    body.appendChild(filter);
    const items = visibleFolders().filter((f) => !isFolder(f, folder)).map((f) => {
      const item = el("button", "attach-item");
      item.type = "button";
      item.appendChild(icon(folderIcons[folderKey(f)] || "folder"));
      item.appendChild(el("span", "attach-name", f.name));
      item.addEventListener("click", () => { closeOverlay(); doAction("move", ids, { at: { account, folder }, dest: f.id }); });
      body.appendChild(item);
      return item;
    });
    const shown = () => items.filter((i) => !i.hidden);
    filter.addEventListener("input", () => {
      const text = filter.value.trim().toLowerCase();
      for (const i of items) i.hidden = !i.textContent.toLowerCase().includes(text);
    });
    body.addEventListener("keydown", (e) => {
      const stops = [filter, ...shown()];
      const at = stops.indexOf(document.activeElement);
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        (stops[at + (e.key === "ArrowDown" ? 1 : -1)] || document.activeElement).focus();
      } else if (e.key === "Enter" && document.activeElement === filter && shown()[0]) {
        e.preventDefault();
        shown()[0].click();
      }
    });
    card.appendChild(body);
    filter.focus();
  });
}

/* ---------- reading ---------- */
async function openMessage(id, at) {
  if (!state.account) return;
  const { account, folder } = at || listPlace();
  const seq = openOverlay((card) => {
    sheetHead(card, "Message");
    const body = el("div", "sheet-body");
    body.appendChild(el("div", "loading")).appendChild(el("div", "spinner"));
    card.appendChild(body);
  }, { sameWindow: true });
  if (!seq) return;
  state.selectedMessage = { id, loading: true };
  try {
    const d = await api(`/api/mail/message?${q({ account, folder, id })}`);
    if (!overlayIs(seq)) return; // closed meanwhile
    // The list is newer than a stored message: it may be unread again.
    const listed = account === state.account.email && folder === state.folder && state.messages.find((m) => m.id === id);
    Object.assign(d, { account, folder, read: listed ? listed.read : d.read });
    const markRead = !d.read && state.settings.mail.markReadOnOpen;
    if (markRead) d.read = true;
    renderMessageSheet(d);
    if (markRead) doAction("read", [id], { at: d, quiet: true }).then((done) => { if (!done) d.read = false; });
  } catch (e) {
    if (!overlayIs(seq)) return;
    const box = el("div", "empty");
    box.appendChild(el("div", "empty-title", "The message could not be loaded"));
    box.appendChild(el("div", "empty-sub", explain(e)));
    box.appendChild(textBtn("Try again", "small", "refresh", () => openMessage(id, { account, folder })));
    document.querySelector("#overlay-card .sheet-body").replaceChildren(box);
  }
}

// neighbour returns the ID of the next (+1) or previous (-1) message.
function neighbour(id, step) {
  const at = state.messages.findIndex((m) => m.id === id);
  if (at < 0) return null;
  if (at + step >= state.messages.length - 3) loadMore();
  const m = state.messages[at + step];
  return m ? m.id : null;
}

function openNeighbour(step) {
  const id = state.selectedMessage && neighbour(state.selectedMessage.id, step);
  if (id) openMessage(id);
}

function renderMessageSheet(d) {
  openOverlay((card) => {
    const back = iconBtn("back", "Back (Esc)");
    back.addEventListener("click", () => closeOverlay());
    sheetHead(card, d.subject || "(no subject)").prepend(back);

    // Action bar: grouped, roomy targets, thin dividers between groups.
    const bar = el("div", "sheet-actionbar");
    const act = (name, title, fn, cls) => {
      const b = iconBtn(name, title, cls);
      b.addEventListener("click", fn);
      bar.appendChild(b);
      return b;
    };
    act("reply", "Reply (R)", () => openCompose("reply", d, false));
    act("reply-all", "Reply all (A)", () => openCompose("reply", d, true));
    act("forward", "Forward (F)", () => openCompose("forward", d, false));
    bar.appendChild(el("div", "divider"));
    act(d.read ? "mail-unread" : "mail-open", d.read ? "Mark as unread" : "Mark as read", () => messageAction(d, d.read ? "unread" : "read"));
    act("folder", "Move to folder (V)", () => openMovePicker([d.id], d));
    bar.appendChild(el("div", "divider"));
    act("archive", "Archive (E)", () => messageAction(d, "archive"));
    act("trash", "Delete (Del)", () => messageAction(d, "delete"), "danger");
    bar.appendChild(el("div", "spacer"));
    act("chevron-left", "Previous message (←)", () => openNeighbour(-1)).disabled = !neighbour(d.id, -1);
    act("chevron-right", "Next message (→)", () => openNeighbour(1)).disabled = !neighbour(d.id, 1);
    if (d.webLink) act("external", "Open in Outlook", () => window.open(d.webLink, "_blank", "noopener"));
    card.appendChild(bar);

    const body = el("div", "sheet-body msg-body");
    const from = parseAddress(d.from);
    const meta = el("div", "msg-meta");
    meta.appendChild(avatar(from.name, from.address));
    const mm = el("div", "msg-meta-main");
    const sender = el("div", "msg-from", from.name || from.address || "(unknown sender)");
    if (from.name) sender.appendChild(el("span", "msg-from-addr", from.address));
    mm.appendChild(sender);
    const addr = el("div", "msg-addr");
    for (const [label, value] of [["To ", d.to || "-"], ["Cc ", d.cc]]) {
      if (!value) continue;
      const line = el("div");
      line.appendChild(el("span", "label", label));
      line.appendChild(document.createTextNode(value));
      addr.appendChild(line);
    }
    mm.appendChild(addr);
    meta.appendChild(mm);
    meta.appendChild(el("div", "msg-date", fmtFull(d.date)));
    body.appendChild(meta);
    body.appendChild(el("h2", "msg-subject", d.subject || "(no subject)"));
    if (d.stale) body.appendChild(el("div", "notice", "You are offline. This is the copy stored on this computer."));
    showBody(body, d, state.settings.mail.loadRemoteImages);
    showAttachments(body, d);
    card.appendChild(body);
  }, { sameWindow: true });
  state.selectedMessage = d;
}

// messageAction changes the open message and returns to the list.
function messageAction(d, action) {
  const next = neighbour(d.id, 1) || neighbour(d.id, -1);
  if (action === "delete" && !deleteMessages([d.id], d)) return;
  if (action !== "delete") doAction(action, [d.id], { at: d });
  closeOverlay();
  if (!listRows.has(d.id)) focusRow(next); // the row that had the focus is gone
}

function focusRow(id) {
  const entry = listRows.get(id);
  if (entry) entry.row.focus();
}

const REMOTE_PICTURE = /<[a-z][^>]*\s(?:src|srcset|background|poster)\s*=\s*["']?\s*(?:https?:)?\/\/|url\(\s*["']?\s*(?:https?:)?\/\//i;

// showBody displays the message text, with an offer to load pictures that
// would tell the sender about it.
function showBody(parent, d, remote) {
  if (!d.html) {
    parent.appendChild(el("div", "msg-body-text", d.text || "(no content)"));
    return;
  }
  const frame = messageFrame(d, remote);
  if (!remote && REMOTE_PICTURE.test(d.html)) {
    const notice = el("div", "notice");
    notice.appendChild(icon("image"));
    notice.appendChild(el("span", null, "Pictures from the internet were not loaded, because they tell the sender that you read the message."));
    notice.appendChild(textBtn("Show pictures", "small ghost", null, () => {
      notice.remove();
      parent.querySelector(".msg-body-html, .msg-body-text").replaceWith(messageFrame(d, true));
    }));
    parent.appendChild(notice);
  }
  parent.appendChild(frame);
}

// LINK_TARGET finds where a sender wants a link to open: inside this window
// nothing would happen.
const LINK_TARGET = /(<(?:a|area)\b[^>]*?)\starget\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi;

// messageFrame renders a message from a blob URL inside a sandboxed frame:
// no scripts, no forms, and links open in the browser. WebKitGTK does not
// reliably render srcdoc frames, so blob: is used (see the CSP).
function messageFrame(d, remote) {
  const frame = el("iframe", "msg-body-html");
  frame.title = "Message text";
  frame.setAttribute("sandbox", "allow-popups allow-popups-to-escape-sandbox");
  frame.setAttribute("referrerpolicy", "no-referrer");
  frame.dataset.remote = remote ? "allowed" : "blocked";
  const doc = `<!doctype html><html><head><meta charset="utf-8">` +
    `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data: cid:${remote ? " https: http:" : ""}; style-src 'unsafe-inline'; font-src data:">` +
    `<base target="_blank"><style>body{font:14px/1.5 -apple-system,'Segoe UI',Roboto,sans-serif;margin:0;padding:10px 12px;color:#1a1d21;word-wrap:break-word}` +
    `img{max-width:100%;height:auto}table{max-width:100%}a{color:#0F6CBD}</style></head><body>${d.html.replace(LINK_TARGET, "$1")}</body></html>`;
  const url = URL.createObjectURL(new Blob([doc], { type: "text/html" }));
  let loaded = false;
  frame.addEventListener("load", () => { loaded = true; URL.revokeObjectURL(url); });
  frame.src = url;
  // If the engine refuses to render the frame, show the plain text instead of
  // an empty white pane. Slow pictures are not a refusal.
  setTimeout(() => {
    if (loaded || (remote && frame.isConnected)) return;
    URL.revokeObjectURL(url);
    if (frame.isConnected) frame.replaceWith(el("div", "msg-body-text", plainText(d.html, d.text) || "(no content)"));
  }, 4000);
  return frame;
}

function showAttachments(parent, d) {
  if (d.attachmentsError) {
    const notice = el("div", "notice");
    notice.appendChild(icon("alert"));
    notice.appendChild(el("span", null, "This message has attachments, but they could not be listed."));
    notice.appendChild(textBtn("Try again", "small ghost", null, () => openMessage(d.id, d)));
    parent.appendChild(notice);
    return;
  }
  // Pictures inside the text are visible there.
  const files = (d.attachments || []).filter((a) => !(a.inline && d.html));
  if (!files.length) return;
  const box = el("div", "msg-attachments");
  const head = el("h4");
  head.appendChild(icon("paperclip"));
  head.appendChild(document.createTextNode(`Attachments (${files.length})`));
  box.appendChild(head);
  for (const a of files) {
    const item = el("button", "attach-item");
    item.type = "button";
    item.title = `Save ${a.name || "attachment"}`;
    item.appendChild(icon("paperclip"));
    item.appendChild(el("span", "attach-name", a.name || "attachment"));
    item.appendChild(el("span", "attach-size", fmtSize(a.size)));
    item.appendChild(icon("download", "dl"));
    item.addEventListener("click", async () => {
      item.disabled = true;
      try { await saveAttachment(d, a); } catch (e) { toastError(e); }
      item.disabled = false;
    });
    box.appendChild(item);
  }
  parent.appendChild(box);
}

async function saveAttachment(d, a) {
  const ref = { account: d.account, folder: d.folder, id: d.id, attId: a.id, name: a.name || "attachment" };
  if (EMBEDDED) {
    // The app window has no download manager; the program saves the file.
    const saved = await sendJSON("POST", "/api/mail/attachment/save", ref);
    toast(`Saved ${saved.name} in ${saved.dir.split("/").pop()}`, false, {
      label: "Show folder",
      run: () => api("/api/downloads/open", { method: "POST" }).catch(toastError),
    });
    return;
  }
  const res = await request(`/api/mail/attachment?${q(ref)}`);
  const link = el("a");
  link.href = URL.createObjectURL(await res.blob());
  link.download = ref.name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 60000);
}
