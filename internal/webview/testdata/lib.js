// Helpers for the scripts that drive the real page. Each test starts from the
// mail view with no dialog open.
function uiTools() {
  const results = [];
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const until = async (what, fn) => {
    for (let i = 0; i < 100; i++) {
      let v;
      try { v = fn(); } catch (e) { /* not there yet */ }
      if (v) return v;
      await sleep(40);
    }
    throw new Error("never happened: " + what);
  };
  const eq = (what, got, want) => {
    if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
  };
  const ok = (what, v) => { if (!v) throw new Error(what); };
  const all = (sel) => Array.from(document.querySelectorAll(sel));
  const one = (sel) => document.querySelector(sel);
  const button = (text, root) => all((root || "#overlay-card") + " button").find((b) => b.textContent.includes(text) || b.title.includes(text));
  const press = (key, mods) => (document.activeElement || document.body).dispatchEvent(new KeyboardEvent("keydown", Object.assign({ key, bubbles: true, cancelable: true }, mods)));
  const row = (id) => one(`#message-list .row[data-id="${id}"]`);
  const toastText = () => (one("#toast").hidden ? "" : one("#toast").textContent);
  const open = async (id) => { row(id).click(); await until("message " + id, () => one(".sheet-actionbar")); };

  // Record requests; the function given to setRig can delay, fail or answer them.
  const calls = [];
  let rig = null;
  const setRig = (fn) => { rig = fn; };
  const realFetch = window.fetch;
  window.fetch = async (path, opts) => {
    const call = { path: String(path), method: (opts && opts.method) || "GET", body: opts && opts.body ? JSON.parse(opts.body) : null };
    calls.push(call);
    const act = rig && rig(call);
    if (act && act.fail) throw new TypeError("Load failed");
    if (act && act.wait) await act.wait;
    if (act && act.reply) return new Response(JSON.stringify(act.reply), { headers: { "Content-Type": "application/json" } });
    return realFetch(path, opts);
  };
  const sent = (part) => calls.filter((c) => c.path.includes(part) && c.method !== "GET");
  window.confirm = () => true;

  const test = async (name, fn) => {
    calls.length = 0;
    rig = null;
    try { await fn(); results.push({ name, ok: true }); } catch (e) { results.push({ name, ok: false, detail: String((e && e.message) || e) }); }
    rig = null;
    try {
      if (!one("#overlay").hidden) closeOverlay(true);
      localStorage.clear();
      if (state.view !== "mail") one("[data-view=mail]").click();
    } catch (e) { /* reported by the next test */ }
    one("#toast").hidden = true;
    await sleep(30);
  };

  const finish = () => { window.uiResults = JSON.stringify(results); };
  return { sleep, until, eq, ok, all, one, button, press, row, toastText, open, calls, setRig, sent, test, finish };
}
