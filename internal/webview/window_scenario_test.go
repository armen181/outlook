package webview

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"outlookgo/internal/auth"
	"outlookgo/internal/config"
	"outlookgo/internal/server"
	"strings"
	"time"
)

// runAppWindowScenario runs the whole app inside this (child) process: a fake
// Microsoft Graph, the real HTTP server, and the real GTK window.
func runAppWindowScenario() int {
	dir, err := os.MkdirTemp("", "outlookgo-appwin")
	if err != nil {
		return 2
	}
	defer os.RemoveAll(dir)
	os.Setenv("OUTLOOKGO_CONFIG_DIR", dir)

	graph := newFakeGraph()
	defer graph.Close()
	os.Setenv("OUTLOOKGO_GRAPH_BASE", graph.URL+"/v1.0")

	// One signed-in account.
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	acct := config.Account{
		Name: "work", Email: "alice@example.com", Protocol: config.ProtocolGraph,
		AuthMethod: config.AuthOAuth, Tenant: "consumers", Cloud: "public", ClientID: "graph",
	}
	cfg.AddOrUpdate(acct)
	cfg.DefaultAccount = acct.Email
	if err := cfg.Save(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err := auth.SaveToken(acct.Key(), &auth.Token{
		AccessToken: "TEST-TOKEN", RefreshToken: "R", ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	// The desktop UI is served over the app's own scheme — no HTTP socket.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := server.New(cfg)

	w := New("app-window-test", 1100, 760, Options{})
	defer w.Destroy()
	w.SetAppOrigin("outlookgo://app")
	w.SetSchemeHandler(srv.SchemeHandler(ctx))
	w.Navigate("outlookgo://app/?shell=desktop")
	// Wait for the mailbox, open the first message, then inspect the pane.
	var step func(int)
	step = func(attempt int) {
		if attempt > 24 {
			fmt.Printf("APPFRAME=timeout\n")
			w.Terminate()
			return
		}
		rows := strings.TrimSpace(w.EvalJS("String(document.querySelectorAll('#message-list .row').length)"))
		if rows == "" || rows == "0" {
			w.After(500, func() { step(attempt + 1) })
			return
		}
		w.EvalJS("document.querySelector('#message-list .row').click(); 'ok'")
		w.After(3000, func() {
			// Measure against the CARD: the frame must fill the sheet's height,
			// not just its own content (that was the "unused space" bug).
			res := w.EvalJS(`String(JSON.stringify((() => {
				const card = document.getElementById('overlay-card');
				const sheet = document.querySelector('.sheet-body');
				const frame = document.querySelector('.msg-body-html');
				const bottom = (el) => el ? el.getBoundingClientRect().bottom : -1;
				return {
					frame: !!frame,
					text: !!document.querySelector('.msg-body-text'),
					resize: getComputedStyle(card).resize,
					gap: (frame && card) ? Math.round(bottom(card) - bottom(frame)) : -1,
					sheetGap: (sheet && card) ? Math.round(bottom(card) - bottom(sheet)) : -1,
				};
			})()))`)
			var probe struct {
				Frame    bool   `json:"frame"`
				Text     bool   `json:"text"`
				Resize   string `json:"resize"`
				Gap      int    `json:"gap"`
				SheetGap int    `json:"sheetGap"`
			}
			_ = json.Unmarshal([]byte(res), &probe)
			if probe.Resize != "both" {
				fmt.Printf("APPRESIZE=%s\n", probe.Resize)
			} else {
				fmt.Printf("APPRESIZE=both\n")
			}
			// The rendered message should use the sheet's height (a small gap is
			// fine; a large one means the frame is not filling the space).
			if probe.Gap >= 0 && probe.Gap <= 40 && probe.SheetGap >= 0 && probe.SheetGap <= 24 {
				fmt.Printf("APPFILL=ok gap=%d sheet=%d\n", probe.Gap, probe.SheetGap)
			} else {
				fmt.Printf("APPFILL=bad gap=%d sheet=%d\n", probe.Gap, probe.SheetGap)
			}
			switch {
			case probe.Frame:
				fmt.Printf("APPFRAME=frame\n")
			case probe.Text:
				fmt.Printf("APPFRAME=fallback\n")
			default:
				fmt.Printf("APPFRAME=missing rows=%s\n", w.EvalJS("String(document.body.innerText).slice(0,80)"))
			}

			// Check the calendar opens in the configured default view (week).
			w.EvalJS("document.querySelector('[data-view=calendar]').click(); 'ok'")
			w.After(2000, func() {
				fmt.Printf("APPCAL=%s\n", w.EvalJS(`String(JSON.stringify({
					weekActive: document.getElementById('cal-view-week').classList.contains('active'),
					weekVisible: !document.getElementById('cal-week').hidden,
					monthVisible: !document.getElementById('cal-grid').hidden
				}))`))
				// Back to mail: infinite scroll must pull the next page.
				w.EvalJS("document.querySelector('[data-view=mail]').click(); 'ok'")
				w.After(1500, func() {
					fmt.Printf("APPDIAG=%s\n", w.EvalJS(`String(JSON.stringify((() => {
						const l = document.getElementById('message-list');
						return {rows: l.querySelectorAll('.row').length, cursor: !!state.nextCursor,
							scrollH: l.scrollHeight, clientH: l.clientHeight, top: l.scrollTop,
							loadingPill: !document.getElementById('list-loading').hidden};
					})()))`))
					before := w.EvalJS("String(document.querySelectorAll('#message-list .row').length)")
					// A hidden window throttles scroll events, so scroll and
					// dispatch one explicitly (same handler as a real scroll).
					w.EvalJS(`(() => {
						const l = document.getElementById('message-list');
						l.scrollTop = l.scrollHeight;
						l.dispatchEvent(new Event('scroll'));
						return 'scrolled';
					})()`)
					w.After(2500, func() {
						after := w.EvalJS("String(document.querySelectorAll('#message-list .row').length)")
						fmt.Printf("APPSCROLL=%s->%s\n", before, after)
						// Adding an account from a signed-in state must be
						// reversible ("Back to mailbox").
						probe := w.EvalJS(`String(JSON.stringify((() => {
							const before = state.account && state.account.email;
							showLogin();
							const backVisible = !document.getElementById('l-back').hidden;
							const loginVisible = !document.getElementById('view-login').hidden;
							document.getElementById('l-back').click();
							const mailVisible = !document.getElementById('view-mail').hidden;
							const restored = state.account && state.account.email;
							return { backVisible, loginVisible, mailVisible, restored: restored === before, before };
						})()))`)
						fmt.Printf("APPACCOUNT=%s\n", probe)

						// Composer: layout, modes, formatting, autocomplete, attach, send.
						compose := w.EvalJS(`String(JSON.stringify((() => {
							document.getElementById('compose-fab').click();
							const sheet = document.querySelector('.sheet-compose');
							const editor = document.querySelector('.compose-editor');
							const bodyEl = sheet.querySelector('.sheet-body');
							const gap = Math.round(bodyEl.getBoundingClientRect().bottom - editor.getBoundingClientRect().bottom);
							// start interacting: recipient, file, body
							const input = document.querySelector('.compose-fields .compose-field input');
							input.value = 'bo';
							input.dispatchEvent(new Event('input', {bubbles: true}));
							const fileInput = document.querySelector('input[type=file]');
							const dt = new DataTransfer();
							dt.items.add(new File(['hello world'], 'notes.txt', {type: 'text/plain'}));
							fileInput.files = dt.files;
							fileInput.dispatchEvent(new Event('change', {bubbles: true}));
							const shown = Array.from(document.querySelectorAll('.compose-toolbar .compose-tool'))
								.filter((b) => b.offsetParent !== null).length;
							return {
								sheet: !!sheet,
								editor: !!editor,
								fills: gap <= 90,
								toolbar: document.querySelectorAll('.compose-toolbar .compose-tool').length,
								shown,
							};
						})()))`)
						fmt.Printf("APPCOMPOSE=%s\n", compose)
						w.After(2000, func() {
							fmt.Printf("APPSUGGEST=%s\n", w.EvalJS(`String(JSON.stringify((() => {
								const items = document.querySelectorAll('.suggest-item').length;
								const wrap = document.querySelector('.compose-field .suggest');
								if (!wrap || !items) return { items, visible: false };
								const r = wrap.getBoundingClientRect();
								const row = wrap.parentElement.getBoundingClientRect();
								return {
									items,
									visible: wrap.offsetParent !== null && r.height > 10 && r.top >= row.bottom - 2,
									anchor: !!wrap.parentElement.closest('.compose-field.has-suggest'),
								};
							})()))`))

							inline := w.EvalJS(`String(JSON.stringify((() => {
								const div = document.createElement('div');
								div.innerHTML = '<p>hi</p><img data-cid="cid:z9" src="data:image/png;base64,AAAA">';
								const html = prepareBodyHTML(div);
								const tmp = document.createElement('div');
								tmp.innerHTML = html;
								const img = tmp.querySelector('img');
								return { src: img.getAttribute('src'), kept: !!tmp.querySelector('p') };
							})()))`)
							fmt.Printf("APPINLINE=%s\n", inline)

							// formatting + attach + send
							sent := w.EvalJS(`String(JSON.stringify((() => {
									const editor = document.querySelector('.compose-editor');
									editor.focus();
									editor.innerHTML = '<div>Hello <b>team</b>,</div>';
									const input = document.querySelector('.compose-fields .compose-field input');
									input.value = 'bob@example.com';
									const fields = document.querySelectorAll('.compose-fields .compose-field input');
									fields[3].value = 'Composer check';
									return { chips: document.querySelectorAll('.attach-chip').length };
								})()))`)
							fmt.Printf("APPMODES=%s\n", sent)

							w.After(1200, func() {
								before := w.EvalJS(`String(document.querySelectorAll('.attach-chip').length)`)
								w.EvalJS(`(() => {
										const buttons = Array.from(document.querySelectorAll('.compose-foot .btn'));
										const sendBtn = buttons.find((b) => b.textContent.includes('Send'));
										sendBtn.click();
										return 'sent';
									})()`)
								w.After(2500, func() {
									sentMu.Lock()
									payload := lastSent
									sentMu.Unlock()
									out := "APPATTACH=" + before
									if payload != nil {
										msg, _ := payload["message"].(map[string]any)
										atts, _ := msg["attachments"].([]any)
										body, _ := msg["body"].(map[string]any)
										out += fmt.Sprintf(" sent=%v attachments=%d html=%v subject=%v",
											payload["message"] != nil, len(atts), body["contentType"] == "html", msg["subject"])
									} else {
										out += " sent=false"
									}
									fmt.Printf("%s\n", out)
									w.Terminate()
								})
							})
						})
					})
				})
			})
		})
	}
	w.After(1200, func() { step(0) })
	w.Run(false)
	return 0
}
