"use strict";

/* ---------- compose ---------- */
const MAX_ATTACHMENTS = 25 * 1024 * 1024; // the limit of Microsoft and of the backend
const MAX_DRAFT_FILE = 2 * 1024 * 1024; // browser storage is small

// attachSuggestions adds an address autocomplete dropdown to a recipient
// input (people taken from the user's own mailbox).
function attachSuggestions(input) {
  const wrap = el("div", "suggest");
  wrap.hidden = true;
  wrap.setAttribute("role", "listbox");
  const holder = input.parentElement;
  holder.classList.add("has-suggest");
  holder.appendChild(wrap);
  input.autocomplete = "off";

  let items = [];
  let idx = -1;
  let seq = 0;

  const close = () => { seq++; wrap.hidden = true; idx = -1; };
  const highlight = () => {
    Array.from(wrap.children).forEach((c, i) => {
      c.classList.toggle("active", i === idx);
      if (i === idx) c.scrollIntoView({ block: "nearest" });
    });
  };
  // The part being typed starts after the last separator outside quotes.
  const tokenStart = () => {
    let quoted = false;
    let at = 0;
    Array.from(input.value).reduce((pos, c) => {
      if (c === '"') quoted = !quoted;
      if (!quoted && /[,;]/.test(c)) at = pos + c.length;
      return pos + c.length;
    }, 0);
    return at;
  };
  const token = () => input.value.slice(tokenStart()).trim();
  const pick = (it) => {
    const head = input.value.slice(0, tokenStart());
    input.value = (head ? head + " " : "") + formatAddress({ name: it.name, address: it.address }) + ", ";
    close();
    input.focus();
    input.dispatchEvent(new Event("change", { bubbles: true }));
  };
  const search = debounce(async () => {
    const mine = ++seq;
    try {
      const res = await api(`/api/contacts/suggest?${q({ account: state.account.email, q: token() })}`);
      if (mine !== seq || !input.isConnected) return;
      items = res.suggestions || [];
      if (!items.length) { close(); return; }
      wrap.replaceChildren(...items.map((it) => {
        const row = el("button", "suggest-item");
        row.type = "button";
        row.tabIndex = -1;
        row.setAttribute("role", "option");
        row.appendChild(avatar(it.name, it.address));
        const main = el("div", "suggest-main");
        main.appendChild(el("div", "suggest-name", it.name || it.address));
        if (it.name) main.appendChild(el("div", "suggest-addr", it.address));
        row.appendChild(main);
        row.addEventListener("mousedown", (e) => { e.preventDefault(); pick(it); });
        return row;
      }));
      idx = -1;
      wrap.hidden = false;
    } catch {
      close(); // typing the address still works
    }
  }, 160);

  input.addEventListener("input", () => {
    if (token().length < 2) { search.cancel(); close(); } else search();
  });
  input.addEventListener("keydown", (e) => {
    if (wrap.hidden || e.ctrlKey || e.metaKey) return;
    if (e.key === "ArrowDown") { idx = Math.min(idx + 1, items.length - 1); highlight(); } else if (e.key === "ArrowUp") { idx = Math.max(idx - 1, 0); highlight(); } else if (e.key === "Enter" && (idx >= 0 || !isAddress(token()))) pick(items[Math.max(idx, 0)]);
    else if (e.key === "Tab" && idx >= 0) pick(items[idx]);
    else if (e.key === "Escape") close();
    else return;
    e.preventDefault();
    e.stopPropagation();
  });
  input.addEventListener("blur", () => { search.cancel(); setTimeout(close, 150); });
}

// replyRecipients returns who a reply goes to.
function replyRecipients(msg, all) {
  const others = (value) => splitAddresses(value).filter((a) => !isSelf(a));
  const sender = splitAddresses(msg.replyTo || msg.from);
  // Answering a message one sent oneself goes to the people it was sent to.
  let to = isSelf(msg.from) && !msg.replyTo ? splitAddresses(msg.to) : sender;
  let cc = [];
  if (all) {
    to = to.concat(others(msg.to));
    cc = others(msg.cc);
  }
  const seen = new Set();
  const unique = (list) => list.filter((a) => {
    const key = parseAddress(a).address.toLowerCase();
    return !seen.has(key) && !!seen.add(key);
  });
  return { to: unique(to).join(", "), cc: unique(cc).join(", ") };
}

function signatureHTML() {
  const sig = (state.settings.mail.signature || "").trim();
  if (!sig) return "";
  const html = /<[a-z][^>]*>/i.test(sig) ? cleanHTML(sig) : esc(sig).replace(/\n/g, "<br>");
  return `<div><br></div><div class="og-signature">${html}</div>`;
}

