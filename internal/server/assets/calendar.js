"use strict";

/* ---------- calendar ---------- */
const HOUR_H = 44;

// weekStartDay returns the first day of the week, 0 for Sunday.
function weekStartDay() {
  const fixed = { sunday: 0, monday: 1, saturday: 6 }[state.settings.calendar.weekStart];
  if (fixed !== undefined) return fixed;
  try {
    const locale = new Intl.Locale(navigator.language);
    const info = locale.getWeekInfo ? locale.getWeekInfo() : locale.weekInfo;
    return info.firstDay % 7;
  } catch {
    return 0;
  }
}

function startOfWeek(d) {
  const x = startOfDay(d);
  return addDays(x, -((x.getDay() - weekStartDay() + 7) % 7));
}

// calendarRange is what the current view shows, with a day to spare.
function calendarRange() {
  if (state.calView === "week") return [addDays(state.calWeekStart, -1), addDays(state.calWeekStart, 8)];
  const start = startOfWeek(startOfMonth(state.calMonth));
  return [addDays(start, -1), addDays(start, 43)];
}

let calSeq = 0;
let calRetryTimer = null;

// loadCalendar shows the stored events at once and asks again while the
// backend is refreshing them (`attempt` counts these questions).
async function loadCalendar(attempt) {
  clearTimeout(calRetryTimer);
  renderCalendar();
  renderAgenda();
  const seq = ++calSeq;
  if (!isGraph()) {
    showCalStatus("The calendar is available for Microsoft 365 and Outlook.com accounts.", false);
    return;
  }
  if (!state.calEvents.length && !attempt) showCalStatus("Loading calendar…", false, true);
  const [from, to] = calendarRange();
  try {
    const data = await api(`/api/calendar?${q({ account: state.account.email, from: dayKey(from), to: dayKey(to) })}`);
    if (seq !== calSeq) return;
    state.calEvents = data.events || [];
    state.calSyncedAt = data.syncedAt || null;
    state.calStale = !!data.stale && !data.refreshing;
    if (data.refreshing && (attempt || 0) < 6) {
      // Stale copy shown immediately; the backend is refreshing it now.
      showCalStatus("Updating calendar…", false, true);
      calRetryTimer = setTimeout(() => {
        if (state.view === "calendar") loadCalendar((attempt || 0) + 1);
      }, 1000 * 1.6 ** (attempt || 0));
    } else if (data.refreshing || data.stale) {
      showCalStatus(`Could not update — showing the calendar from ${fmtFull(data.syncedAt)}.`, true);
    } else {
      showCalStatus("", false);
    }
    renderCalendar();
    renderAgenda();
    renderSyncStatus();
  } catch (e) {
    if (seq !== calSeq) return;
    showCalStatus((state.calEvents.length ? "Could not update the calendar. " : "The calendar could not be loaded. ") + explain(e), true);
  }
}

// showCalStatus shows a line above the calendar. Work in progress is shown in
// the top bar instead, where it does not move the calendar.
function showCalStatus(msg, warn, busy) {
  state.calBusy = busy ? msg : "";
  renderSyncStatus();
  const s = $("cal-status");
  s.hidden = !msg || !!busy;
  if (s.hidden) return;
  s.replaceChildren(msg);
  s.classList.toggle("warn", !!warn);
  if (warn) s.appendChild(textBtn("Try again", "small ghost", null, syncCalendar));
}

