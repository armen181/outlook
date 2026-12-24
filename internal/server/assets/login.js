"use strict";

/* ---------- login ---------- */
// applyLoginDefaults seeds the login form from the configured sign-in app.
function applyLoginDefaults() {
  const preset = state.settings.auth.clientId === "graph" ? "" : state.settings.auth.clientId;
  const isPreset = ["", "outlook", "office"].includes(preset);
  $("l-client").value = isPreset ? preset : "custom";
  $("l-clientid").value = isPreset ? "" : preset;
  $("l-client-custom-field").hidden = isPreset;
}

function showLoginPanel(id) {
  for (const panel of ["l-app-panel", "l-pkce-panel", "l-device-panel"]) $(panel).hidden = panel !== id;
}

// showLogin opens the sign-in page, for signing in again with `account` or
// for adding one.
function showLogin(account) {
  applyLoginDefaults();
  showLoginPanel(null);
  loadProviders();
  // Remember the account in use so "Back to mailbox" returns to it (adding an
  // account must never strand you on the sign-in screen).
  state.loginReturnAccount = state.account || state.loginReturnAccount || null;
  $("l-back").hidden = state.accounts.length === 0;
  if (account && account.email) $(account.protocol === "imap" ? "li-email" : "l-email").value = account.email;
  selectLoginTab(!!account && account.protocol === "imap");
  state.account = null;
  $("view-login").hidden = false;
  $("view-mail").hidden = true;
  $("view-calendar").hidden = true;
  $("compose-fab").hidden = true;
  document.querySelector(".view-switch").hidden = true;
  $("topbar-search").hidden = true;
  $("refresh-btn").hidden = true;
  $("sync-status").textContent = "";
  $(account && account.protocol === "imap" ? "li-email" : "l-email").focus();
}

function selectLoginTab(imap) {
  $("ltab-ms").classList.toggle("active", !imap);
  $("ltab-imap").classList.toggle("active", imap);
  $("lform-ms").hidden = imap;
  $("lform-imap").hidden = !imap;
}

function hideLogin() {
  stopLoginPoll();
  $("view-login").hidden = true;
  document.querySelector(".view-switch").hidden = false;
  $("refresh-btn").hidden = false;
}

// backFromLogin returns to the mailbox after starting to add an account.
function backFromLogin() {
  hideLogin();
  const account = state.loginReturnAccount || state.accounts[0];
  state.loginReturnAccount = null;
  if (account) useAccount(account);
}

// afterLogin shows the mailbox that was just added.
async function afterLogin(email) {
  const before = new Set(state.accounts.map((a) => a.email));
  const typed = [$("l-email").value.trim(), $("li-email").value.trim()].map((v) => v.toLowerCase());
  try {
    await loadAccounts();
  } catch (e) { toastError(e); return; }
  const added = state.accounts.find((a) => a.email.toLowerCase() === (email || "").toLowerCase()) ||
    state.accounts.find((a) => !before.has(a.email)) ||
    state.accounts.find((a) => typed.includes(a.email.toLowerCase())) || state.account;
  if (!added) return;
  hideLogin();
  state.loginReturnAccount = null;
  $("l-email").value = $("li-email").value = "";
  state.view = "mail";
  await useAccount(added);
}

function loginStatus(id, msg, cls) {
  const s = $(id);
  s.textContent = msg || "";
  s.className = "login-status" + (cls ? " " + cls : "");
}

let loginPollTimer = null;

function stopLoginPoll() {
  clearInterval(loginPollTimer);
  loginPollTimer = null;
  state.identitySwitched = false;
}