// draftKey names the draft of an answer. IMAP numbers messages per folder.
function draftKey(account, mode, msg, all) {
  if (mode === "new") return `ogDraft:${account}`;
  return `ogDraft:${account}:${mode}${all ? "-all" : ""}:${isGraph() ? "" : msg.folder + ":"}${msg.id}`;
}

function loadDraft(key) {
  try { return JSON.parse(localStorage.getItem(key) || "null"); } catch { return null; }
}

// openCompose opens the editor for a "new" message, a "reply" or a "forward".
// Closing it keeps the text as a draft.
function openCompose(mode, msg, all) {
  if (!state.account) return;
  const isNew = mode === "new";
  const account = isNew ? state.account.email : msg.account;
  const key = draftKey(account, mode, msg, all);
  const subjectOf = (prefix, pattern) => (pattern.test(msg.subject || "") ? msg.subject : `${prefix} ${msg.subject || ""}`);
  const start = isNew ? { to: "", cc: "", subject: "" }
    : mode === "forward" ? { to: "", cc: "", subject: subjectOf("Fwd:", /^fwd?:/i) }
      : { ...replyRecipients(msg, all), subject: subjectOf("Re:", /^re:/i) };
  start.body = isNew ? signatureHTML() : "";

  const attachments = [];
  let sending = false;
  let initial = "";
  let leave = null; // set once the editor exists
  let autosave = null;

  const seq = openOverlay((card) => {
    card.classList.add("sheet-compose");
    sheetHead(card, mode === "reply" ? (all ? "Reply to all" : "Reply") : mode === "forward" ? "Forward" : "New message");
    const body = el("div", "sheet-body compose");

    // ---------- recipients ----------
    const fields = el("div", "compose-fields");
    const field = (label, placeholder, value, extra) => {
      const row = el("div", "compose-field");
      const input = el("input");
      input.type = "text";
      input.placeholder = placeholder;
      input.value = value || "";
      input.setAttribute("aria-label", label);
      row.appendChild(el("label", null, label));
      row.appendChild(input);
      if (extra) row.appendChild(extra);
      fields.appendChild(row);
      return input;
    };
    const ccToggle = el("button", "compose-cc-toggle", "Cc/Bcc");
    ccToggle.type = "button";
    const to = field("To", "Start typing a name or address…", start.to, ccToggle);
    const cc = field("Cc", "name@example.com", start.cc);
    const bcc = field("Bcc", "name@example.com");
    const subject = field("Subject", "Subject", start.subject);
    const showCc = (show) => {
      cc.parentElement.hidden = bcc.parentElement.hidden = !show;
      ccToggle.classList.toggle("active", show);
    };
    showCc(!!start.cc);
    ccToggle.addEventListener("click", () => {
      const show = cc.parentElement.hidden;
      // Recipients must not be hidden from the person sending the message.
      if (!show && (cc.value.trim() || bcc.value.trim())) { cc.focus(); return; }
      showCc(show);
      if (show) cc.focus();
    });
    body.appendChild(fields);

    // ---------- toolbar ----------
    const toolbar = el("div", "compose-toolbar");
    const stateButtons = [];
    // Letter-style labels read better than glyphs in a text editor.
    for (const [cmd, label, title, cls] of [
      ["bold", "B", "Bold (Ctrl+B)", "fmt-bold"],
      ["italic", "I", "Italic (Ctrl+I)", "fmt-italic"],
      ["underline", "U", "Underline (Ctrl+U)", "fmt-underline"],
      ["strikeThrough", "S", "Strikethrough", "fmt-strike"],
      ["insertUnorderedList", "•", "Bulleted list", "fmt-list"],
      ["insertOrderedList", "1.", "Numbered list", "fmt-number"],
      ["formatBlock:blockquote", "❝", "Quote", "fmt-quote"],
      ["formatBlock:pre", "</>", "Code block", "fmt-code"],
    ]) {
      const b = el("button", "compose-tool " + cls);
      b.type = "button";
      b.title = title;
      b.setAttribute("aria-label", title);
      b.appendChild(el("span", "compose-tool-label", label));
      b.addEventListener("mousedown", (e) => e.preventDefault());
      b.addEventListener("click", () => { execEditor(cmd, editor); syncToolState(); });
      toolbar.appendChild(b);
      if (!cmd.includes(":")) stateButtons.push([b, cmd]);
    }
    toolbar.appendChild(el("div", "compose-tool-divider"));
    const tool = (iconName, title, fn) => {
      const b = iconBtn(iconName, title);
      b.className = "compose-tool";
      b.addEventListener("mousedown", (e) => e.preventDefault());
      b.addEventListener("click", fn);
      toolbar.appendChild(b);
      return b;
    };
    tool("link", "Insert link", () => {
      const url = (prompt("Link address", "https://") || "").trim();
      if (!url || url === "https://") return;
      if (!/^(https?:|mailto:|tel:)/i.test(url)) { toast("Links must start with https:// or mailto:", true); return; }
      editor.focus();
      if (String(document.getSelection())) execEditor("createLink", editor, url);
      else execEditor("insertHTML", editor, `<a href="${esc(url)}">${esc(url)}</a>`);
    });
    tool("image", "Insert image", () => pickFiles(true));
    const sourceBtn = tool("code", "Edit HTML source", () => toggleSource());
    tool("eraser", "Clear formatting", () => {
      execEditor("removeFormat", editor);
      execEditor("formatBlock", editor, "div");
    });
    toolbar.appendChild(el("div", "compose-tool-spacer"));
    toolbar.appendChild(textBtn("Attach", "small ghost", "paperclip", () => pickFiles(false)));
    body.appendChild(toolbar);

    // ---------- editor ----------
    const editorWrap = el("div", "compose-editor-wrap");
    const editor = el("div", "compose-editor");
    editor.setAttribute("contenteditable", "true");
    editor.setAttribute("role", "textbox");
    editor.setAttribute("aria-multiline", "true");
    editor.setAttribute("aria-label", "Message text");
    editor.dataset.placeholder = "Write your message…";
    editor.innerHTML = start.body;
    const source = el("textarea", "compose-source");
    source.setAttribute("aria-label", "HTML source");
    source.hidden = true;
    editorWrap.append(editor, source);
    body.appendChild(editorWrap);

    const attachRow = el("div", "compose-attachments");
    attachRow.hidden = true;
    body.appendChild(attachRow);

    // ---------- original message ----------
    if (!isNew) {
      const original = el("details", "compose-quote-note");
      original.appendChild(el("summary", null, mode === "forward"
        ? "The original message and its attachments are added when you send. Show it"
        : "The original message is added below your reply when you send. Show it"));
      original.addEventListener("toggle", () => {
        if (original.open && original.childElementCount === 1) showBody(original, msg, state.settings.mail.loadRemoteImages);
      });
      body.appendChild(original);
    }

    // ---------- footer ----------
    const foot = el("div", "compose-foot");
    foot.appendChild(el("span", "compose-hint", "Ctrl+Enter to send · closing keeps a draft"));
    foot.appendChild(textBtn("Discard", "ghost", null, () => {
      if (sending) { toast("The message is being sent…"); return; }
      if (dirty() && !confirm("Discard this message? The text cannot be restored.")) return;
      dropDraft();
      closeOverlay(true);
    }));
    const send = textBtn("Send", "primary", "send", () => sendMessage());
    foot.appendChild(send);
    body.appendChild(foot);

    const filePicker = el("input");
    filePicker.type = "file";
    filePicker.multiple = true;
    filePicker.hidden = true;
    body.appendChild(filePicker);
    card.appendChild(body);

    // ---------- attachments ----------
    let imagePick = false;
    filePicker.addEventListener("change", () => {
      const files = Array.from(filePicker.files || []);
      filePicker.value = "";
      addFiles(files, imagePick);
    });
    function pickFiles(inline) {
      imagePick = inline;
      filePicker.accept = inline ? "image/*" : "";
      filePicker.click();
    }

    async function addFiles(files, inline) {
      for (const file of files) {
        const total = attachments.reduce((sum, a) => sum + a.size, file.size);
        if (total > MAX_ATTACHMENTS) {
          toast(`${file.name} does not fit: attachments can have ${fmtSize(MAX_ATTACHMENTS)} in total`, true);
          continue;
        }
        const id = `${attachments.length}${Date.now().toString(36)}`;
        const att = {
          name: file.name || (inline ? "image.png" : "attachment"),
          contentType: file.type || "application/octet-stream",
          size: file.size,
          inline,
          contentId: inline ? `img${id}` : "",
        };
        try { att.dataBase64 = await fileToBase64(file); } catch { toast(`${att.name} could not be read`, true); continue; }
        if (!editor.isConnected) return; // closed meanwhile
        attachments.push(att);
        if (inline) execEditor("insertHTML", editor, `<img src="${esc(imageURL(att))}" data-cid="cid:${att.contentId}" alt="${esc(att.name)}">`);
        renderAttachments();
        autosave();
      }
    }

    function renderAttachments() {
      attachRow.hidden = attachments.length === 0;
      attachRow.replaceChildren(...attachments.map((att) => {
        const chip = el("div", "attach-chip" + (att.inline ? " inline" : ""));
        chip.appendChild(icon(att.inline ? "image" : "paperclip"));
        chip.appendChild(el("span", "attach-chip-name", att.name));
        chip.appendChild(el("span", "attach-chip-size", fmtSize(att.size)));
        const rm = el("button", "attach-chip-remove", "✕");
        rm.type = "button";
        rm.title = `Remove ${att.name}`;
        rm.setAttribute("aria-label", rm.title);
        rm.addEventListener("click", () => {
          attachments.splice(attachments.indexOf(att), 1);
          if (att.inline) editor.querySelectorAll(`img[data-cid="cid:${att.contentId}"]`).forEach((n) => n.remove());
          renderAttachments();
          autosave();
        });
        chip.appendChild(rm);
        return chip;
      }));
    }

    body.addEventListener("dragover", (e) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
      body.classList.add("dropping");
    });
    body.addEventListener("dragleave", (e) => { if (!body.contains(e.relatedTarget)) body.classList.remove("dropping"); });
    body.addEventListener("drop", (e) => {
      body.classList.remove("dropping");
      const files = Array.from((e.dataTransfer && e.dataTransfer.files) || []);
      if (!files.length) {
        if (editor.contains(e.target)) insertCopied(e, e.dataTransfer);
        return;
      }
      e.preventDefault();
      addFiles(files, false);
    });
    // insertCopied takes over from the browser when copied or dragged text
    // would load pictures from the internet.
    const insertCopied = (e, data) => {
      const html = withoutRemotePictures((data && data.getData("text/html")) || "");
      if (html === null) return;
      e.preventDefault();
      const at = e.type === "drop" && document.caretRangeFromPoint(e.clientX, e.clientY);
      if (at && editor.contains(at.startContainer)) document.getSelection().setBaseAndExtent(at.startContainer, at.startOffset, at.startContainer, at.startOffset);
      execEditor("insertHTML", editor, html);
      toast("Pictures from the internet were left out");
    };
    editor.addEventListener("paste", (e) => {
      insertCopied(e, e.clipboardData);
      if (e.defaultPrevented) return;
      const items = Array.from((e.clipboardData && e.clipboardData.items) || []);
      // Office programs offer a picture of the text as well; the text wins.
      if (items.some((i) => /^text\/(html|plain)$/.test(i.type))) return;
      const images = items.filter((i) => i.type.startsWith("image/")).map((i) => i.getAsFile()).filter(Boolean);
      if (!images.length) return;
      e.preventDefault();
      addFiles(images, true);
    });

    // ---------- draft ----------
    const content = () => {
      if (!source.hidden) return cleanHTML(source.value);
      return prepareBodyHTML(editor);
    };
    const snapshot = () => JSON.stringify([to.value, cc.value, bcc.value, subject.value, content(), attachments.map((a) => a.name)]);
    const dirty = () => snapshot() !== initial;
    const dropDraft = () => {
      autosave.cancel();
      try { localStorage.removeItem(key); } catch { /* nothing stored */ }
    };
    // saveDraft returns the attachments that could not be kept, or null when
    // nothing could be stored.
    const saveDraft = () => {
      autosave.cancel();
      if (!dirty()) { dropDraft(); return []; }
      const draft = { to: to.value, cc: cc.value, bcc: bcc.value, subject: subject.value, body: content() };
      const small = attachments.filter((a) => a.size < MAX_DRAFT_FILE);
      for (const kept of [small, []]) {
        try {
          const lost = attachments.filter((a) => !kept.includes(a));
          localStorage.setItem(key, JSON.stringify({ ...draft, attachments: kept, lost: lost.map((a) => a.name) }));
          return lost;
        } catch { /* storage is full: try without attachments */ }
      }
      return null;
    };
    autosave = debounce(saveDraft, 800, 3000);
    initial = snapshot();
    const saved = loadDraft(key);
    if (saved) {
      to.value = saved.to || "";
      cc.value = saved.cc || "";
      bcc.value = saved.bcc || "";
      subject.value = saved.subject || "";
      attachments.push(...(saved.attachments || []));
      editor.innerHTML = cleanHTML(saved.body);
      editor.querySelectorAll("img[data-cid]").forEach((img) => {
        const att = attachments.find((a) => "cid:" + a.contentId === img.dataset.cid);
        if (att) img.src = imageURL(att); else img.remove();
      });
      showCc(!!(cc.value || bcc.value));
      renderAttachments();
      if ((saved.lost || []).length) toast(`Your unsent message was restored. Attach again: ${saved.lost.join(", ")}`, true);
      else toast("Your unsent message was restored");
    }
    body.addEventListener("input", () => autosave());
    body.addEventListener("change", () => autosave());

    leave = () => {
      if (sending) { toast("The message is being sent…"); return false; }
      const lost = saveDraft();
      if (lost && !lost.length) {
        if (dirty()) toast("Draft kept — it opens again with " + (isNew ? "“New message”" : `“${mode === "reply" ? "Reply" : "Forward"}”`));
        return true;
      }
      return confirm(lost
        ? `The text is kept as a draft, but not: ${lost.map((a) => a.name).join(", ")}. Close anyway?`
        : "The draft could not be stored. Close and lose the text?");
    };

    // ---------- behaviour ----------
    function toggleSource() {
      const show = source.hidden;
      if (show) source.value = prettifyHTML(prepareBodyHTML(editor));
      else applySource();
      source.hidden = !show;
      editor.hidden = show;
      sourceBtn.classList.toggle("active", show);
      (show ? source : editor).focus();
    }

    function applySource() {
      editor.innerHTML = cleanHTML(source.value);
      editor.querySelectorAll("img").forEach((img) => {
        const att = attachments.find((a) => a.inline && "cid:" + a.contentId === img.getAttribute("src"));
        if (att) { img.dataset.cid = "cid:" + att.contentId; img.src = imageURL(att); }
      });
    }

    function syncToolState() {
      for (const [b, cmd] of stateButtons) {
        try { b.classList.toggle("active", document.queryCommandState(cmd)); } catch { /* unsupported */ }
      }
    }
    editor.addEventListener("keyup", syncToolState);
    editor.addEventListener("mouseup", syncToolState);

    async function sendMessage() {
      if (sending) return;
      const lists = { to: splitAddresses(to.value), cc: splitAddresses(cc.value), bcc: splitAddresses(bcc.value) };
      if (!lists.to.length && !lists.cc.length && !lists.bcc.length) {
        toast("Add at least one recipient", true);
        to.focus();
        return;
      }
      for (const [name, input] of [["to", to], ["cc", cc], ["bcc", bcc]]) {
        const wrong = lists[name].find((a) => !isAddress(a));
        if (!wrong) continue;
        toast(`“${wrong}” is not a valid email address`, true);
        if (name !== "to") showCc(true);
        input.focus();
        return;
      }
      if (!subject.value.trim() && !confirm("Send this message without a subject?")) { subject.focus(); return; }
      const message = {
        account, ...lists, subject: subject.value, body: content(), html: true,
        attachments: serializeAttachments(attachments),
      };
      if (!isNew) Object.assign(message, { folder: msg.folder, id: msg.id, all: !!all });

      sending = true;
      send.disabled = true;
      send.querySelector("span").textContent = "Sending…";
      try {
        await sendJSON("POST", isNew ? "/api/mail/send" : `/api/mail/${mode}`, message);
      } catch (e) {
        sending = false;
        send.disabled = false;
        send.querySelector("span").textContent = "Send";
        saveDraft();
        toast("Not sent: " + explain(e), true);
        return;
      }
      dropDraft();
      finishOverlay(seq);
      toast("Message sent");
    }
    body.addEventListener("keydown", (e) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
        e.preventDefault();
        sendMessage();
      }
    });

    [to, cc, bcc].forEach(attachSuggestions);
    if (to.value) focusStart(editor);
    else to.focus();
  }, {
    leave: () => leave(),
    closed: () => autosave.cancel(),
  });
}

// focusStart puts the cursor before everything, above a signature.
function focusStart(editor) {
  editor.focus();
  const range = document.createRange();
  range.setStart(editor, 0);
  const selection = document.getSelection();
  selection.removeAllRanges();
  selection.addRange(range);
}

function imageURL(att) { return `data:${att.contentType};base64,${att.dataBase64}`; }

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
  // Copied into an inert document, or the cid: addresses would be requested.
  const copy = document.implementation.createHTMLDocument("").importNode(editor, true);
  copy.querySelectorAll("img[data-cid]").forEach((img) => img.setAttribute("src", img.dataset.cid));
  return copy.innerHTML;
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

// prettifyHTML puts block elements on their own lines (readability only).
function prettifyHTML(html) {
  return html.replace(/(<\/(?:div|p|li|ul|ol|table|tr|h\d|blockquote|pre)>|<br>)(?!\n)/gi, "$1\n").trim();
}
