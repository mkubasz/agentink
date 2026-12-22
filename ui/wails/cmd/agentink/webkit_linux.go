package main

/*
#cgo pkg-config: gtk4 webkitgtk-6.0
#include <webkit/webkit.h>
#include <stdlib.h>

// Wails 3.1 has no Linux navigation filter. Install WebKit's policy before
// loading the hub. The validated prefix includes the slash after the port.
static gboolean policy(WebKitWebView *view, WebKitPolicyDecision *decision,
                       WebKitPolicyDecisionType type, gpointer base) {
	if (type == WEBKIT_POLICY_DECISION_TYPE_RESPONSE) return FALSE;
	if (type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION) {
		WebKitNavigationAction *action = webkit_navigation_policy_decision_get_navigation_action(
			WEBKIT_NAVIGATION_POLICY_DECISION(decision));
		const char *uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(action));
		if (uri && g_str_has_prefix(uri, base)) return FALSE;
	}
	webkit_policy_decision_ignore(decision);
	return TRUE;
}

static void zoom_message(WebKitUserContentManager *manager, JSCValue *value, WebKitWebView *view) {
	if (!jsc_value_is_number(value)) return;
	double percent = jsc_value_to_double(value);
	if (percent >= 70 && percent <= 130) webkit_web_view_set_zoom_level(view, percent / 100.0);
}

static int open_panel(GtkWidget *widget, const char *url) {
	if (!widget) return 0;
	if (WEBKIT_IS_WEB_VIEW(widget)) {
		WebKitWebView *view = WEBKIT_WEB_VIEW(widget);
		WebKitUserContentManager *manager = webkit_web_view_get_user_content_manager(view);
		g_signal_connect_object(manager, "script-message-received::agentInkZoom",
			G_CALLBACK(zoom_message), view, 0);
		webkit_user_content_manager_register_script_message_handler(manager, "agentInkZoom", NULL);
		g_object_set_data_full(G_OBJECT(view), "agentink-url", g_strdup(url), g_free);
		g_signal_connect(view, "decide-policy", G_CALLBACK(policy),
			g_object_get_data(G_OBJECT(view), "agentink-url"));
		WebKitUserScript *script = webkit_user_script_new("window.agentInkNative = 'wails';",
			WEBKIT_USER_CONTENT_INJECT_TOP_FRAME, WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
		webkit_user_content_manager_add_script(webkit_web_view_get_user_content_manager(view), script);
		webkit_user_script_unref(script);
		webkit_web_view_load_uri(view, url);
		return 1;
	}
	for (GtkWidget *child = gtk_widget_get_first_child(widget); child; child = gtk_widget_get_next_sibling(child)) {
		if (open_panel(child, url)) return 1;
	}
	return 0;
}
*/
import "C"

import "unsafe"

func loadPanel(window unsafe.Pointer, url string) bool {
	s := C.CString(url)
	defer C.free(unsafe.Pointer(s))
	return C.open_panel((*C.GtkWidget)(window), s) != 0
}