function renderCalendar() {
  if (!$("cal-popover").hidden) fillDayPopover();
  const month = state.calView !== "week";
  $("cal-grid").hidden = !month;
  $("cal-week").hidden = month;
  for (const [id, on] of [["cal-view-month", month], ["cal-view-week", !month]]) {
    $(id).classList.toggle("active", on);
    $(id).setAttribute("aria-selected", String(on));
  }
  $("new-event-btn").hidden = !isGraph();
  $("compose-fab").hidden = state.view === "calendar" && !isGraph();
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

// moveCalendar steps the view (-1/+1), or shows today (0).
function moveCalendar(step) {
  closeDayPopover();
  if (!step) {
    state.calSelectedDay = new Date();
    state.calMonth = startOfMonth(new Date());
    state.calWeekStart = startOfWeek(new Date());
    state.calScroll = Math.max(0, (new Date().getHours() - 2) * HOUR_H);
    $("cal-week").replaceChildren(); // or the old position would win
  } else if (state.calView === "week") {
    state.calWeekStart = addDays(state.calWeekStart, 7 * step);
    state.calSelectedDay = addDays(state.calSelectedDay, 7 * step);
  } else {
    state.calMonth = new Date(state.calMonth.getFullYear(), state.calMonth.getMonth() + step, 1);
    state.calSelectedDay = sameMonth(new Date(), state.calMonth) ? new Date() : state.calMonth;
  }
  loadCalendar();
}

function sameMonth(a, b) { return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth(); }

function showCalendarView(view) {
  closeDayPopover();
  state.calView = view;
  state.calMonth = startOfMonth(state.calSelectedDay);
  state.calWeekStart = startOfWeek(state.calSelectedDay);
  loadCalendar();
}

// eventSpan returns when an event starts and ends (exclusive). All-day events
// are plain dates: they cover the same days in every time zone.
function eventSpan(ev) {
  const start = parseTime(ev.start);
  let end = parseTime(ev.end || ev.start);
  if (ev.allDay && !(end > start)) end = addDays(start, 1);
  if (!(end >= start)) end = start;
  return { start, end };
}

// eventsByDay lists, for every day, the part of each event on that day.
function eventsByDay() {
  const map = new Map();
  for (const ev of state.calEvents) {
    if (ev.isCancelled) continue;
    const { start, end } = eventSpan(ev);
    if (isNaN(start)) continue;
    let day = startOfDay(start);
    for (let i = 0; i < 366; i++) {
      const next = addDays(day, 1);
      const key = dayKey(day);
      if (!map.has(key)) map.set(key, []);
      map.get(key).push({ ev, start: start > day ? start : day, end: end < next ? end : next, continues: start < day });
      if (end <= next) break;
      day = next;
    }
  }
  for (const list of map.values()) list.sort((a, b) => (b.ev.allDay - a.ev.allDay) || (a.start - b.start) || (b.end - a.end));
  return map;
}

function timeLabel({ ev, start, continues }) {
  return ev.allDay ? "All day" : continues ? "continued" : fmtClock(start);
}

function onActivate(node, fn) {
  node.tabIndex = 0;
  node.setAttribute("role", "button");
  node.addEventListener("click", fn);
  node.addEventListener("keydown", (e) => {
    if (e.target === node && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); e.stopPropagation(); fn(e); }
  });
}