function pollLogin(sessionId, statusEl, panel) {
  stopLoginPoll();
  let failures = 0;
  let polls = 0;
  const timer = setInterval(async () => {
    polls++;
    try {
      const data = await api(`/api/auth/device/status?${q({ id: sessionId })}`);
      if (timer !== loginPollTimer) return; // cancelled meanwhile
      failures = 0;
      if (data.status === "complete") {
        stopLoginPoll();
        panel.hidden = true;
        toast("Signed in");
        afterLogin(data.email);
      } else if (data.status === "error") {
        stopLoginPoll();
        const msg = data.error || "Sign-in failed";
        loginStatus(statusEl, msg + (isConsentError(msg) ? consentGuidance() : ""), "error");
      } else if (data.flow === "device" && data.userCode && $("l-device-panel").hidden) {
        // The identity rejected the browser callback (AADSTS50011): the server
        // switched the session to the device code flow mid-flight.
        stopLoginPoll();
        toast("This sign-in app needs the code flow — code ready");
        continueWithDeviceCode(data);
      } else if (data.switched && !state.identitySwitched) {
        state.identitySwitched = true;
        toast("Switched to the Outlook Mobile app (approved by your organization)");
        loginStatus(statusEl, "Waiting for sign-in… (using the Outlook Mobile app)");
      } else if (!data.switched && polls >= 10 && !panel.querySelector(".switch-app")) {
        // If the tenant showed an approval page instead of redirecting back,
        // offer a one-click switch to the identity most tenants approve.
        loginStatus(statusEl, "Still waiting. If Microsoft showed “Approval required”, switch apps and retry:", "error");
        const retry = textBtn("Switch to Outlook Mobile app", "small primary switch-app", "external", () => {
          stopLoginPoll();
          retry.remove();
          $("l-client").value = "outlook";
          $("l-client").dispatchEvent(new Event("change"));
          startPKCELogin();
        });
        panel.appendChild(retry);
      }
    } catch (e) {
      // Tolerate transient errors, but give up on repeated failures.
      if (timer === loginPollTimer && ++failures >= 5) {
        stopLoginPoll();
        loginStatus(statusEl, explain(e), "error");
      }
    }
  }, 2000);
  loginPollTimer = timer;
}

// loginFormValues returns the Microsoft form, or null without an address.
function loginFormValues() {
  const preset = $("l-client").value;
  const email = $("l-email").value.trim();
  if (!isAddress(email)) {
    toast("Enter your email address", true);
    $("l-email").focus();
    return null;
  }
  return {
    email,
    tenant: $("l-tenant").value,
    cloud: $("l-cloud").value.trim() || "public",
    clientId: preset === "custom" ? $("l-clientid").value.trim() : preset,
  };
}

// finishCapturedLogin hands an intercepted redirect to the backend and reacts
// to whatever comes back (completed, switched to a code, or an error). It
// returns whether something is shown now.
async function finishCapturedLogin(url, sessionId) {
  try {
    const res = await sendJSON("POST", "/api/auth/capture", { url, sessionId: sessionId || "" });
    if (res.status === "complete") {
      toast("Signed in");
      await afterLogin(res.email);
      return true;
    }
    showLogin();
    if (res.flow === "device") {
      showDevicePanel(res);
      pollLogin(res.id || sessionId || "", "l-device-status", $("l-device-panel"));
      return true;
    }
    if (res.error) {
      showLoginPanel("l-app-panel");
      loginStatus("l-app-status", shortAuthError(res.error) + (isConsentError(res.error) ? consentGuidance() : ""), "error");
    }
    return true;
  } catch (e) {
    toastError(e);
    return false;
  }
}

// shortAuthError trims long AADSTS descriptions.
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

// showDevicePanel renders a device-code challenge (code + verification link).
function showDevicePanel(data) {
  $("l-code").textContent = data.userCode || "————";
  const link = $("l-verify");
  link.href = data.verificationUriComplete || data.verificationUri || "#";
  link.textContent = data.verificationUri || "the sign-in page";
  showLoginPanel("l-device-panel");
  loginStatus("l-device-status", "Waiting for sign-in…");
  return $("l-device-panel");
}

// continueWithDeviceCode opens the page for a code and waits for the result.
function continueWithDeviceCode(data, win) {
  const panel = showDevicePanel(data);
  openSignInPage(win, data.verificationUriComplete || data.verificationUri, data.id);
  pollLogin(data.id, "l-device-status", panel);
}

async function startDeviceLogin() {
  const v = loginFormValues();
  if (!v) return;
  stopLoginPoll();
  const win = EMBEDDED ? null : window.open("about:blank", "_blank");
  try {
    showLoginPanel("l-device-panel");
    loginStatus("l-device-status", "Requesting a code…");
    continueWithDeviceCode(await sendJSON("POST", "/api/auth/device/start", v), win);
  } catch (e) {
    if (win) win.close();
    showLoginPanel(null);
    toastError(e);
  }
}

