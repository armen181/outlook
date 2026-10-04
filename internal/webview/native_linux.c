// Implementation of the GTK3 + WebKitGTK window helpers.
#include "native_linux.h"

// Run the registered Go capture callback (declared by cgo //export).
extern void ogCaptureHook(char *uri, void *data);

// Microsoft sign-in hosts stay inside the app window (the Android-style flow
// navigates there and returns via the app's own redirect).
gboolean og_is_signin_host(const char *uri) {
	static const char *hosts[] = {
		"https://login.microsoftonline.com/",
		"https://login.microsoft.com/",
		"https://login.live.com/",
		"https://login.windows.net/",
		"https://login.microsoftonline.us/",
		"https://login.microsoftonline-p.com/",
		"https://device.login.microsoftonline.com/",
		NULL,
	};
	for (int i = 0; hosts[i] != NULL; i++) {
		if (g_str_has_prefix(uri, hosts[i])) {
			return TRUE;
		}
	}
	return FALSE;
}

gboolean og_on_delete(GtkWidget *widget, GdkEvent *event, gpointer data) {
	og_webview *w = (og_webview *)data;
	if (w->close_to_tray && !w->quitting) {
		gtk_widget_hide(w->window);
		return TRUE; // keep running in the tray
	}
	gtk_main_quit();
	return FALSE;
}

// Launch a URL in the user's default browser (no GTK portal dependency, so
// $BROWSER and desktop handlers both work).
void og_open_external(const char *uri) {
	if (uri == NULL || *uri == '\0') {
		return;
	}
	if (g_str_has_prefix(uri, "about:") || g_str_has_prefix(uri, "data:") ||
	    g_str_has_prefix(uri, "blob:")) {
		return;
	}
	gchar *argv[] = { (gchar *)"xdg-open", (gchar *)uri, NULL };
	GError *err = NULL;
	if (!g_spawn_async(NULL, argv, NULL,
	                   G_SPAWN_SEARCH_PATH | G_SPAWN_STDOUT_TO_DEV_NULL | G_SPAWN_STDERR_TO_DEV_NULL,
	                   NULL, NULL, NULL, &err)) {
		g_printerr("og_open_external: spawn failed: %s\n", err ? err->message : "?");
		if (err) g_error_free(err);
	}
}

// Open external links in the user's browser instead of inside the app window.
gboolean og_on_decide_policy(WebKitWebView *webview, WebKitPolicyDecision *decision,
                                    WebKitPolicyDecisionType type, gpointer data) {
	if (type != WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION) {
		return FALSE;
	}
	og_webview *w = (og_webview *)data;
	WebKitNavigationAction *action = webkit_navigation_policy_decision_get_navigation_action(
		WEBKIT_NAVIGATION_POLICY_DECISION(decision));
	WebKitURIRequest *request = webkit_navigation_action_get_request(action);
	const char *uri = webkit_uri_request_get_uri(request);
	if (uri == NULL) {
		return FALSE;
	}
	// Local-only schemes (message bodies render from blob:, about:srcdoc and
	// data: URLs) are always loaded in place — they can never be "external
	// links". Intercepting them left the message pane empty.
	if (g_str_has_prefix(uri, "about:") || g_str_has_prefix(uri, "data:") ||
	    g_str_has_prefix(uri, "blob:")) {
		return FALSE;
	}
	// The app's own OAuth redirect: hand it to Go, never load it.
	if (g_str_has_prefix(uri, "msauth://") || g_str_has_prefix(uri, "msal")) {
		if (w->capture_fn != NULL) {
			ogCaptureHook((char *)uri, w->capture_data);
		}
		webkit_policy_decision_ignore(decision);
		return TRUE;
	}
	gboolean internal = (w->app_origin != NULL && g_str_has_prefix(uri, w->app_origin));
	if (!internal && og_is_signin_host(uri)) {
		return FALSE; // load the sign-in page in the app window
	}
	if (!internal) {
		og_open_external(uri);
		webkit_policy_decision_ignore(decision);
		return TRUE;
	}
	return FALSE;
}

// window.open()/target=_blank: send to the system browser, never embed a second view.
WebKitWebView *og_on_create(WebKitWebView *webview, WebKitNavigationAction *action,
                                   gpointer data) {
	WebKitURIRequest *request = webkit_navigation_action_get_request(action);
	const char *uri = webkit_uri_request_get_uri(request);
	og_open_external(uri);
	return NULL;
}