function renderMonth() {
  const grid = $("cal-grid");
  const start = startOfWeek(startOfMonth(state.calMonth));
  const byDay = eventsByDay();
  const today = new Date();
  const cells = [];
  for (let i = 0; i < 7; i++) cells.push(el("div", "cal-dow", addDays(start, i).toLocaleDateString([], { weekday: "short" })));
  for (let i = 0; i < 42; i++) {
    const day = addDays(start, i);
    const cell = el("div", "cal-day");
    if (!sameMonth(day, state.calMonth)) cell.classList.add("other");
    if (sameDay(day, today)) cell.classList.add("today");
    if (sameDay(day, state.calSelectedDay)) cell.classList.add("selected");
    cell.appendChild(el("div", "cal-daynum", String(day.getDate())));
    const wrap = el("div", "cal-events");
    const events = byDay.get(dayKey(day)) || [];
    for (const part of events.slice(0, 2)) {
      const chip = el("div", "cal-event" + (part.ev.myResponse === "declined" ? " declined" : ""));
      if (!part.ev.allDay && !part.continues) chip.appendChild(el("span", "t", fmtClock(part.start)));
      chip.appendChild(el("span", "s", part.ev.subject || "(no subject)"));
      wrap.appendChild(chip);
    }
    if (events.length > 2) wrap.appendChild(el("div", "cal-more", `+${events.length - 2} more`));
    cell.appendChild(wrap);
    cell.setAttribute("aria-label", day.toLocaleDateString([], { weekday: "long", month: "long", day: "numeric" }) +
      (events.length ? `, ${events.length} event${events.length > 1 ? "s" : ""}` : ""));
    onActivate(cell, () => {
      state.calSelectedDay = day;
      if (!sameMonth(day, state.calMonth)) {
        state.calMonth = startOfMonth(day);
        loadCalendar();
        return;
      }
      grid.querySelectorAll(".cal-day.selected").forEach((c) => c.classList.remove("selected"));
      cell.classList.add("selected");
      renderAgenda();
      showDayPopover(cell, day);
    });
    cells.push(cell);
  }
  grid.replaceChildren(...cells);
}

// renderWeek draws a 24-hour grid for the selected week with positioned events.
function renderWeek() {
  const wrap = $("cal-week");
  const old = wrap.querySelector(".wk-body");
  if (old && old.scrollTop) state.calScroll = old.scrollTop;
  const today = new Date();
  const byDay = eventsByDay();
  const days = Array.from({ length: 7 }, (_, i) => addDays(state.calWeekStart, i));

  const head = el("div", "wk-head");
  head.appendChild(el("div", "wk-gutter"));
  const allday = el("div", "wk-allday");
  allday.appendChild(el("div", "wk-gutter"));
  const body = el("div", "wk-body");
  const gutter = el("div", "wk-gutter");
  for (let h = 1; h < 24; h++) {
    const label = el("div", "wk-hour-label", fmtHour(h));
    label.style.top = h * HOUR_H + "px";
    gutter.appendChild(label);
  }
  body.appendChild(gutter);

  for (const day of days) {
    const events = byDay.get(dayKey(day)) || [];

    const cell = el("div", "wk-day-head");
    if (sameDay(day, today)) cell.classList.add("today");
    if (sameDay(day, state.calSelectedDay)) cell.classList.add("selected");
    cell.appendChild(el("div", "wd-name", day.toLocaleDateString([], { weekday: "short" })));
    cell.appendChild(el("div", "wd-num", String(day.getDate())));
    onActivate(cell, () => {
      state.calSelectedDay = day;
      head.querySelectorAll(".selected").forEach((c) => c.classList.remove("selected"));
      cell.classList.add("selected");
      renderAgenda();
      showDayPopover(cell, day);
    });
    head.appendChild(cell);

    const strip = el("div", "wk-ad-cell");
    for (const { ev } of events.filter((part) => part.ev.allDay)) {
      const chip = el("button", "wk-ad-chip" + (ev.myResponse === "declined" ? " declined" : ""), ev.subject || "(no subject)");
      chip.type = "button";
      chip.title = ev.subject || "";
      chip.addEventListener("click", () => openEventSheet(ev));
      strip.appendChild(chip);
    }
    allday.appendChild(strip);

    const col = el("div", "wk-col");
    for (let h = 0; h < 24; h++) col.appendChild(el("div", "wk-slot"));
    col.addEventListener("click", (e) => {
      if (!e.target.classList.contains("wk-slot") || !isGraph()) return;
      const hour = Math.floor((e.clientY - col.getBoundingClientRect().top) / HOUR_H);
      openEventForm(null, new Date(day.getFullYear(), day.getMonth(), day.getDate(), Math.max(0, Math.min(23, hour))));
    });
    layoutDay(events.filter((part) => !part.ev.allDay)).forEach((item) => col.appendChild(eventBlock(item)));
    if (sameDay(day, today)) {
      const now = el("div", "wk-now");
      now.style.top = hoursInto(today) * HOUR_H + "px";
      col.appendChild(now);
    }
    body.appendChild(col);
  }
  const top = state.calScroll !== null ? state.calScroll : 7 * HOUR_H; // the working day is visible
  wrap.replaceChildren(head, allday, body);
  body.scrollTop = top;
  body.addEventListener("scroll", () => { state.calScroll = body.scrollTop; }, { passive: true });
}

