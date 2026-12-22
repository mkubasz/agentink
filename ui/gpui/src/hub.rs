use agentink_gpui::panel_url;
use std::{
    env, fs,
    io::{self, BufRead, BufReader, Read},
    path::Path,
    process::{Child, Command, Stdio},
    sync::mpsc,
    thread,
    time::{Duration, Instant},
};
use tempfile::TempDir;
use url::Url;

pub struct Hub {
    child: Child,
    reader: Option<thread::JoinHandle<()>>,
    _preview: Option<TempDir>,
}

impl Hub {
    pub fn start(preview: bool) -> io::Result<(Self, Url)> {
        let binary = env::current_exe()?.with_file_name(format!("agentink-service{}", env::consts::EXE_SUFFIX));
        Self::launch(&binary, preview)
    }

    fn launch(binary: &Path, preview: bool) -> io::Result<(Self, Url)> {
        let temporary = preview
            .then(|| tempfile::Builder::new().prefix("agentink-gpui-").tempdir())
            .transpose()?;
        let home = match &temporary {
            Some(dir) => dir.path().to_owned(),
            None => dirs::data_local_dir()
                .ok_or_else(|| io::Error::other("no local data directory"))?
                .join("com.aispiritlabs.agentink.gpui/hub"),
        };
        fs::create_dir_all(&home)?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&home, fs::Permissions::from_mode(0o700))?;
        }
        let child = Command::new(binary)
            .current_dir(&home)
            .env_clear()
            .env("HOME", &home)
            .env("PATH", env::var_os("PATH").unwrap_or_default())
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
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .spawn()?;
        let mut hub = Self {
            child,
            reader: None,
            _preview: temporary,
        };
        let stdout = hub.child.stdout.take().expect("piped stdout");
        let (tx, rx) = mpsc::channel();
        hub.reader = Some(thread::Builder::new().spawn(move || {
            let mut stream = BufReader::new(stdout);
            for line in stream.by_ref().lines().map_while(Result::ok) {
                if let Some(url) = panel_url(&line) {
                    let _ = tx.send(url);
                    break;
                }
            }
            drop(tx);
            let _ = io::copy(&mut stream, &mut io::sink());
        })?);
        let url = rx
            .recv_timeout(Duration::from_secs(15))
            .map_err(|err| match err {
                mpsc::RecvTimeoutError::Timeout => {
                    io::Error::new(io::ErrorKind::TimedOut, "agentink-service startup timed out")
                }
                mpsc::RecvTimeoutError::Disconnected => {
                    io::Error::other("agentink-service exited before announcing its panel")
                }
            })?;
        Ok((hub, url))
    }

    pub fn running(&mut self) -> bool {
        matches!(self.child.try_wait(), Ok(None))
    }

    fn stop(&mut self) {
        if matches!(self.child.try_wait(), Ok(Some(_))) {
            return;
        }
        #[cfg(unix)]
        {
            use rustix::process::{Pid, Signal, kill_process};
            // Only this owner reaps the child, so its PID cannot be reused before wait.
            if let Some(pid) = Pid::from_raw(self.child.id() as i32)
                && kill_process(pid, Signal::TERM).is_ok()
            {
                let deadline = Instant::now() + Duration::from_secs(12);
                while Instant::now() < deadline {
                    if matches!(self.child.try_wait(), Ok(Some(_))) {
                        return;
                    }
                    thread::sleep(Duration::from_millis(40));
                }
            }
        }
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

impl Drop for Hub {
    fn drop(&mut self) {
        self.stop();
        if let Some(reader) = self.reader.take() {
            let _ = reader.join();
        }
    }
}

#[cfg(unix)]
#[test]
fn early_exit_is_not_a_timeout() {
    let result = Hub::launch(Path::new("/bin/false"), true);
    let err = result.err().expect("early exit must fail");
    assert_eq!(err.kind(), io::ErrorKind::Other);
    assert!(err.to_string().contains("before announcing"));
}

#[test]
#[ignore = "requires the adjacent agentink-service built by just gpui-test"]
fn preview_lifecycle() {
    let binary = Path::new(env!("CARGO_MANIFEST_DIR")).join("../../.bin/gpui/agentink-service");
    let (mut hub, url) = Hub::launch(&binary, true).unwrap();
    let path = hub._preview.as_ref().unwrap().path().to_owned();
    assert!(hub.running());
    assert!(path.is_dir());
    assert_eq!(url.host_str(), Some("127.0.0.1"));
    drop(hub);
    assert!(!path.exists());
}