// The UI is served over the app's own URI scheme, so the desktop window needs
// no HTTP socket: fetch("/api/…") resolves to outlookgo://app/api/… and is
// answered by the Go backend in-process.
extern void ogSchemeHook(char *method, char *uri, char *body, int bodyLen, void *request, void *data);

// The UI is served over the app's own URI scheme, so the desktop window needs
// no HTTP socket: fetch("/api/…") resolves to outlookgo://app/api/… and is
// answered by the Go backend in-process. The request is ref'd so the backend
// can answer asynchronously without blocking the UI.
void og_scheme_request(WebKitURISchemeRequest *request, gpointer data) {
	const char *uri = webkit_uri_scheme_request_get_uri(request);
	const char *method = webkit_uri_scheme_request_get_http_method(request);
	GInputStream *body = webkit_uri_scheme_request_get_http_body(request);

	GByteArray *bytes = NULL;
	if (body != NULL) {
		bytes = g_byte_array_new();
		char buf[8192];
		gsize n;
		while ((n = g_input_stream_read(body, buf, sizeof buf, NULL, NULL)) > 0) {
			g_byte_array_append(bytes, (guint8 *)buf, (guint)n);
		}
	}
	g_object_ref(request);
	ogSchemeHook((char *)(method != NULL ? method : "GET"),
	             (char *)(uri != NULL ? uri : ""),
	             bytes != NULL ? (char *)bytes->data : NULL,
	             bytes != NULL ? (int)bytes->len : -1,
	             request, data);
	if (bytes != NULL) {
		g_byte_array_free(bytes, TRUE);
	}
}

// og_scheme_finish completes a queued scheme request (GTK main thread only).
void og_scheme_finish(void *request, const char *body, int length, const char *mime, int status) {
	if (request == NULL) {
		return;
	}
	WebKitURISchemeRequest *req = (WebKitURISchemeRequest *)request;
	if (status >= 400) {
		char *message = g_strdup_printf("HTTP %d", status);
		webkit_uri_scheme_request_finish_error(req, g_error_new_literal(g_quark_from_static_string("outlookgo"), status, message));
		g_free(message);
		g_object_unref(req);
		return;
	}
	gpointer copy = g_memdup2(body, (gsize)length);
	GInputStream *stream = g_memory_input_stream_new_from_data(copy, length, g_free);
	webkit_uri_scheme_request_finish(req, stream, length, mime != NULL ? mime : "application/octet-stream");
	g_object_unref(stream);
	g_object_unref(req);
}

og_webview *og_new(const char *title, int width, int height, gboolean debug) {
	gtk_init(NULL, NULL);
	og_webview *w = (og_webview *)calloc(1, sizeof(og_webview));
	// Identify as "outlookgo" so the window manager matches the window with the
	// installed .desktop entry (StartupWMClass=outlookgo) and shows its icon.
	g_set_prgname("outlookgo");
	gdk_set_program_class("outlookgo");
	gtk_window_set_default_icon_name("outlookgo");
	w->window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_icon_name(GTK_WINDOW(w->window), "outlookgo");
	gtk_window_set_title(GTK_WINDOW(w->window), title);
	gtk_window_set_default_size(GTK_WINDOW(w->window), width, height);
	gtk_window_set_position(GTK_WINDOW(w->window), GTK_WIN_POS_CENTER);
	g_signal_connect(w->window, "delete-event", G_CALLBACK(og_on_delete), w);

	w->webview = webkit_web_view_new();

	WebKitSettings *settings = webkit_settings_new();
	webkit_settings_set_enable_developer_extras(settings, debug);
	webkit_settings_set_enable_smooth_scrolling(settings, TRUE);
	// Allow window.open() without a user gesture (sign-in pages are opened from
	// async handlers); the "create" handler routes them to the system browser.
	webkit_settings_set_javascript_can_open_windows_automatically(settings, TRUE);
	webkit_web_view_set_settings(WEBKIT_WEB_VIEW(w->webview), settings);
	g_object_unref(settings);

	WebKitWebContext *appContext = webkit_web_view_get_context(WEBKIT_WEB_VIEW(w->webview));
	webkit_web_context_register_uri_scheme(appContext, "outlookgo", og_scheme_request, w, NULL);
	g_signal_connect(w->webview, "decide-policy", G_CALLBACK(og_on_decide_policy), w);
	g_signal_connect(w->webview, "create", G_CALLBACK(og_on_create), w);
	gtk_container_add(GTK_CONTAINER(w->window), w->webview);
	return w;
}