function hoursInto(d) { return d.getHours() + d.getMinutes() / 60; }

function eventBlock({ part, lane, lanes }) {
  const { ev, start, end } = part;
  const block = el("button", "wk-event" + (ev.myResponse === "declined" ? " declined" : ""));
  block.type = "button";
  const top = part.continues ? 0 : hoursInto(start) * HOUR_H;
  const hours = Math.max(1 / 3, (end - start) / 3600000);
  block.style.top = top + "px";
  block.style.height = Math.max(18, Math.min(24 * HOUR_H - top, hours * HOUR_H) - 2) + "px";
  block.style.left = `calc(${(lane / lanes) * 100}% + 3px)`;
  block.style.width = `calc(${(1 / lanes) * 100}% - 6px)`;
  block.classList.toggle("short", parseFloat(block.style.height) < 36);
  block.appendChild(el("span", "we-time", timeLabel(part)));
  block.appendChild(el("span", "we-subject", ev.subject || "(no subject)"));
  block.title = `${fmtClock(ev.start)}–${fmtClock(ev.end)} ${ev.subject || ""}`;
  block.addEventListener("click", () => openEventSheet(ev));
  return block;
}

function fmtHour(h) {
  return new Date(2000, 0, 1, h).toLocaleTimeString([], { hour: "numeric" });
}

// layoutDay assigns overlapping events to side-by-side lanes.
function layoutDay(parts) {
  const out = [];
  let cluster = [];
  let lanes = []; // the end of the last event in each lane
  const flush = () => {
    for (const item of cluster) item.lanes = lanes.length;
    out.push(...cluster);
    cluster = [];
    lanes = [];
  };
  for (const part of parts) {
    // Short events are drawn 20 minutes high.
    const end = Math.max(+part.end, +part.start + 20 * 60000);
    if (cluster.length && lanes.every((busy) => busy <= +part.start)) flush();
    let lane = lanes.findIndex((busy) => busy <= +part.start);
    if (lane < 0) lane = lanes.length;
    lanes[lane] = end;
    cluster.push({ part, lane, lanes: 1 });
  }
  flush();
  return out;
}

function locationLine(cls, text) {
  const loc = el("div", cls);
  loc.appendChild(icon("pin"));
  loc.appendChild(el("span", null, text));
  return loc;
}

let popover = { day: null, shown: "" }; // the day and what its list was made from

// fillDayPopover lists the events of the day, unless nothing has changed.
function fillDayPopover() {
  const pop = $("cal-popover");
  const day = popover.day;
  const events = eventsByDay().get(dayKey(day)) || [];
  const shown = JSON.stringify(events);
  if (shown === popover.shown) return;
  popover.shown = shown;

  const head = el("div", "pop-head");
  head.appendChild(el("div", "pop-date", day.toLocaleDateString([], { weekday: "long", month: "long", day: "numeric" })));
  const close = iconBtn("close", "Close");
  close.addEventListener("click", closeDayPopover);
  head.appendChild(close);

  const list = el("div", "pop-list");
  if (!events.length) list.appendChild(el("div", "pop-empty", "No events on this day."));
  for (const part of events) {
    const item = el("button", "pop-event" + (part.ev.myResponse === "declined" ? " declined" : ""));
    item.type = "button";
    item.appendChild(el("span", "pe-dot"));
    item.appendChild(el("span", "pe-time", timeLabel(part)));
    const main = el("div", "pe-main");
    main.appendChild(el("div", "pe-subject", part.ev.subject || "(no subject)"));
    if (part.ev.location) main.appendChild(locationLine("pe-loc", part.ev.location));
    item.appendChild(main);
    item.addEventListener("click", () => { closeDayPopover(); openEventSheet(part.ev); });
    list.appendChild(item);
  }
  pop.replaceChildren(head, list);

  if (isGraph()) {
    const actions = el("div", "pop-actions");
    actions.appendChild(textBtn("New event", "small primary", "plus", () => { closeDayPopover(); openEventForm(null, defaultStart(day)); }));
    pop.appendChild(actions);
  }
}

