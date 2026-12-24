// C helpers for the GTK3 + WebKitGTK window.
//
// Declarations for native_linux.c; webview_linux.go includes this header in
// its cgo preamble.
#pragma once

#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <jsc/jsc.h>

typedef struct {
	GtkWidget *window;
	GtkWidget *webview;
	char *app_origin;
	gboolean close_to_tray;
	gboolean quitting;
	void *capture_fn;      // Go callback for intercepted redirects
	gpointer capture_data;
	GtkWidget *back_bar; // leads back to the app from a sign-in page
} og_webview;

enum { OG_EVENT_HIDDEN = 0, OG_EVENT_SHOWN = 1, OG_EVENT_CRASHED = 2 };

gboolean og_is_signin_host(const char *uri);
gboolean og_on_delete(GtkWidget *widget, GdkEvent *event, gpointer data);
void og_open_external(const char *uri);
gboolean og_on_decide_policy(WebKitWebView *webview, WebKitPolicyDecision *decision,
                                    WebKitPolicyDecisionType type, gpointer data);
void og_scheme_request(WebKitURISchemeRequest *request, gpointer data);
void og_scheme_finish(void *request, const char *body, int length, const char *headers, int status);
void og_set_origin(og_webview *w, const char *origin);
void og_set_capture(og_webview *w, void *fn, void *data);
gboolean og_timeout_cb(gpointer data);
void og_timeout(int ms, uintptr_t id);
void og_run_js(og_webview *w, const char *script);
void og_unload(og_webview *w);
const char *og_downloads_dir(void);
void og_eval_done(GObject *src, GAsyncResult *res, gpointer data);
void og_navigate(og_webview *w, const char *uri);
void og_set_icon(og_webview *w, const char *path);
void og_show(og_webview *w);
gboolean og_idle_quit(gpointer data);
void og_terminate_from_thread(og_webview *w);
void og_set_close_to_tray(og_webview *w, gboolean v);
gboolean og_idle_load(gpointer data);
void og_load_from_thread(og_webview *w, const char *uri);
gboolean og_idle_show(gpointer data);
void og_show_from_thread(og_webview *w);
void og_run(og_webview *w, gboolean show_window);
void og_destroy(og_webview *w);

WebKitWebView *og_on_create(WebKitWebView *webview, WebKitNavigationAction *action,
                                   gpointer data);
og_webview *og_new(const char *title, int width, int height, gboolean debug, gboolean gpu);
char *og_eval(og_webview *w, const char *script);
