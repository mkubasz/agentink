//! Benchmark fixture for ADR 0048: a native GPUI window with a virtualised list of 200 rows,
//! the same content as `desktop/wails/cmd/fluidui-bench`. No hub and no WebView. Prints the time
//! from `main` to the first render once, then runs until the window closes.
use gpui_kit::*;
use std::time::Instant;

const ROWS: usize = 200;

struct Inbox {
    started: Instant,
    reported: bool,
}

impl Render for Inbox {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        if !self.reported {
            self.reported = true;
            println!("first_render_ms={}", self.started.elapsed().as_millis());
        }
        div()
            .size_full()
            .bg(rgb(0xffffff))
            .text_color(rgb(0x111111))
            .flex()
            .flex_col()
            .p_4()
            .gap_3()
            .child(div().text_lg().child(format!("{ROWS} open · {} critical", ROWS / 10)))
            .child(
                uniform_list(
                    "rows",
                    ROWS,
                    cx.processor(|_this, range: std::ops::Range<usize>, _window, _cx| {
                        range
                            .map(|ix| {
                                let critical = ix % 10 == 0;
                                let label = if critical { "● " } else { "" };
                                div()
                                    .id(ix)
                                    .p_2()
                                    .child(format!("{label}project-{} · Question title {ix}", ix % 7))
                                    .child(div().text_color(rgb(0x777777)).child(format!("choice · q-{ix:04}")))
                            })
                            .collect::<Vec<_>>()
                    }),
                )
                .flex_1(),
            )
    }
}

fn main() {
    let started = Instant::now();
    #[cfg(target_os = "linux")]
    let app = platform::linux(WindowingModes::X11);
    #[cfg(not(target_os = "linux"))]
    let app = gpui_kit::application();
    app.run(move |cx| {
        gpui_kit::init(cx);
        let bounds = Bounds::centered(None, size(px(560.0), px(640.0)), cx);
        cx.on_window_closed(|cx, _| cx.quit()).detach();
        gpui_kit::open_window(
            WindowOptions {
                window_bounds: Some(WindowBounds::Windowed(bounds)),
                ..Default::default()
            },
            cx,
            move |_, cx| cx.new(|_| Inbox { started, reported: false }),
        )
        .detach();
    });
}
