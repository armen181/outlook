// Several accounts, slow answers and things that happen at the same time: what
// is on the screen and what is sent must always belong together.
(async () => {
  const { sleep, until, eq, ok, all, one, button, press, row, toastText, open, calls, setRig, sent, test, finish } = uiTools();
  const [alice, carol, dave] = ["alice@example.com", "carol@example.com", "dave@imap.example"].map((e) => state.accounts.find((a) => a.email === e));
  const chip = (name) => all("#folder-chips .chip").find((c) => c.textContent.includes(name));
  const home = async () => {
    if (state.account !== alice || state.folder !== "inbox" || state.view !== "mail") {
      await useAccount(alice);
      if (state.view !== "mail") setView("mail");
    }
    await until("inbox", () => row("m1") && chip("Projects"));
  };
  // hold delays the matching requests until the returned function is called.
  const hold = (part, reply) => {
    const waiting = [];
    setRig((c) => (c.path.includes(part) ? { wait: new Promise((r) => waiting.push(r)), reply } : null));
    const release = () => { setRig(null); waiting.forEach((r) => r()); };
    release.asked = () => waiting.length;
    return release;
  };
  const message = (id, more) => ({ id, subject: "Subject " + id, from: "x@example.com", date: "2026-02-03T04:05:06Z", read: true, ...more });
  const drop = (editor, type, html, files) => {
    const e = new Event(type, { bubbles: true, cancelable: true });
    const data = { types: files ? ["Files"] : ["text/html"], items: html ? [{ type: "text/html" }] : [], files: files || [], getData: (t) => (t === "text/html" ? html || "" : "") };
    Object.defineProperty(e, type === "paste" ? "clipboardData" : "dataTransfer", { value: data });
    editor.dispatchEvent(e);
    return e;
  };

  await until("mail list", () => all("#message-list .row").length >= 40);
  await until("folders", () => chip("Projects"));

  await test("a minimized message stays in its folder", async () => {
    await open("m1");
    button("Minimize").click();
    chip("Projects").click();
    await until("projects", () => row("p1"));
    one(".sheet-title").click();
    calls.length = 0;
    button("Archive").click();
    await until("request", () => sent("/api/mail/action").length);
    const b = sent("/api/mail/action")[0].body;
    eq("request", [b.account, b.folder, b.ids], ["alice@example.com", "inbox", ["m1"]]);
    ok("the list of another folder changed", row("p1"));
  });

  await test("changing the account closes a message, not a text being written", async () => {
    await home();
    await open("m2");
    button("Minimize").click();
    await useAccount(carol);
    ok("message of the other account is still open", one("#overlay").hidden);
    await home();
    openCompose("new");
    one(".compose-editor").innerHTML = "from alice";
    all(".compose-field input")[0].value = "bob@example.com";
    button("Minimize").click();
    await useAccount(carol);
    ok("text is gone", one(".compose-editor"));
    button("Send").click();
    await until("sent", () => sent("/api/mail/send").length);
    eq("sender", sent("/api/mail/send")[0].body.account, "alice@example.com");
    await until("closed", () => one("#overlay").hidden);
  });

  await test("a reply draft belongs to one message", async () => {
    // IMAP numbers messages per folder.
    const msg = (folder) => ({ ...message("5"), account: dave.email, folder, to: "", cc: "", html: "", text: "hi" });
    state.account = dave;
    openCompose("reply", msg("INBOX"), false);
    one(".compose-editor").innerHTML = "private";
    closeOverlay();
    openCompose("reply", msg("Projects"), false);
    eq("other folder", one(".compose-editor").textContent, "");
    closeOverlay();
    openCompose("reply", msg("INBOX"), false);
    eq("same message", one(".compose-editor").textContent, "private");
    closeOverlay(true);
    state.account = alice;
  });

  await test("a finished save closes only its own window", async () => {
    await home();
    openEventForm(null);
    all("#overlay-card input[type=text]")[0].value = "Planning";
    const release = hold("/api/calendar/events", { id: "e9" });
    button("Create").click();
    await until("request", release.asked);
    press("Escape");
    openCompose("new");
    one(".compose-editor").innerHTML = "still typing";
    release();
    await until("saved", () => toastText().includes("Event created"));
    ok("the new message was closed", one(".compose-editor") && one(".compose-editor").textContent === "still typing");
  });

  await test("a message being sent cannot be discarded", async () => {
    openCompose("new");
    all(".compose-field input")[0].value = "bob@example.com";
    all(".compose-field input")[3].value = "Hello";
    const release = hold("/api/mail/send", { ok: true });
    button("Send").click();
    await until("request", release.asked);
    button("Discard").click();
    press("Escape");
    ok("closed while sending", !one("#overlay").hidden);
    release();
    await until("sent", () => toastText().includes("Message sent"));
    ok("closed afterwards", one("#overlay").hidden);
  });

  await test("a draft is saved while typing without a break", async () => {
    openCompose("new");
    for (let i = 0; i < 22; i++) {
      one(".compose-editor").textContent += " word";
      one(".compose-editor").dispatchEvent(new Event("input", { bubbles: true }));
      await sleep(160);
    }
    ok("nothing was saved in 3.5 seconds", Object.keys(localStorage).some((k) => k.startsWith("ogDraft")));
  });

  await test("pasted text brings no pictures from the internet", async () => {
    const { html } = await api("/api/mail/message?account=alice@example.com&folder=inbox&id=m3");
    ok("test message has a picture", html.includes("pixel.png"));
    openCompose("new");
    const editor = one(".compose-editor");
    for (const type of ["paste", "drop"]) {
      editor.innerHTML = "";
      editor.focus();
      ok(type + " is left to the browser", drop(editor, type, html + '<p style="background:url(http://127.0.0.1:1/x.png)">styled</p>').defaultPrevented);
      ok(type + ": " + editor.innerHTML, editor.textContent.includes("Hello") && editor.textContent.includes("styled") && !/<img|url\(/.test(editor.innerHTML));
    }
    for (const type of ["paste", "drop"]) {
      ok(`harmless text: the browser does the ${type}`, !drop(editor, type, "<b>bold</b> <a href='https://example.com'>link</a>").defaultPrevented);
    }
    await sleep(300); // time for a request that must not happen; the test server counts
  });

  await test("late events do not appear under another account", async () => {
    await home();
    const release = hold("/api/calendar?", { events: [{ id: "late", subject: "Late", start: new Date().toISOString(), end: new Date().toISOString() }] });
    setView("calendar");
    await until("request", release.asked);
    await useAccount(dave);
    release();
    await sleep(150);
    eq("events", state.calEvents.length, 0);
  });

  await test("late messages do not appear under another account", async () => {
    await home();
    const release = hold("/api/mail/messages", { messages: [message("late")] });
    loadMessages();
    await until("request", release.asked);
    setView("calendar");
    await useAccount(carol);
    setRig(null);
    release();
    await sleep(150);
    ok("a message of the other account is listed", !state.messages.some((m) => m.id === "late"));
    setView("mail");
    await until("list", () => row("m1"));
  });

  await test("a refresh does not bring back what was just deleted", async () => {
    await home();
    const before = state.messages.slice();
    let first = null;
    setRig((c) => {
      if (!c.path.includes("/api/mail/messages")) return null;
      if (!first) return { wait: new Promise((r) => { first = r; }), reply: { messages: before } };
      return { reply: { messages: before.filter((m) => m.id !== "m9") } };
    });
    const done = loadMessages({ silent: true });
    await until("refresh", () => first);
    await doAction("delete", ["m9"]);
    first();
    await done;
    ok("the message is back", !row("m9"));
    ok("the list is empty", row("m10"));
  });

  await test("a refresh keeps the pages of a folder that is not sorted by date", async () => {
    const list = Array.from({ length: 150 }, (_, i) => message("i" + i, { date: i === 40 ? "2001-01-01T00:00:00Z" : `2026-02-03T04:05:${String(59 - (i % 60)).padStart(2, "0")}Z` }));
    const before = state.messages;
    state.messages = list;
    applyFirstPage({ messages: [message("new"), ...list.slice(1, 59)], next: "2" }, true);
    const ids = state.messages.map((m) => m.id);
    state.messages = before;
    eq("rows", ids.length, 150);
    eq("new, gone, last", [ids[0], ids.includes("i0"), ids[149]], ["new", false, "i149"]);
  });

  await test("reading unread messages does not skip others", async () => {
    await home();
    await loadMessages();
    state.unreadOnly = true;
    await doAction("read", ["m1"]);
    calls.length = 0;
    await loadMore();
    state.unreadOnly = false;
    const asked = calls.filter((c) => c.path.includes("/api/mail/messages"));
    ok("the next page was requested with an outdated position", asked.length && !asked[0].path.includes("cursor="));
    await loadMessages({ reset: true });
  });

  await test("an expired sign-in is not called offline", async () => {
    setRig((c) => (c.path.includes("/api/mail/messages") ? { reply: { messages: [message("m1")], stale: true, syncedAt: new Date().toISOString(), error: "token refresh: invalid_grant" } } : null));
    await loadMessages();
    ok(one("#mail-status").textContent, !one("#mail-status").textContent.includes("Offline"));
    button("Sign in", "#mail-status").click();
    ok("sign-in page", !one("#view-login").hidden);
    one("#l-back").click();
    setRig(null);
    await loadMessages({ reset: true });
  });

  await test("leaving the sign-in page brings the navigation back", async () => {
    showLogin();
    await useAccount(carol);
    ok("tabs", !one(".view-switch").hidden);
    ok("refresh", !one("#refresh-btn").hidden);
  });

  await test("a new account is shown after signing in", async () => {
    await home();
    setRig((c) => (c.path.includes("/api/auth/capture") ? { reply: { status: "complete", email: "carol@example.com" } } : null));
    await finishCapturedLogin("msauth://x");
    eq("account", state.account.email, "carol@example.com");
    await home();
  });

  await test("dates can be typed", async () => {
    openEventForm(null);
    const [from, to] = all("#overlay-card input[type=datetime-local]");
    const type = (input, value) => { input.value = value; input.dispatchEvent(new Event("change", { bubbles: true })); };
    type(from, "2026-03-01T10:00");
    type(to, "2026-03-01T11:30");
    for (const year of ["0002", "0020", "0202", "2027"]) type(from, `${year}-01-15T10:00`);
    eq("end", to.value, "2027-01-15T11:30");
    const allDay = one("#overlay-card input[type=checkbox]");
    allDay.click();
    const days = () => all("#overlay-card input[type=date]");
    eq("all day", days().map((i) => i.value), ["2027-01-15", "2027-01-15"]);
    type(days()[1], "2027-01-17");
    for (const year of ["0002", "2028"]) type(days()[0], `${year}-02-01`);
    eq("last day", days()[1].value, "2028-02-03");
    allDay.click();
    eq("times again", [from.value, to.value], ["2028-02-01T10:00", "2028-02-03T11:30"]);
    // Summer time begins on 14 March 2027 in New York.
    allDay.click();
    type(days()[0], "2027-03-01");
    type(days()[1], "2027-03-20");
    type(days()[0], "2027-03-31");
    eq("over the change to summer time", days()[1].value, "2027-04-19");
  });

  await test("files that were not kept are named", async () => {
    openCompose("new");
    const editor = one(".compose-editor");
    editor.innerHTML = "see attached";
    drop(editor, "drop", "", [new File([new Uint8Array(3 << 20)], "plan.pdf", { type: "application/pdf" })]);
    await until("file", () => one(".compose-attachments").textContent.includes("plan.pdf"));
    editor.dispatchEvent(new Event("input", { bubbles: true }));
    await until("draft", () => Object.keys(localStorage).some((k) => k.startsWith("ogDraft")));
    closeOverlay(true); // as when the page is reloaded
    openCompose("new");
    ok("toast: " + toastText(), toastText().includes("plan.pdf"));
  });

  await test("a message marked unread elsewhere is marked read again", async () => {
    await home();
    setRig((c) => (c.path.includes("/api/mail/message?") ? { reply: { ...message("m12"), read: true, html: "<p>x</p>", attachments: [] } } : null));
    ok("unread in the list", row("m12").classList.contains("unread"));
    await open("m12");
    await until("request", () => sent("/api/mail/action").some((c) => c.body.action === "read"));
  });

  await test("shortcuts work on other keyboard layouts", async () => {
    await open("m4");
    press("ր", { code: "KeyR" });
    await until("reply", () => one(".compose-editor"));
    closeOverlay(true);
    calls.length = 0;
    press("к", { code: "KeyR", ctrlKey: true });
    ok("refresh", calls.some((c) => c.path.includes("refresh=1")));
    await until("loaded", () => !one("#message-list").classList.contains("busy"));
  });

  await test("the keyboard position survives reading", async () => {
    await home();
    row("m14").focus();
    press("Enter");
    await until("read", () => one(".sheet-actionbar") && !row("m14").classList.contains("unread"));
    press("Escape");
    eq("after reading", document.activeElement.dataset.id, "m14");
    press("Enter");
    await until("open", () => one(".sheet-actionbar"));
    press("ArrowRight");
    await until("next", () => state.selectedMessage && state.selectedMessage.id === "m15" && !state.selectedMessage.loading);
    press("Escape");
    eq("after going on", document.activeElement.dataset.id, "m15");
  });

  await test("Tab does not leave an open message", async () => {
    await open("m4");
    const reach = (guard) => {
      guard.focus();
      if (!document.hasFocus()) guard.dispatchEvent(new FocusEvent("focus")); // hidden windows get none
    };
    // Leaving the frame with the message text lands on what follows the dialog.
    reach(one("#overlay").lastElementChild);
    ok("forwards: " + document.activeElement.className, document.activeElement.title.startsWith("Back"));
    reach(one("#overlay").firstElementChild);
    ok("backwards: " + document.activeElement.className, document.activeElement.classList.contains("attach-item"));
  });

  await test("Esc closes a message whose text was clicked", async () => {
    await open("m4");
    ogShell.escape();
    ok("closed while the page sees the key itself", !one("#overlay").hidden);
    one(".msg-body-html").focus();
    eq("focus", document.activeElement.localName, "iframe");
    ogShell.escape();
    ok("still open", one("#overlay").hidden);
  });

  await test("the list of a day stays open while the calendar updates", async () => {
    const at = new Date();
    const event = (subject) => ({ id: "d", subject, start: at.toISOString(), end: new Date(+at + 1800000).toISOString() });
    setRig((c) => (c.path.includes("/api/calendar?") ? { reply: { events: [event("Before")] } } : null));
    state.calView = "month"; state.calMonth = startOfMonth(at);
    setView("calendar");
    await until("event", () => one("#cal-grid").textContent.includes("Before"));
    one(".cal-day.today").click();
    ok("open", !one("#cal-popover").hidden);
    await loadCalendar();
    ok("closed by an update without changes", !one("#cal-popover").hidden);
    setRig((c) => (c.path.includes("/api/calendar?") ? { reply: { events: [event("After")] } } : null));
    await loadCalendar();
    ok("shows the new title", !one("#cal-popover").hidden && one("#cal-popover").textContent.includes("After"));
    press("Escape");
  });

  await test("the selection forgets messages that are gone", async () => {
    await home();
    selectRow("m5");
    const rest = state.messages.filter((m) => m.id !== "m5");
    setRig((c) => (c.path.includes("/api/mail/messages") ? { reply: { messages: rest } } : null));
    await loadMessages({ silent: true });
    eq("selected", state.selected.size, 0);
    ok("bar", one("#selection-bar").hidden);
    setRig(null);
    await loadMessages({ reset: true });
  });

  await test("every link opens in the browser", async () => {
    const make = URL.createObjectURL;
    let blob = null;
    URL.createObjectURL = (b) => { blob = b; return make.call(URL, b); };
    messageFrame({ html: `<a href="https://a.example" target="_self">a</a><A class=x TARGET='_top' href="https://b.example">b</A><a target=_parent href="https://c.example">c</a>` }, false);
    URL.createObjectURL = make;
    const doc = new DOMParser().parseFromString(await blob.text(), "text/html");
    eq("targets", Array.from(doc.querySelectorAll("a")).map((a) => [a.getAttribute("href"), a.getAttribute("target")]),
      [["https://a.example", null], ["https://b.example", null], ["https://c.example", null]]);
  });

  await test("a double click does not close the message again", async () => {
    row("m4").click();
    one(".overlay-backdrop").click();
    ok("closed by the second click", !one("#overlay").hidden);
    await until("message", () => one(".sheet-actionbar"));
    await sleep(500);
    one(".overlay-backdrop").click();
    ok("a later click closes", one("#overlay").hidden);
  });

  finish();
})();