// showDayPopover lists a day's events next to the clicked cell.
function showDayPopover(anchor, day) {
  const pop = $("cal-popover");
  popover = { day, shown: "" };
  fillDayPopover();

  // Position near the cell, clamped to the window.
  pop.hidden = false;
  const rect = anchor.getBoundingClientRect();
  const beside = rect.right + 8 + pop.offsetWidth <= window.innerWidth - 8;
  const left = beside ? rect.right + 8 : Math.max(8, rect.left - pop.offsetWidth - 8);
  const top = Math.max(8, Math.min(rect.top, window.innerHeight - pop.offsetHeight - 8));
  pop.style.left = left + "px";
  pop.style.top = top + "px";
}

function closeDayPopover() { $("cal-popover").hidden = true; }

const RESPONSES = {
  accepted: ["Accepted", "accepted"],
  declined: ["Declined", "declined"],
  tentativelyAccepted: ["Tentative", "tentative"],
  notResponded: ["No answer yet", ""],
};

// responseChip shows an answer to an invitation, or nothing.
function responseChip(response) {
  const known = RESPONSES[response];
  return known ? el("span", "status-chip " + known[1], known[0]) : null;
}

function renderAgenda() {
  const list = $("agenda-list");
  const events = eventsByDay().get(dayKey(state.calSelectedDay)) || [];
  $("agenda-title").textContent = state.calSelectedDay.toLocaleDateString([], { weekday: "long", month: "long", day: "numeric" });
  $("agenda-empty").hidden = events.length > 0;
  list.replaceChildren(...events.map((part) => {
    const { ev } = part;
    const row = el("div", "event-row");
    row.appendChild(el("div", "event-time", timeLabel(part)));
    const main = el("div", "event-main");
    main.appendChild(el("div", "event-subject", ev.subject || "(no subject)"));
    if (ev.location) main.appendChild(locationLine("event-loc", ev.location));
    const meta = el("div", "row-meta");
    const chip = responseChip(ev.myResponse);
    if (chip) meta.appendChild(chip);
    if (ev.joinUrl) {
      const tag = el("span", "tag");
      tag.appendChild(icon("video"));
      tag.appendChild(el("span", null, "online"));
      meta.appendChild(tag);
    }
    if (meta.childElementCount) main.appendChild(meta);
    row.appendChild(main);
    onActivate(row, () => openEventSheet(ev));
    return row;
  }));
}

// eventWhen describes the time of an event in one line.
function eventWhen(ev) {
  const { start, end } = eventSpan(ev);
  const day = (d) => d.toLocaleDateString([], { weekday: "long", year: "numeric", month: "long", day: "numeric" });
  if (ev.allDay) {
    const last = addDays(end, -1);
    return (last > start ? `${day(start)} – ${day(last)}` : day(start)) + " (all day)";
  }
  return `${fmtFull(start)} – ${sameDay(start, end) ? fmtClock(end) : fmtFull(end)}`;
}

