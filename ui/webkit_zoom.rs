use webkit2gtk::glib::prelude::ObjectExt;
use webkit2gtk::{UserContentManagerExt, WebView, WebViewExt};

pub fn install(view: &WebView) {
    // GPUI Kit otherwise adds its X11 DPI estimate to GTK's own display scaling.
    view.set_zoom_level(1.0);
    let Some(manager) = view.user_content_manager() else {
        return;
    };
    let weak = view.downgrade();
    manager.connect_script_message_received(Some("agentInkZoom"), move |_, message| {
        let Some(value) = message.js_value() else {
            return;
        };
        if let (Some(view), Ok(percent @ 70..=130)) =
            (weak.upgrade(), value.to_string().parse::<u16>())
        {
            view.set_zoom_level(f64::from(percent) / 100.0);
        }
    });
    manager.register_script_message_handler("agentInkZoom");
}
