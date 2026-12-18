use std::{error::Error, io, sync::Mutex, time::Duration};
use tauri::{async_runtime, Manager, RunEvent, Url, WebviewUrl, WebviewWindowBuilder};
use tauri_plugin_shell::{
    process::{CommandChild, CommandEvent},
    ShellExt,
};
use tempfile::TempDir;

struct Preview {
    child: CommandChild,
    home: TempDir,
}

impl Preview {
    fn stop(self) {
        if let Err(err) = self.child.kill() {
            eprintln!("Could not stop preview inkd: {err}");
        }
        if let Err(err) = self.home.close() {
            eprintln!("Could not remove preview profile: {err}");
        }
    }
}

fn panel_url(line: &[u8]) -> Option<Url> {
    let port = std::str::from_utf8(line)
        .ok()?
        .trim_end()
        .strip_prefix("browser panel at http://127.0.0.1:")?
        .parse::<std::num::NonZeroU16>()
        .ok()?;
    Url::parse(&format!("http://127.0.0.1:{port}/")).ok()
}

fn start(app: &mut tauri::App) -> Result<(), Box<dyn Error>> {
    let home = tempfile::Builder::new()
        .prefix("agentink-preview-")
        .tempdir()?;
    let (mut events, child) = app
        .shell()
        .sidecar("inkd")?
        .env_clear()
        .env("HOME", home.path())
        .current_dir(home.path())
        .arg("--data")
        .arg(home.path().join("data"))
        .arg("--socket")
        .arg(home.path().join("hub.sock"))
        .args([
            "--http-listen",
            "127.0.0.1:0",
            "--webdav-listen",
            "off",
            "--obsidian-backup",
            "off",
            "--rex-bin",
            "off",
            "--render",
            "off",
            "--enable-agent-launch=false",
            "--steward-offline",
        ])
        .kill_on_drop(true)
        .spawn()?;
    let preview = Preview { child, home };
    let url = async_runtime::block_on(async {
        tokio::time::timeout(Duration::from_secs(15), async {
            while let Some(event) = events.recv().await {
                match event {
                    CommandEvent::Stdout(line) => {
                        if let Some(url) = panel_url(&line) {
                            return Ok(url);
                        }
                    }
                    CommandEvent::Terminated(_) | CommandEvent::Error(_) => break,
                    _ => {}
                }
            }
            Err(io::Error::other("inkd exited before announcing its panel"))
        })
        .await
        .map_err(|_| io::Error::new(io::ErrorKind::TimedOut, "inkd startup timed out"))?
    })?;
    let origin = url.origin();
    WebviewWindowBuilder::new(app, "main", WebviewUrl::External(url))
        .title("AgentInk — Temporary preview (data deleted on exit)")
        .inner_size(1200.0, 800.0)
        .on_navigation(move |next| next.origin() == origin)
        .on_new_window(|_, _| tauri::webview::NewWindowResponse::Deny)
        .build()?;
    app.manage(Mutex::new(Some(preview)));
    let handle = app.handle().clone();
    // Drain both pipes even after startup so logging cannot block inkd.
    async_runtime::spawn(async move {
        while let Some(event) = events.recv().await {
            if matches!(event, CommandEvent::Terminated(_) | CommandEvent::Error(_)) {
                break;
            }
        }
        if handle
            .state::<Mutex<Option<Preview>>>()
            .lock()
            .unwrap()
            .is_some()
        {
            eprintln!("Preview inkd stopped unexpectedly");
            handle.exit(1);
        }
    });
    Ok(())
}

fn main() -> Result<(), Box<dyn Error>> {
    if std::env::args_os().nth(1).as_deref() != Some(std::ffi::OsStr::new("--preview")) {
        return Err(
            "Run with --preview for a temporary profile. Changes are deleted on exit.".into(),
        );
    }
    tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .setup(start)
        .build(tauri::generate_context!())?
        .run(|handle, event| {
            if let RunEvent::Exit = event {
                let state = handle.state::<Mutex<Option<Preview>>>();
                let preview = state.lock().unwrap().take();
                if let Some(preview) = preview {
                    preview.stop();
                }
            }
        });
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accepts_only_child_loopback_announcement() {
        assert_eq!(
            panel_url(b"browser panel at http://127.0.0.1:12345\n")
                .unwrap()
                .port(),
            Some(12345)
        );
        for address in [
            "127.0.0.1:0",
            "127.0.0.1:65536",
            "localhost:8090",
            "127.0.0.1:80@other.test",
            "127.0.0.1:80/path",
        ] {
            assert!(panel_url(format!("browser panel at http://{address}").as_bytes()).is_none());
        }
    }
}