// startAppLogin replicates the Android app: the Microsoft sign-in page opens
// in this window and the app's own redirect (msauth://…) brings us back.
async function startAppLogin() {
  const v = loginFormValues();
  if (!v) return;
  stopLoginPoll();
  // Opened before waiting, or the browser would block it as a popup.
  const win = EMBEDDED ? null : window.open("about:blank", "_blank");
  try {
    showLoginPanel("l-app-panel");
    loginStatus("l-app-status", "Opening the Microsoft sign-in page…");
    const data = await sendJSON("POST", "/api/auth/app/start", v);
    if (EMBEDDED) {
      window.location = data.authUrl; // the shell intercepts the return
      return;
    }
    // Plain browser: the custom-scheme redirect cannot be captured, so offer
    // the sign-in page plus a paste-back box.
    $("l-app-paste").hidden = false;
    $("l-app-open").href = data.authUrl;
    loginStatus("l-app-status", "Finish sign-in, then paste the msauth:// address below");
    if (win) win.location = data.authUrl;
  } catch (e) {
    if (win) win.close();
    showLoginPanel(null);
    toastError(e);
  }
}

async function startPKCELogin() {
  const v = loginFormValues();
  if (!v) return;
  // The embedded window signs in like the mobile app when the identity has the
  // app's redirect registered.
  if (EMBEDDED && v.clientId) { await startAppLogin(); return; }
  stopLoginPoll();
  // Open the tab synchronously — after an await the browser would treat it as
  // a popup and block it.
  const win = EMBEDDED ? null : window.open("about:blank", "_blank");
  try {
    const data = await sendJSON("POST", "/api/auth/pkce/start", v);
    // First-party app identities (Outlook/Office) have no loopback redirect:
    // the server answers with a device code instead.
    if (data.flow === "device" || (!data.authUrl && data.userCode)) {
      continueWithDeviceCode(data, win);
      return;
    }
    $("l-reopen").href = data.authUrl;
    showLoginPanel("l-pkce-panel");
    loginStatus("l-pkce-status", "Waiting for sign-in…");
    openSignInPage(win, data.authUrl, data.id);
    pollLogin(data.id, "l-pkce-status", $("l-pkce-panel"));
  } catch (e) {
    if (win) win.close();
    toastError(e);
  }
}

// openSignInPage navigates the pre-opened tab, or asks the server to launch
// the system browser (embedded window, or popup blocked).
function openSignInPage(win, url, sessionId) {
  if (win && !win.closed) {
    win.location = url;
    return;
  }
  sendJSON("POST", "/api/auth/open", { id: sessionId })
    .catch((e) => toast("Could not open the browser: " + e.message, true));
}

async function submitIMAPLogin(e) {
  if (e) e.preventDefault();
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
  const missing = [["li-email", "your email address"], ["li-password", "the password"], ["li-imap-host", "the IMAP host"]]
    .find(([id]) => !$(id).value.trim());
  if (missing) {
    loginStatus("li-status", `Enter ${missing[1]}`, "error");
    $(missing[0]).focus();
    return;
  }
  const btn = $("li-submit");
  btn.disabled = true;
  loginStatus("li-status", "Connecting…");
  try {
    await sendJSON("POST", "/api/auth/imap", payload);
    $("li-password").value = "";
    loginStatus("li-status", "");
    toast("Signed in");
    await afterLogin();
  } catch (err) {
    loginStatus("li-status", explain(err), "error");
  } finally {
    btn.disabled = false;
  }
}

let providers = null;

// loadProviders fills the list of known IMAP services once.
async function loadProviders() {
  if (providers) return;
  providers = {};
  try {
    providers = (await api("/api/auth/providers")).providers || {};
  } catch {
    providers = null; // presets are optional; tried again next time
    return;
  }
  const sel = $("li-provider");
  for (const [key, p] of Object.entries(providers)) {
    const o = el("option", null, p.Name || key);
    o.value = key;
    sel.appendChild(o);
  }
}

function applyProvider() {
  const p = (providers || {})[$("li-provider").value];
  if (!p) return;
  $("li-imap-host").value = p.IMAPHost || "";
  $("li-imap-port").value = p.IMAPPort || 993;
  $("li-smtp-host").value = p.SMTPHost || "";
  $("li-smtp-port").value = p.SMTPPort || 465;
  $("li-tls").value = p.IMAPPort === 143 ? "starttls" : "implicit";
}

// guessProvider picks the service that belongs to the typed address.
function guessProvider() {
  const domain = $("li-email").value.split("@")[1];
  if (!domain || $("li-provider").value || $("li-imap-host").value) return;
  const hit = Object.entries(providers || {}).find(([, p]) => (p.IMAPHost || "").endsWith("." + domain.toLowerCase()));
  if (hit) { $("li-provider").value = hit[0]; applyProvider(); }
}
