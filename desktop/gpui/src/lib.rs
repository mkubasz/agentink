use std::num::NonZeroU16;
use url::Url;

pub fn panel_url(line: &str) -> Option<Url> {
    let port = line.strip_prefix("browser panel at http://127.0.0.1:")?;
    if !port.bytes().all(|b| b.is_ascii_digit()) {
        return None;
    }
    let port = port.parse::<NonZeroU16>().ok()?;
    Url::parse(&format!("http://127.0.0.1:{port}/")).ok()
}

pub fn allowed(panel: &Url, target: &str) -> bool {
    Url::parse(target).is_ok_and(|url| {
        url.scheme() == "http"
            && url.username().is_empty()
            && url.password().is_none()
            && url.origin() == panel.origin()
    })
}

#[test]
fn only_the_announced_loopback_origin() {
    let panel = panel_url("browser panel at http://127.0.0.1:8123").unwrap();
    assert!(allowed(&panel, "http://127.0.0.1:8123/#missions"));
    for authority in [
        "127.0.0.1:0",
        "127.0.0.1:65536",
        "localhost:8123",
        "127.0.0.1:8123@other.test",
        "127.0.0.1:8123/path",
    ] {
        assert!(panel_url(&format!("browser panel at http://{authority}")).is_none());
    }
    for target in [
        "https://127.0.0.1:8123/",
        "http://127.0.0.1:8124/",
        "http://user@127.0.0.1:8123/",
        "file:///tmp/test",
        "about:blank",
    ] {
        assert!(!allowed(&panel, target));
    }
}
