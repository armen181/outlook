// The everyday use of the page.
(async () => {
  const { sleep, until, eq, ok, all, one, button, press, row, toastText, open, calls, setRig, sent, test, finish } = uiTools();

  await until("mail list", () => all("#message-list .row").length >= 40);

  await test("settings keep every change", async () => {
    openSettings();
    const selects = all("#overlay-card select");
    const theme = selects.find((s) => s.value === "auto" && s.querySelector("[value=dark]"));
    const width = selects.find((s) => s.querySelector("[value=comfortable]"));
    theme.value = "dark"; theme.dispatchEvent(new Event("change"));
    await until("first save", () => sent("/api/settings").length === 1 && toastText().includes("saved"));
    one("#toast").hidden = true;
    width.value = "comfortable"; width.dispatchEvent(new Event("change"));
    await until("second save", () => toastText().includes("saved"));
    const stored = (await api("/api/settings")).settings.appearance;
    eq("stored", [stored.theme, stored.listWidth], ["dark", "comfortable"]);
    theme.value = "auto"; theme.dispatchEvent(new Event("change"));
    await until("third save", () => sent("/api/settings").length === 3);
  });

  await test("AI access shows the real address", async () => {
    openSettings();
    const toggle = all("#overlay-card .settings-row").find((r) => r.textContent.includes("Let AI agents read")).querySelector("input");
    toggle.click();
    const value = await until("endpoint", () => all(".mcp-value").map((e) => e.textContent).find((t) => t.includes("/mcp")));
    ok("endpoint is " + value, value.startsWith("http://127.0.0.1:"));
    ok("token is shown", all(".mcp-value")[1].textContent.length > 20);
    toggle.click();
    await until("switched off", () => one(".mcp-box").textContent.includes("off"));
  });

  await test("opening marks as read", async () => {
    ok("unread before", row("m1").classList.contains("unread"));
    await open("m1");
    await until("read request", () => sent("/api/mail/action").some((c) => c.body.action === "read" && c.body.ids[0] === "m1"));
    await until("row shows it", () => !row("m1").classList.contains("unread"));
    ok("button offers the opposite", button("Mark as unread"));
  });

  await test("pictures from the internet are blocked", async () => {
    await open("m1");
    const show = await until("offer to load them", () => button("Show pictures"));
    const doc = () => fetchBlob(one(".msg-body-html"));
    const fetchBlob = (f) => f.dataset.remote;
    eq("before", doc(), "blocked");
    await sleep(500); // time for a request that must not happen; the test server counts
    show.click();
    eq("after", doc(), "allowed");
    ok("offer is gone", !button("Show pictures"));
    await sleep(500);
  });

  await test("attachment is saved", async () => {
    await open("m1");
    all(".attach-item").find((a) => a.textContent.includes("report.txt")).click();
    await until("confirmation", () => toastText().includes("report.txt"));
    eq("request", sent("/api/mail/attachment/save")[0].body.attId, "a1");
  });

  await test("closing while loading stays closed", async () => {
    let release;
    setRig((c) => (c.path.includes("/api/mail/message?") ? { wait: new Promise((r) => { release = r; }) } : null));
    row("m2").click();
    await until("request", () => release);
    closeOverlay();
    release();
    await sleep(150);
    ok("reopened by itself", one("#overlay").hidden);
  });

  await test("a failed message can be retried", async () => {
    setRig((c) => ({ fail: c.path.includes("/api/mail/message?") }));
    row("m3").click();
    const retry = await until("retry", () => button("Try again"));
    setRig(null);
    retry.click();
    await until("message", () => one(".sheet-actionbar"));
  });

  await test("next and previous message", async () => {
    await open("m4");
    press("ArrowRight");
    await until("next", () => state.selectedMessage && state.selectedMessage.id === "m5");
    await until("shown", () => button("Previous"));
    button("Previous").click();
    await until("previous", () => state.selectedMessage && state.selectedMessage.id === "m4");
  });

  await test("reply sends what was entered", async () => {
    await open("m1");
    button("Reply all").click();
    const fields = all(".compose-field input");
    eq("to", fields[0].value, '"Doe, Bob" <bob@example.com>, carol@example.com');
    eq("cc", fields[1].value, "dave@example.com");
    fields[1].value = "erin@example.com";
    fields[2].value = "frank@example.com";
    fields[3].value = "Changed subject";
    one(".compose-editor").innerHTML = "<b>Thanks</b>";
    await until("quote note", () => one(".compose-quote-note"));
    const send = button("Send");
    send.click();
    send.click();
    press("Enter", { ctrlKey: true });
    await until("sent", () => toastText().includes("sent"));
    eq("requests", sent("/api/mail/reply").length, 1);
    const b = sent("/api/mail/reply")[0].body;
    eq("payload", [b.to, b.cc, b.bcc, b.subject, b.body, b.html, b.all],
      [['"Doe, Bob" <bob@example.com>', "carol@example.com"], ["erin@example.com"], ["frank@example.com"], "Changed subject", "<b>Thanks</b>", true, true]);
    ok("closed", one("#overlay").hidden);
    await sleep(1000);
    eq("no draft left", Object.keys(localStorage).filter((k) => k.startsWith("ogDraft")), []);
    ok("no error after sending: " + toastText(), !one("#toast").classList.contains("error"));
  });

  await test("wrong address is named", async () => {
    openCompose("new");
    all(".compose-field input")[0].value = "bob, carol@example.com";
    button("Send").click();
    await until("message", () => toastText().includes("bob"));
    eq("requests", sent("/api/mail/send").length, 0);
  });

  await test("closing keeps the draft", async () => {
    openCompose("new");
    all(".compose-field input")[3].value = "Half done";
    one(".compose-editor").innerHTML = "important text<script>window.hacked = 1</script>";
    press("Escape");
    ok("closed", one("#overlay").hidden);
    openCompose("new");
    eq("restored", [all(".compose-field input")[3].value, one(".compose-editor").textContent], ["Half done", "important text"]);
    button("Discard").click();
    openCompose("new");
    eq("discarded", all(".compose-field input")[3].value, "");
    eq("empty composer leaves nothing", (closeOverlay(), Object.keys(localStorage).filter((k) => k.startsWith("ogDraft"))), []);
  });

  await test("signature does not hide the draft", async () => {
    state.settings.mail.signature = "<b>Alice</b><img src=x onerror=alert(1)>";
    openCompose("new");
    eq("signature", one(".og-signature").innerHTML, '<b>Alice</b><img src="x">');
    one(".compose-editor").firstChild.textContent = "Dear Bob";
    closeOverlay();
    openCompose("new");
    ok("draft lost: " + one(".compose-editor").textContent, one(".compose-editor").textContent.includes("Dear Bob"));
    eq("one signature", all(".og-signature").length, 1);
    state.settings.mail.signature = "";
  });

  await test("dialog styles do not leak", async () => {
    openCompose("new");
    button("Maximize").click();
    closeOverlay(true);
    openSettings();
    eq("classes", one("#overlay-card").className, "overlay-card");
  });

  await test("several messages at once", async () => {
    const listTop = one("#message-list").getBoundingClientRect().top;
    row("m6").querySelector(".avatar").click();
    ok("no message was opened", one("#overlay").hidden);
    row("m8").querySelector(".avatar").dispatchEvent(new MouseEvent("click", { bubbles: true, shiftKey: true }));
    ok("count: " + one("#selection-bar").textContent, one("#selection-bar").textContent.includes("3 selected"));
    eq("top of the list", one("#message-list").getBoundingClientRect().top, listTop);
    button("Mark as read", "#selection-bar").click();
    await until("request", () => sent("/api/mail/action").length);
    eq("request", [sent("/api/mail/action")[0].body.ids, sent("/api/mail/action")[0].body.action], [["m6", "m7", "m8"], "read"]);
    ok("bar is gone", one("#selection-bar").hidden);
  });

  await test("a failed action is undone", async () => {
    setRig((c) => ({ fail: c.path.includes("/api/mail/action") }));
    const before = all("#message-list .row").length;
    await doAction("archive", ["m9"]);
    ok("message is back", row("m9"));
    eq("rows", all("#message-list .row").length, before);
    ok("error is shown", one("#toast").classList.contains("error"));
  });

  await test("keyboard", async () => {
    document.activeElement.blur();
    press("ArrowDown");
    eq("first row", document.activeElement.dataset.id, "m1");
    press("j");
    eq("second row", document.activeElement.dataset.id, "m2");
    press(" ");
    ok("selected", row("m2").classList.contains("selected"));
    press("Escape");
    ok("cleared", !one(".row.selected"));
    press("n", { ctrlKey: true });
    await until("composer", () => one(".compose-editor"));
    one(".compose-editor").focus();
    press("r");
    ok("typing is not a shortcut", one(".compose-editor"));
    closeOverlay(true);
    press("f", { ctrlKey: true });
    eq("search", document.activeElement.id, "search-input");
    document.activeElement.blur();
    press("?", { shiftKey: true });
    ok("help", one("#overlay-card").textContent.includes("Keyboard shortcuts"));
  });

  await test("refresh keeps pages and position", async () => {
    await loadMore();
    const rows = all("#message-list .row");
    ok("two pages: " + rows.length, rows.length >= 80);
    const list = one("#message-list");
    list.scrollTop = 900;
    const topOf = (id) => Math.round(row(id).getBoundingClientRect().top);
    const seen = rows.find((r) => r.getBoundingClientRect().bottom > list.getBoundingClientRect().top + 5).dataset.id;
    const at = topOf(seen);
    await loadMessages({ silent: true });
    eq("rows", all("#message-list .row").length, rows.length);
    ok(`${seen} moved from ${at} to ${topOf(seen)}`, Math.abs(topOf(seen) - at) <= 1);
    ok("rows are reused", all("#message-list .row")[70] === rows[70]);
    ok("asks the server", calls.some((c) => c.path.includes("refresh=1")));
    setRig((c) => ({ fail: c.path.includes("/api/mail/messages") }));
    await loadMessages({ silent: true });
    eq("rows after a failure", all("#message-list .row").length, rows.length);
    ok("failure is mentioned", !one("#mail-status").hidden);
    setRig(null);
    await loadMessages({ silent: true });
    ok("notice is removed", one("#mail-status").hidden);
    list.scrollTop = 0;
  });

  await test("late answer does not replace the folder", async () => {
    const chips = all("#folder-chips .chip");
    let release;
    setRig((c) => (c.path.includes("folder=projects") ? { wait: new Promise((r) => { release = r; }) } : null));
    chips.find((c) => c.textContent.includes("Projects")).click();
    await until("request", () => release);
    eq("old list is not shown under the new folder", all("#message-list .row").length, 0);
    chips.find((c) => c.textContent.includes("Inbox")).click();
    await until("inbox", () => row("m1"));
    release();
    await sleep(200);
    ok("inbox is still shown", row("m1") && !row("p1"));
  });

  await test("an unreachable server is explained", async () => {
    setRig((c) => ({ fail: c.path.includes("/api/mail/messages") }));
    all("#folder-chips .chip").find((c) => c.textContent.includes("Projects")).click();
    const retry = await until("retry", () => button("Try again", "#mail-empty"));
    setRig(null);
    retry.click();
    await until("list", () => row("p1"));
    all("#folder-chips .chip").find((c) => c.textContent.includes("Inbox")).click();
    await until("inbox", () => row("m1"));
  });

  await test("sent mail shows who received it", async () => {
    const folders = state.folders;
    eq("inbox row", row("m1").querySelector(".row-sender").textContent, "Sender 1");
    state.folders = folders.map((f) => (folderKey(f) === "inbox" ? { ...f, wellKnownName: "sentitems" } : f));
    state.folder = state.folders.find((f) => folderKey(f) === "sentitems").id;
    renderMessages();
    eq("sent row", row("m1").querySelector(".row-sender").textContent, "To: Reader 1");
    state.folders = folders; state.folder = "inbox";
    renderMessages();
    state.messages[0].from = "ALICE@example.com"; // found by a search, for example
    renderMessages();
    eq("own message elsewhere", row("m1").querySelector(".row-sender").textContent, "To: Reader 1");
    state.messages[0].from = "s1@example.com";
    renderMessages();
  });

  await test("deleting for good is announced", async () => {
    const folders = state.folders, ask = window.confirm, asked = [];
    window.confirm = (text) => { asked.push(text); return false; };
    state.folders = [{ id: "INBOX", name: "INBOX", wellKnownName: "inbox" }, { id: "Bin", name: "Bin", wellKnownName: "deleteditems" }];
    deleteMessages(["m1"]);
    state.folder = "Bin";
    deleteMessages(["m1"]);
    state.folder = "inbox"; state.folders = [state.folders[0]];
    const account = state.account;
    state.account = { ...account, protocol: "imap" }; // an account without a trash folder
    deleteMessages(["m1"]);
    window.confirm = ask; state.folders = folders; state.account = account;
    eq("questions", asked.map((t) => t.includes("permanently")), [false, true, true]);
  });

  const showWeek = (monday, events) => {
    state.view = "calendar"; one("#view-calendar").hidden = false;
    state.calView = "week"; state.calWeekStart = monday; state.calEvents = events;
    renderCalendar();
  };
  const chipDays = (sel, box) => all(box).map((c, i) => (c.querySelector(sel) ? i : -1)).filter((i) => i >= 0);

  await test("events appear on their days", async () => {
    // Runs in New York time: a plain date must not slip to the day before.
    showWeek(new Date(2026, 1, 1), [
      { id: "a", subject: "Fair", allDay: true, start: "2026-02-03", end: "2026-02-06" },
      { id: "n", subject: "Night shift", start: new Date(2026, 1, 5, 22, 0).toISOString(), end: new Date(2026, 1, 6, 6, 0).toISOString() },
    ]);
    eq("all-day", chipDays(".wk-ad-chip", ".wk-ad-cell"), [2, 3, 4]);
    eq("over midnight", chipDays(".wk-event", ".wk-col"), [4, 5]);
    const second = all(".wk-col")[5].querySelector(".wk-event");
    eq("continues at the top", second.style.top, "0px");
    state.calSelectedDay = new Date(2026, 1, 5);
    renderAgenda();
    eq("agenda", all("#agenda-list .event-row").length, 2);
    state.calView = "month"; state.calMonth = new Date(2026, 1, 1);
    renderCalendar();
    eq("month", all(".cal-day").filter((d) => d.textContent.includes("Fair")).length, 3);
  });

  await test("week view is readable", async () => {
    const at = (h, m) => new Date(2026, 1, 3, h, m).toISOString();
    showWeek(new Date(2026, 1, 1), [
      { id: "a", subject: "Fair", allDay: true, start: "2026-02-03", end: "2026-02-06" },
      { id: "s", subject: "Stand-up", start: at(9, 0), end: at(9, 30) },
    ]);
    const box = (sel) => one(sel).getBoundingClientRect();
    const grid = box(".wk-body");
    ok(`all-day events end at ${box(".wk-ad-chip").bottom}, hours start at ${grid.top}`, box(".wk-ad-chip").bottom <= grid.top);
    ok("title of a short event is cut off", box(".wk-event .we-subject").bottom <= box(".wk-event").bottom + 1);
    eq("agenda repeats the week", box(".agenda").height, 0);
    showCalStatus("Updating calendar…", false, true);
    eq("position while updating", box(".wk-body").top, grid.top);
    ok("update is announced", one("#sync-status").textContent.includes("Updating"));
    showCalStatus("", false);
    ok("update has ended", !one("#sync-status").textContent.includes("Updating"));
  });

  await test("today in the week view", async () => {
    showWeek(new Date(2020, 0, 5), []);
    one("#cal-today").click();
    ok("this week", one(".wk-day-head.today"));
  });

  await test("week keeps its scroll position", async () => {
    showWeek(new Date(2026, 1, 1), []);
    one(".wk-body").scrollTop = 40;
    const at = one(".wk-body").scrollTop;
    renderCalendar();
    eq("position", one(".wk-body").scrollTop, at);
  });

  await test("week starts on the chosen day", async () => {
    state.settings.calendar.weekStart = "monday";
    eq("monday", startOfWeek(new Date(2026, 1, 1)).getDate(), 26);
    state.settings.calendar.weekStart = "sunday";
    eq("sunday", startOfWeek(new Date(2026, 1, 1)).getDate(), 1);
    state.settings.calendar.weekStart = "auto";
  });

  await test("clicked hour is used", async () => {
    showWeek(new Date(2026, 1, 1), []);
    const col = all(".wk-col")[3];
    const slot = col.children[15].getBoundingClientRect();
    col.children[15].dispatchEvent(new MouseEvent("click", { bubbles: true, clientX: slot.left + 5, clientY: slot.top + 5 }));
    eq("start", one("#overlay-card input[type=datetime-local]").value, "2026-02-04T15:00");
  });

  await test("editing sends only the changes", async () => {
    openEventForm({ id: "e1", subject: "Review", start: "2026-02-03T15:00:00Z", end: "2026-02-03T16:00:00Z", location: "Room 1", preview: "First lines of a long text", attendees: [{ address: "bob@example.com" }] });
    all("#overlay-card input[type=text]")[1].value = "Room 2";
    button("Save").click();
    await until("request", () => sent("/api/calendar/events").length);
    eq("payload", sent("/api/calendar/events")[0].body, { location: "Room 2" });
  });

  await test("all-day events are entered as days", async () => {
    openEventForm({ id: "e2", subject: "Fair", allDay: true, start: "2026-02-03", end: "2026-02-06", attendees: [] });
    const days = all("#overlay-card input[type=date]").map((i) => i.value);
    eq("last day is included", days, ["2026-02-03", "2026-02-05"]);
    all("#overlay-card input[type=text]")[0].value = "Trade fair";
    button("Save").click();
    await until("request", () => sent("/api/calendar/events").length);
    eq("payload", sent("/api/calendar/events")[0].body, { subject: "Trade fair" });
  });

  await test("an unfinished event is not lost by accident", async () => {
    openEventForm(null);
    all("#overlay-card input[type=text]")[0].value = "Planning";
    window.confirm = () => false;
    press("Escape");
    window.confirm = () => true;
    ok("closed without asking", !one("#overlay").hidden);
  });

  await test("addresses", async () => {
    eq("split", splitAddresses('"Doe, Jane" <jane@x.com>, Roe, Rick <rick@y.com>; bob@z.com,'),
      ['"Doe, Jane" <jane@x.com>', '"Roe, Rick" <rick@y.com>', "bob@z.com"]);
  });

  await test("what the desktop window may do", async () => {
    eq("idle", ogShell.canUnload(), true);
    openCompose("new");
    eq("composing", ogShell.canUnload(), false);
    closeOverlay(true);
    ogShell.openMessage("alice@example.com", "m2");
    await until("message", () => state.selectedMessage && state.selectedMessage.id === "m2");
    closeOverlay();
    ogShell.openSettings();
    ok("settings", one("#overlay-card").textContent.includes("Appearance"));
  });

  finish();
})();
