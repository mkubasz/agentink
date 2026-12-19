# Deployment configuration

- [`compose.sonar.yml`](compose.sonar.yml) starts the optional local
  SonarQube server and scanner. Run `just sonar-up`, `just sonar-scan`, and
  `just sonar-down` from the repository root. See the
  [Go quality guide](../docs/development/go-quality.md#optional-sonarqube-community).
- The standalone OpenShell [Dockerfile](../scout-lab/Dockerfile) and
  [policy](../scout-lab/openshell-policy.yaml) stay with their
  [`scout-lab/` build context](../scout-lab/README.md). For managed labs, `inkd`
  generates a separate Dockerfile and policy in each expedition workspace.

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