function openEventSheet(ev) {
  const account = state.account.email;
  const seq = openOverlay((card) => {
    const edit = iconBtn("edit", "Edit event");
    edit.addEventListener("click", () => openEventForm(ev));
    const del = iconBtn("trash", "Delete event", "danger");
    del.addEventListener("click", async () => {
      const told = ev.isOrganizer && (ev.attendees || []).length ? " The attendees are notified." : "";
      if (!confirm("Delete this event?" + told)) return;
      try {
        await api(`/api/calendar/events?${q({ account, id: ev.id })}`, { method: "DELETE" });
        toast("Event deleted");
        finishOverlay(seq);
        loadCalendar();
      } catch (e) { toastError(e); }
    });
    sheetHead(card, ev.subject || "(no subject)", edit, del);

    const body = el("div", "sheet-body");
    const line = (label, value) => {
      const row = el("div", "detail-line");
      row.appendChild(el("div", "label", label));
      const box = el("div", "value");
      box.append(value);
      row.appendChild(box);
      body.appendChild(row);
      return row;
    };
    line("When", eventWhen(ev));
    if (ev.location) line("Location", ev.location);
    if (ev.organizer) line("Organizer", ev.organizer);
    if (ev.preview) line("Details", ev.preview).classList.add("event-details");
    if ((ev.attendees || []).length) {
      const list = el("div");
      for (const a of ev.attendees) {
        const ar = el("div", "attendee-row");
        ar.appendChild(avatar(a.name, a.address));
        const main = el("div", "attendee-main");
        main.appendChild(el("div", "attendee-name", a.name || a.address));
        if (a.name && a.address) main.appendChild(el("div", "attendee-addr", a.address));
        ar.appendChild(main);
        const chip = responseChip(a.status);
        if (chip) ar.appendChild(chip);
        list.appendChild(ar);
      }
      line("Attendees", list);
    }

    const links = el("div", "event-links");
    const link = (href, label, iconName, cls) => {
      const a = el("a", "btn " + cls);
      a.href = href;
      a.target = "_blank";
      a.rel = "noreferrer";
      a.appendChild(icon(iconName));
      a.appendChild(el("span", null, label));
      links.appendChild(a);
    };
    if (ev.joinUrl) link(ev.joinUrl, "Join online meeting", "video", "primary");
    if (ev.webLink) link(ev.webLink, "Open in Outlook", "external", "ghost");
    if (links.childElementCount) body.appendChild(links);
    card.appendChild(body);

    if (!ev.isOrganizer && (ev.attendees || []).length) {
      const foot = el("div", "sheet-foot");
      for (const [label, iconName, response, answered, cls] of [
        ["Decline", "close", "decline", "declined", "danger"],
        ["Tentative", "clock", "tentativelyAccept", "tentativelyAccepted", "ghost"],
        ["Accept", "check", "accept", "accepted", "primary"],
      ]) {
        const b = textBtn(label, cls, iconName, async () => {
          b.disabled = true;
          try {
            await sendJSON("POST", "/api/calendar/respond", { account, id: ev.id, response });
            toast(`Response sent: ${label}`);
            finishOverlay(seq);
            loadCalendar();
          } catch (e) { b.disabled = false; toastError(e); }
        });
        b.setAttribute("aria-pressed", String(ev.myResponse === answered));
        foot.appendChild(b);
      }
      card.appendChild(foot);
    }
  });
  if (!seq || !ev.preview) return;
  // The list holds only the first lines of the description.
  eventDescription(account, ev).then((text) => {
    const box = overlayIs(seq) && document.querySelector("#overlay-card .event-details .value");
    if (box && text) box.textContent = text;
  }).catch(() => { /* the first lines stay visible */ });
}

async function eventDescription(account, ev) {
  const full = await api(`/api/calendar/events?${q({ account, id: ev.id })}`);
  return (full.bodyIsHtml ? plainText(full.body) : full.body || "").trim();
}

// defaultStart proposes the next full hour today, or the morning of `day`.
function defaultStart(day) {
  const now = new Date();
  const base = startOfDay(day);
  base.setHours(sameDay(day, now) ? now.getHours() + 1 : 9);
  return base;
}

