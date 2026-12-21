# Deployment configuration

- [`compose.sonar.yml`](compose.sonar.yml) starts the optional local
  SonarQube server and scanner. Run `just sonar-up`, `just sonar-scan`, and
  `just sonar-down` from the repository root. See the
  [Go quality guide](../docs/development/go-quality.md#optional-sonarqube-community).
- The standalone OpenShell [Dockerfile](../scout-lab/Dockerfile) and
  [policy](../scout-lab/openshell-policy.yaml) stay with their
  [`scout-lab/` build context](../scout-lab/README.md). For managed labs, `inkd`
  generates a separate Dockerfile and policy in each expedition workspace.

- [`encoder-inference/`](encoder-inference/server/models.lock.json) is the CPU encoder service (bi- and cross-encoders), its OpenShell policy
  and its Kubernetes manifests; run it with the [runbook](../docs/development/openshell-encoder-sandbox.md) (INK-23, ADR 0031).

## Data directories and backups

These are the current Linux defaults. Each row is a separate profile unless
explicitly noted. An empty workspace after switching editions does not mean
the previous profile was deleted.

| How AgentInk is started | Hub data (`<data>`) | Local CLI socket |
| --- | --- | --- |
| `inkd` directly or `deploy/start-local.sh` | `$XDG_DATA_HOME/agentink`, default `~/.local/share/agentink` | `$XDG_RUNTIME_DIR/agentink.sock`, or `<data>/agentink.sock` if the runtime directory is unset |
| Tauri desktop (including DEB and AppImage) | `$XDG_DATA_HOME/com.aispiritlabs.agentink/hub/data` | `hub.sock` beside `data/` |
| Wails / GPUI desktop | `$XDG_DATA_HOME/com.aispiritlabs.agentink.wails/hub/data` or `$XDG_DATA_HOME/com.aispiritlabs.agentink.gpui/hub/data`, respectively | `hub.sock` beside `data/` |
| Web user service (archive installer or Web AppImage) | `$XDG_STATE_HOME/agentink-web`, default `~/.local/state/agentink-web` | `$XDG_RUNTIME_DIR/agentink-web/inkd.sock` |
| Web system service (DEB) | `/var/lib/agentink-web` | `/run/agentink-web/inkd.sock` |
| System service installed by `deploy/install-systemd.sh` | `/var/lib/agentink` | `/run/agentink/inkd.sock` |
| Desktop preview (`--preview`) | `data/` inside a temporary directory, removed on normal exit | `hub.sock` in the same temporary directory |

On Linux, the listed desktop profiles use `~/.local/share` when
`XDG_DATA_HOME` is unset. For a directly started `inkd`, `--data` and
`--socket` override `AGENTINK_DATA` and `AGENTINK_SOCKET`, respectively.
Desktop launchers and packaged Web services supply their own explicit paths.
The packaged Web service reads settings from
`$XDG_CONFIG_HOME/agentink-web/agentink.env` (default `~/.config/agentink-web/agentink.env`)
or `/etc/agentink-web/agentink.env` for the DEB; neither is a data directory.

| Keep | What it contains |
| --- | --- |
| `<data>/projects/<slug>/events.jsonl` | Durable project event history. |
| Other profile files | Attachments, mission activity, Scout reports and lab files, orders, knowledge data, workflow presets and configuration. Back up the profile as a unit with the hub stopped. Treat provider configuration as sensitive. |
| Registered project directories | Source code and project documents such as `docs/specs/`, `docs/plans/`, and `.agentink/workflow.json`, if present. These remain in each project, not in the hub profile. |
| External configuration and imports | Separately configured files, the Web environment file, and any external sync folders with irreplaceable content. |

`<data>/hub.duckdb` is an index rebuilt by `inkd`, not a backup of the workspace.
Do not carry over sockets or lock files. In the repository, `.data/` and `.e2e/`
are local scratch locations by convention; `bin/` and `.artifacts/` contain
build output. These are not default hub profiles, but check for custom paths
and keep any diagnostic evidence you need before cleaning them up.

**When switching editions:** stop the source and destination hubs, back up both
profiles and the referenced projects, and verify the new setup before retiring
the old profile. Installers do not move existing data. Never point two running
hubs at the same writable profile.

## User setup

On Linux with systemd and [mise](https://mise.jdx.dev/) installed, run from a
trusted checkout as your normal user:

```sh
bash deploy/bootstrap-user.sh
bash deploy/start-local.sh
```

[`bootstrap-user.sh`](bootstrap-user.sh) installs the toolchain pinned in
`mise.toml`, the Go quality tools (`just go-tools`), the AgentInk binaries
(`just install`), and Typst 0.15.1. Add `~/.local/bin` to your shell's `PATH`
if `ink` is not found. [`start-local.sh`](start-local.sh) starts
`agentink-local.service` as a transient user service with no boot autostart.
An already-active user service is left alone. To stop it, run
`systemctl --user stop agentink-local.service`.

Optional: [`install-git-flow.sh`](install-git-flow.sh) installs Git Flow AVH
for the current user without sudo, using the pinned `git-flow=1.12.3-3`
package from the configured APT repositories. It does not alter any Git
branches or repository configuration.

## AgentInk as a system service

Use this mode **instead of** the user service. The installer copies `ink`
and `inkd` to `/usr/local/bin` and [`agentink.service`](agentink.service)
to `/etc/systemd/system/`. Without `--enable-now`, it only installs the
files and reloads systemd. Run the Typst script as your normal user; only its
system-wide copy needs sudo. If you have not used the user bootstrap, run
`mise install` first.

```sh
mise exec -- just build
bash deploy/install-typst.sh --system
# If the user service is running, stop it before switching:
systemctl --user stop agentink-local.service
sudo bash deploy/install-systemd.sh --enable-now
```

The installer refuses to enable the system instance while port `11975` is
occupied. No script stops another service or migrates data automatically.
The unit uses a non-root systemd identity, listens on `127.0.0.1:11975`, and
stores its own data in `/var/lib/agentink`.
The browser panel is available to users on the local machine. The socket at
`/run/agentink/inkd.sock` is owner-only. For an administrative status check:

```sh
sudo /usr/local/bin/ink --socket /run/agentink/inkd.sock status
sudo journalctl -u agentink.service -n 50
```

WebDAV, agent launches, Rex, and Obsidian backup are disabled by the unit.
Home directories are intentionally inaccessible. PDF rendering needs the
system-wide Typst executable; the user-local executable is not visible there.
Use `sudo systemctl disable --now agentink.service` to stop the service and
remove it from boot without deleting its data.
