#[cfg(target_os = "linux")]
#[path = "../../webkit_zoom.rs"]
mod webkit_zoom;

use std::{error::Error, io, sync::Mutex, time::Duration};
use tauri::{async_runtime, Manager, RunEvent, Url, WebviewUrl, WebviewWindowBuilder};
use tauri_plugin_shell::{
    process::{CommandChild, CommandEvent},
    ShellExt,
};
use tempfile::TempDir;

struct Session {
    child: CommandChild,
    _temporary: Option<TempDir>,
    #[cfg(target_os = "linux")]
    pidfd: std::os::fd::OwnedFd,
    exited: std::sync::mpsc::Receiver<()>,
}

impl Session {
    fn stop(self) {
        #[cfg(target_os = "linux")]
        if rustix::process::pidfd_send_signal(&self.pidfd, rustix::process::Signal::TERM).is_ok()
            && self.exited.recv_timeout(Duration::from_secs(12)).is_ok()
        {
            return;
        }
        if let Err(err) = self.child.kill() {
            eprintln!("Could not stop agentink-service: {err}");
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
    let preview = std::env::args_os().any(|arg| arg == "--preview");
    let temporary = preview
        .then(|| {
            tempfile::Builder::new()
                .prefix("agentink-preview-")
                .tempdir()
        })
        .transpose()?;
    let home = match &temporary {
        Some(dir) => dir.path().to_owned(),
        None => app.path().app_data_dir()?.join("hub"),
    };
    std::fs::create_dir_all(&home)?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&home, std::fs::Permissions::from_mode(0o700))?;
    }
    let (mut events, child) = app
        .shell()
        .sidecar("agentink-service")?
        .env_clear()
        .env("HOME", &home)
        .env("PATH", std::env::var_os("PATH").unwrap_or_default())
        .current_dir(&home)
        .arg("--data")
        .arg(home.join("data"))
        .arg("--socket")
        .arg(home.join("hub.sock"))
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
    #[cfg(target_os = "linux")]
    let pidfd = rustix::process::pidfd_open(
        rustix::process::Pid::from_raw(child.pid() as i32).ok_or("invalid agentink-service pid")?,
        rustix::process::PidfdFlags::empty(),
    )?;
    let (notify, exited) = std::sync::mpsc::channel();
    let session = Session {
        child,
        _temporary: temporary,
        exited,
        #[cfg(target_os = "linux")]
        pidfd,
    };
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
            Err(io::Error::other("agentink-service exited before announcing its panel"))
        })
        .await
        .map_err(|_| io::Error::new(io::ErrorKind::TimedOut, "agentink-service startup timed out"))?
    })?;
    let origin = url.origin();
    let _window = WebviewWindowBuilder::new(app, "main", WebviewUrl::External(url))
        .maximized(true)
        .title(if preview {
            "AgentInk — Temporary preview (data deleted on exit)"
        } else {
            "AgentInk"
        })
        .resizable(true)
        .initialization_script("window.agentInkNative = true;")
        .on_navigation(move |next| next.origin() == origin)
        .on_new_window(|_, _| tauri::webview::NewWindowResponse::Deny)
        .build()?;
    #[cfg(target_os = "linux")]
    _window.with_webview(|view| webkit_zoom::install(&view.inner()))?;
    app.manage(Mutex::new(Some(session)));
    let handle = app.handle().clone();
    // Drain both pipes even after startup so logging cannot block agentink-service.
    async_runtime::spawn(async move {
        while let Some(event) = events.recv().await {
            if matches!(event, CommandEvent::Terminated(_) | CommandEvent::Error(_)) {
                break;
            }
        }
        let _ = notify.send(());
        if handle
            .state::<Mutex<Option<Session>>>()
            .lock()
            .unwrap()
            .is_some()
        {
            eprintln!("AgentInk hub stopped unexpectedly");
            handle.exit(1);
        }
    });
    Ok(())
}

fn main() -> Result<(), Box<dyn Error>> {
    tauri::Builder::default()
        .plugin(tauri_plugin_shell::init())
        .setup(start)
        .build(tauri::generate_context!())?
        .run(|handle, event| {
            if let RunEvent::Exit = event {
                let state = handle.state::<Mutex<Option<Session>>>();
                let session = state.lock().unwrap().take();
                if let Some(session) = session {
                    session.stop();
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