void og_set_origin(og_webview *w, const char *origin) {
	w->app_origin = g_strdup(origin);
}

void og_set_capture(og_webview *w, void *fn, void *data) {
	w->capture_fn = fn;
	w->capture_data = data;
}

// Run a Go callback on the GTK main thread after a delay.
extern void ogTimeoutHook(void *data);

gboolean og_timeout_cb(gpointer data) {
	ogTimeoutHook(data);
	return G_SOURCE_REMOVE;
}

void og_timeout(int ms, void *data) {
	g_timeout_add((guint)ms, og_timeout_cb, data);
}

typedef struct {
	GMainLoop *loop;
	char *result;
} og_eval_state;

void og_eval_done(GObject *src, GAsyncResult *res, gpointer data) {
	og_eval_state *st = (og_eval_state *)data;
	GError *err = NULL;
	JSCValue *val = webkit_web_view_evaluate_javascript_finish(WEBKIT_WEB_VIEW(src), res, &err);
	if (val != NULL) {
		char *s = jsc_value_to_string(val);
		st->result = g_strdup(s != NULL ? s : "");
		g_free(s);
		g_object_unref(val);
	} else {
		st->result = g_strdup_printf("ERR: %s", err != NULL ? err->message : "?");
		if (err != NULL) {
			g_error_free(err);
		}
	}
	g_main_loop_quit(st->loop);
}

// og_eval runs JavaScript and waits for the result. GTK main thread only.
char *og_eval(og_webview *w, const char *script) {
	og_eval_state st = {0};
	st.loop = g_main_loop_new(NULL, FALSE);
	webkit_web_view_evaluate_javascript(WEBKIT_WEB_VIEW(w->webview), script, -1,
	                                    NULL, NULL, NULL, og_eval_done, &st);
	g_main_loop_run(st.loop);
	g_main_loop_unref(st.loop);
	return st.result != NULL ? st.result : g_strdup("");
}

void og_navigate(og_webview *w, const char *uri) {
	webkit_web_view_load_uri(WEBKIT_WEB_VIEW(w->webview), uri);
}

void og_set_icon(og_webview *w, const char *path) {
	GError *err = NULL;
	gtk_window_set_icon_from_file(GTK_WINDOW(w->window), path, &err);
	if (err) {
		g_error_free(err);
	}
}

void og_show(og_webview *w) {
	gtk_widget_show_all(w->window);
	gtk_window_present(GTK_WINDOW(w->window));
}

gboolean og_idle_quit(gpointer data) {
	gtk_main_quit();
	return G_SOURCE_REMOVE;
}

void og_terminate_from_thread(og_webview *w) {
	w->quitting = TRUE;
	g_idle_add(og_idle_quit, NULL);
}

void og_set_close_to_tray(og_webview *w, gboolean v) {
	w->close_to_tray = v;
}

gboolean og_idle_load(gpointer data) {
	og_webview *w = (og_webview *)data;
	// steal_data takes the value back without running the destroy notify, so
	// exactly one owner frees it (set_data(NULL) would free it *and* the
	// explicit g_free below — a double free that aborted the app).
	char *uri = g_object_steal_data(G_OBJECT(w->window), "og-pending-uri");
	if (uri != NULL) {
		webkit_web_view_load_uri(WEBKIT_WEB_VIEW(w->webview), uri);
		g_free(uri);
	}
	return G_SOURCE_REMOVE;
}

void og_load_from_thread(og_webview *w, const char *uri) {
	g_object_set_data_full(G_OBJECT(w->window), "og-pending-uri", g_strdup(uri), g_free);
	g_idle_add(og_idle_load, w);
}

gboolean og_idle_show(gpointer data) {
	og_show((og_webview *)data);
	return G_SOURCE_REMOVE;
}

void og_show_from_thread(og_webview *w) {
	g_idle_add(og_idle_show, w);
}

void og_run(og_webview *w, gboolean show_window) {
	if (show_window) {
		og_show(w);
	} else {
		gtk_widget_show_all(w->window);
		gtk_widget_hide(w->window);
	}
	gtk_main();
}

void og_destroy(og_webview *w) {
	if (w->window) {
		gtk_widget_destroy(w->window);
		w->window = NULL;
	}
	free(w->app_origin);
	free(w);
}