// openEventForm edits an event, or creates one that starts at `at`.
function openEventForm(ev, at) {
  if (!isGraph()) return;
  const account = state.account.email;
  const span = ev ? eventSpan(ev) : {};
  const start = ev ? span.start : at || defaultStart(state.calSelectedDay);
  const end = ev ? span.end : new Date(start.getTime() + 60 * 60 * 1000);
  const wasAllDay = !!(ev && ev.allDay);
  let dirty = () => false;
  let setDescription = null;

  const seq = openOverlay((card) => {
    sheetHead(card, ev ? "Edit event" : "New event");
    const body = el("div", "sheet-body");
    const field = (label, input, parent) => {
      const f = el("div", "field");
      const l = el("label", null, label);
      l.htmlFor = input.id = "event-" + label.toLowerCase().replace(" ", "-");
      f.append(l, input);
      (parent || body).appendChild(f);
      return input;
    };
    const input = (type, value) => {
      const i = el("input");
      i.type = type;
      i.value = value || "";
      return i;
    };
    const subject = field("Title", input("text", ev && ev.subject));
    subject.placeholder = "Event title";

    const allDay = input("checkbox");
    allDay.checked = wasAllDay;
    const adRow = el("label", "checkbox-row");
    adRow.append(allDay, el("span", null, "All day"));
    body.appendChild(adRow);

    const timed = el("div", "field-row");
    const hours = (h) => new Date(startOfDay(start).setHours(h));
    const from = field("Starts", input("datetime-local", localInputValue(wasAllDay ? hours(9) : start)), timed);
    const to = field("Ends", input("datetime-local", localInputValue(wasAllDay ? hours(10) : end)), timed);
    const dates = el("div", "field-row");
    const firstDay = field("First day", input("date", dayKey(start)), dates);
    const lastDay = field("Last day", input("date", dayKey(wasAllDay ? addDays(end, -1) : end)), dates);
    // Moving the start keeps the duration. While a date is being typed the
    // field is empty or in the year 2.
    const usable = (i) => /^[1-9]\d{3}-/.test(i.value);
    const keepLength = (a, b, moved) => {
      let last = parseTime(a.value);
      a.addEventListener("change", () => {
        if (!usable(a)) return;
        const now = parseTime(a.value);
        if (usable(b)) b.value = moved(parseTime(b.value), now - last);
        last = now;
      });
      return () => { if (usable(a)) last = parseTime(a.value); };
    };
    const timesSet = keepLength(from, to, (d, ms) => localInputValue(new Date(+d + ms)));
    const daysSet = keepLength(firstDay, lastDay, (d, ms) => dayKey(addDays(d, Math.round(ms / 86400000))));
    // Only the inputs in use are in the form. The others take over the days.
    let taken = "";
    const chosenDays = () => firstDay.value + lastDay.value;
    const switchInputs = () => {
      if (allDay.checked) {
        if (usable(from) && usable(to)) {
          const [begin, end] = [parseTime(from.value), parseTime(to.value)];
          firstDay.value = dayKey(begin);
          lastDay.value = dayKey(end > begin ? new Date(end - 1) : begin);
          daysSet();
        }
        taken = chosenDays();
        timed.replaceWith(dates);
        return;
      }
      if (chosenDays() !== taken && usable(firstDay) && usable(lastDay)) {
        from.value = firstDay.value + (from.value.slice(10) || "T09:00");
        to.value = lastDay.value + (to.value.slice(10) || "T10:00");
        if (!(parseTime(to.value) > parseTime(from.value))) to.value = localInputValue(new Date(+parseTime(from.value) + 3600000));
        timesSet();
      }
      dates.replaceWith(timed);
    };
    adRow.after(allDay.checked ? dates : timed);
    allDay.addEventListener("change", switchInputs);

    const location = field("Location", input("text", ev && ev.location));
    const people = ev && ev.attendees ? ev.attendees.map((a) => a.address).join(", ") : "";
    const attendees = field("Attendees", input("text", people));
    attendees.placeholder = "name@example.com, other@example.com";
    attachSuggestions(attendees);
    const desc = field("Description", el("textarea"));
    card.appendChild(body);

    const values = () => ({
      subject: subject.value,
      allDay: allDay.checked,
      start: allDay.checked ? firstDay.value : from.value,
      end: allDay.checked ? lastDay.value : to.value,
      location: location.value,
      attendees: splitAddresses(attendees.value).map((a) => parseAddress(a).address),
      body: desc.value,
    });
    let before = values();
    const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
    dirty = () => !same(values(), before);
    setDescription = (text, editable) => {
      desc.value = text;
      desc.readOnly = !editable;
      before = { ...before, body: text };
    };

    const foot = el("div", "sheet-foot");
    const save = textBtn(ev ? "Save" : "Create", "primary", "check", async () => {
      const now = values();
      if (!now.start || !now.end || parseTime(now.end) < parseTime(now.start) || (!now.allDay && now.end === now.start)) {
        toast("The event must end after it starts", true);
        (now.allDay ? lastDay : to).focus();
        return;
      }
      const wrong = now.attendees.find((a) => !isAddress(a));
      if (wrong) { toast(`“${wrong}” is not a valid email address`, true); attendees.focus(); return; }
      let payload = { account, ...now };
      if (ev) {
        // Only the changes: the rest may have been edited elsewhere.
        const time = ["start", "end", "allDay"];
        const moved = time.some((k) => now[k] !== before[k]);
        payload = {};
        for (const k of Object.keys(now)) if (time.includes(k) ? moved : !same(now[k], before[k])) payload[k] = now[k];
        if (!Object.keys(payload).length) { closeOverlay(true); return; }
      }
      save.disabled = true;
      try {
        await sendJSON(ev ? "PATCH" : "POST", `/api/calendar/events${ev ? "?" + q({ account, id: ev.id }) : ""}`, payload);
        toast(ev ? "Event updated" : "Event created");
        finishOverlay(seq);
        loadCalendar();
      } catch (e) {
        toastError(e);
        save.disabled = false;
      }
    });
    foot.appendChild(textBtn("Cancel", "ghost", null, () => closeOverlay()));
    foot.appendChild(save);
    card.appendChild(foot);
    body.addEventListener("keydown", (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "Enter") { e.preventDefault(); save.click(); }
    });
    if (!ev) subject.focus();
  }, { leave: () => !dirty() || confirm(ev ? "Discard your changes to this event?" : "Discard this event?") });
  if (!seq || !ev) return;

  setDescription(ev.preview || "", false);
  eventDescription(account, ev).then((text) => {
    if (!overlayIs(seq)) return;
    // Rewriting the text of an online meeting would remove its join link.
    setDescription(text, !ev.joinUrl);
    if (ev.joinUrl) $("event-description").title = "The description contains the join link. Change it in Outlook.";
  }).catch(() => { /* stays read-only: only the first lines are known */ });
}

async function syncCalendar() {
  if (!isGraph()) return;
  showCalStatus("Updating calendar…", false, true);
  try {
    const [from, to] = calendarRange();
    await api(`/api/calendar/sync?${q({ account: state.account.email, from: dayKey(from), to: dayKey(to) })}`, { method: "POST" });
    await loadCalendar();
  } catch (e) {
    showCalStatus("Could not update the calendar. " + explain(e), true);
  }
}

function renderSyncStatus() {
  const s = $("sync-status");
  if (state.view === "calendar" && state.calBusy) { s.replaceChildren(el("span", "spinner small"), state.calBusy); return; }
  if (state.view !== "calendar" || !state.calSyncedAt) { s.textContent = ""; return; }
  s.textContent = (state.calStale ? "offline · " : "") + "synced " + fmtListTime(state.calSyncedAt);
}
