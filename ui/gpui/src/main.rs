mod hub;
#[cfg(target_os = "linux")]
#[path = "../../webkit_zoom.rs"]
mod webkit_zoom;

use agentink_gpui::allowed;
use gpui_kit::*;
use gpui_webview::WebView;
use std::{cell::RefCell, env, io, rc::Rc, time::Duration};

struct Panel(Option<Entity<WebView>>);

fn initial_bounds(area: Bounds<Pixels>) -> WindowBounds {
    let window_size = size(area.size.width * 0.85, area.size.height * 0.85);
    WindowBounds::Maximized(Bounds::centered_at(area.center(), window_size))
}

impl Render for Panel {
    fn render(&mut self, _: &mut Window, _: &mut Context<Self>) -> impl IntoElement {
        div().size_full().children(self.0.clone())
    }
}

fn main() -> io::Result<()> {
    let preview = env::args_os().any(|arg| arg == "--preview");
    #[cfg(target_os = "linux")]
    let app = {
        if env::var_os("DISPLAY").is_none_or(|display| display.is_empty()) {
            return Err(io::Error::other(
                "GPUI WebView requires X11 or XWayland (DISPLAY)",
            ));
        }
        platform::linux(WindowingModes::X11)
    };
    #[cfg(not(target_os = "linux"))]
    let app = gpui_kit::application();

    let (session, panel) = hub::Hub::start(preview)?;
    let owner = Rc::new(RefCell::new(Some(session)));
    let active = owner.clone();
    let failure = Rc::new(RefCell::new(None));
    let status = failure.clone();
    app.run(move |cx| {
        gpui_kit::init(cx);
        let closing = active.clone();
        cx.on_app_quit(move |_| {
            closing.borrow_mut().take();
            async {}
        })
        .detach();
        cx.on_window_closed(|cx, _| cx.quit()).detach();
        let title = if preview {
            "AgentInk GPUI — Temporary preview (data deleted on exit)"
        } else {
            "AgentInk GPUI"
        };
        let options = WindowOptions {
            window_bounds: cx
                .primary_display()
                .map(|display| initial_bounds(display.visible_bounds())),
            titlebar: Some(TitlebarOptions {
                title: Some(title.into()),
                ..Default::default()
            }),
            app_id: Some("com.aispiritlabs.agentink.gpui".into()),
            ..Default::default()
        };
        let setup_error = status.clone();
        let window_session = active.clone();
        let window = cx.open_window(options, move |window, cx| {
            let builder = wry::WebViewBuilder::new()
                .with_incognito(preview)
                .with_initialization_script("window.agentInkNative = 'gpui';")
                .with_url(panel.as_str())
                .with_navigation_handler(move |target| allowed(&panel, &target))
                .with_new_window_req_handler(|_, _| wry::NewWindowResponse::Deny);
            let view = match WebView::build(builder, window, cx) {
                Ok(view) => {
                    #[cfg(target_os = "linux")]
                    webkit_zoom::install(&wry::WebViewExtUnix::webview(view.raw()));
                    Some(cx.new(|_| view))
                }
                Err(err) => {
                    *setup_error.borrow_mut() = Some(io::Error::other(err.to_string()));
                    cx.quit();
                    None
                }
            };
            let root = cx.new(|_| Panel(view));
            let weak = root.downgrade();
            window.on_window_should_close(cx, move |window, cx| {
                // Wry unmaps its child on drop. Let GPUI retire the frame holding
                // that child before destroying the parent X11 window.
                if let Some(root) = weak.upgrade() {
                    root.update(cx, |panel, cx| {
                        if let Some(view) = panel.0.take() {
                            view.update(cx, |view, _| view.hide());
                            cx.notify();
                        }
                    });
                }
                window_session.borrow_mut().take();
                window.on_next_frame(|window, _| {
                    window.on_next_frame(|window, _| {
                        #[cfg(target_os = "linux")]
                        if let Some(display) = gdk::Display::default() {
                            display.sync();
                        }
                        window.remove_window();
                    });
                });
                false
            });
            root
        });
        cx.spawn(async move |cx| {
            if let Err(err) = window.await {
                *status.borrow_mut() = Some(io::Error::other(err.to_string()));
                cx.update(|cx| cx.quit());
                return;
            }
            loop {
                cx.background_executor()
                    .timer(Duration::from_millis(500))
                    .await;
                let mut session = active.borrow_mut();
                let Some(hub) = session.as_mut() else { break };
                if !hub.running() {
                    drop(session);
                    *status.borrow_mut() = Some(io::Error::other("agentink-service stopped unexpectedly"));
                    cx.update(|cx| cx.quit());
                    break;
                }
            }
        })
        .detach();
    });
    owner.borrow_mut().take();
    failure.take().map_or(Ok(()), Err)
}

#[core::prelude::v1::test]
fn starts_maximized_with_centered_restore_bounds() {
    for (x, y, width, height, expected) in [
        (0., 0., 800., 600., size(px(680.), px(510.))),
        (-1920., 40., 1920., 1040., size(px(1632.), px(884.))),
    ] {
        let area = Bounds::new(point(px(x), px(y)), size(px(width), px(height)));
        let WindowBounds::Maximized(window) = initial_bounds(area) else {
            panic!("expected a maximized window");
        };
        assert_eq!(window.center(), area.center());
        assert_eq!(window.size, expected);
    }
}
