package domain

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mkubasz/agentink/internal/platform/api"
)

const (
	// SandboxProviderOpenShell identifies the NVIDIA OpenShell sandbox runtime
	// (https://github.com/ai-openshell/openshell).
	SandboxProviderOpenShell = "openshell"
	// SandboxTemplatePython314Marimo identifies the aiwatcher-style Python 3.14 +
	// uv + uv_build + interactive Marimo research lab template.
	SandboxTemplatePython314Marimo = "python314-uv-marimo"
	// DefaultMarimoPort is the default localhost port forwarded to Marimo.
	DefaultMarimoPort = 2718
	// MaxOpenShellSandboxNameLen is the gateway's 19-character limit on sandbox names.
	MaxOpenShellSandboxNameLen = 19

	// SandboxStatusNone indicates the sandbox has not been provisioned yet.
	SandboxStatusNone = "none"
	// SandboxStatusReady indicates the lab workspace, policy, Dockerfile, and Marimo notebook exist.
	SandboxStatusReady = "ready"
	// SandboxStatusRunning indicates the sandbox command has been launched.
	SandboxStatusRunning = "running"
)

// SandboxPolicyOptions toggles default-deny egress allowlists in openshell-policy.yaml.
type SandboxPolicyOptions struct {
	AllowPyPI   bool
	AllowGitHub bool
	AllowArXiv  bool
}

// DefaultSandboxPolicyOptions returns read-only PyPI + GitHub egress for Python research labs.
func DefaultSandboxPolicyOptions() SandboxPolicyOptions {
	return SandboxPolicyOptions{
		AllowPyPI:   true,
		AllowGitHub: true,
		AllowArXiv:  false,
	}
}

// DefaultScoutLabDir is the Scout lab's build context in the sandbox catalog
// (INK-50, ADR 0036), relative to the repository root.
const DefaultScoutLabDir = "./sandboxes/catalog/templates/analytics/scout-lab"

// DefaultSandboxConfig constructs a normalized OpenShell + Python 3.14 + Marimo config.
func DefaultSandboxConfig(expID, topic string, requested *api.ScoutSandboxConfig) *api.ScoutSandboxConfig {
	cfg := api.ScoutSandboxConfig{
		Provider:   SandboxProviderOpenShell,
		Template:   SandboxTemplatePython314Marimo,
		MarimoPort: DefaultMarimoPort,
		Status:     SandboxStatusNone,
	}

	if requested != nil {
		applySandboxOverrides(&cfg, requested)
	}

	if cfg.SandboxName == "" || len(cfg.SandboxName) > MaxOpenShellSandboxNameLen {
		cfg.SandboxName = defaultSandboxName(expID, topic)
		cfg.ImageTag = "agentink/" + cfg.SandboxName + ":latest"
	}

	if cfg.ImageTag == "" {
		cfg.ImageTag = "agentink/" + cfg.SandboxName + ":latest"
	}

	cfg.MarimoURL = fmt.Sprintf("http://127.0.0.1:%d", cfg.MarimoPort)

	return &cfg
}

func applySandboxOverrides(cfg, req *api.ScoutSandboxConfig) {
	cfg.Enabled = req.Enabled
	if v := strings.TrimSpace(req.Provider); v != "" {
		cfg.Provider = v
	}

	if v := strings.TrimSpace(req.Template); v != "" {
		cfg.Template = v
	}

	if req.MarimoPort >= 1024 && req.MarimoPort <= 65535 {
		cfg.MarimoPort = req.MarimoPort
	}

	if v := strings.TrimSpace(req.SandboxName); v != "" && len(v) <= MaxOpenShellSandboxNameLen {
		cfg.SandboxName = sanitizeSandboxName(v)
	}

	if v := strings.TrimSpace(req.ImageTag); v != "" {
		cfg.ImageTag = v
	}

	if v := strings.TrimSpace(req.Status); v != "" {
		cfg.Status = v
	}

	cfg.WorkspaceDir = strings.TrimSpace(req.WorkspaceDir)
	cfg.NotebookPath = strings.TrimSpace(req.NotebookPath)
	cfg.PolicyPath = strings.TrimSpace(req.PolicyPath)
	cfg.DockerfilePath = strings.TrimSpace(req.DockerfilePath)
}

func defaultSandboxName(expID, topic string) string {
	slug := SlugifyTopic(topic)
	if len(slug) > 9 {
		slug = strings.Trim(slug[:9], "-")
	}

	suffix := strings.ToLower(strings.TrimSpace(expID))
	if len(suffix) > 6 {
		suffix = suffix[len(suffix)-6:]
	}

	if suffix != "" && slug != "" {
		return sanitizeSandboxName("sc-" + slug + "-" + suffix)
	}

	if slug != "" {
		return sanitizeSandboxName("sc-" + slug)
	}

	return sanitizeSandboxName("sc-" + suffix)
}

func sanitizeSandboxName(raw string) string {
	return slugifyASCII(raw, MaxOpenShellSandboxNameLen, "scout-lab")
}

// BuildOpenShellPolicy renders an NVIDIA OpenShell v1 declarative policy YAML
// with Landlock filesystem boundaries and default-deny network policies.
func BuildOpenShellPolicy(opts SandboxPolicyOptions) string {
	var b strings.Builder

	b.WriteString("# NVIDIA OpenShell declarative security policy for AgentInk Scout Research Lab.\n")
	b.WriteString("# Docs: https://github.com/ai-openshell/openshell\n")
	b.WriteString("version: 1\n\n")
	b.WriteString("filesystem_policy:\n")
	b.WriteString("  include_workdir: false\n")
	b.WriteString("  read_only:\n")
	b.WriteString("    - /usr\n")
	b.WriteString("    - /lib\n")
	b.WriteString("    - /lib64\n")
	b.WriteString("    - /etc\n")
	b.WriteString("    - /app\n")
	b.WriteString("  read_write:\n")
	b.WriteString("    - /sandbox\n")
	b.WriteString("    - /home/sandbox\n")
	b.WriteString("    - /tmp\n")
	b.WriteString("    - /dev/shm\n\n")
	b.WriteString("process:\n")
	b.WriteString("  run_as_user: \"1500\"\n")
	b.WriteString("  run_as_group: \"1500\"\n\n")
	b.WriteString("landlock:\n")
	b.WriteString("  compatibility: best_effort\n\n")

	if !opts.AllowPyPI && !opts.AllowGitHub && !opts.AllowArXiv {
		b.WriteString("network_policies: {}\n")

		return b.String()
	}

	b.WriteString("network_policies:\n")

	if opts.AllowPyPI {
		b.WriteString("  pypi_readonly:\n")
		b.WriteString("    name: pypi_readonly\n")
		b.WriteString("    endpoints:\n")
		b.WriteString("      - host: pypi.org\n")
		b.WriteString("        port: 443\n")
		b.WriteString("        protocol: rest\n")
		b.WriteString("        enforcement: enforce\n")
		b.WriteString("        access: read-only\n")
		b.WriteString("      - host: files.pythonhosted.org\n")
		b.WriteString("        port: 443\n")
		b.WriteString("        protocol: rest\n")
		b.WriteString("        enforcement: enforce\n")
		b.WriteString("        access: read-only\n")
		b.WriteString("    binaries:\n")
		b.WriteString("      - path: /bin/uv\n")
		b.WriteString("      - path: /app/.venv/bin/python\n")
	}

	if opts.AllowGitHub {
		b.WriteString("  github_readonly:\n")
		b.WriteString("    name: github_readonly\n")
		b.WriteString("    endpoints:\n")
		b.WriteString("      - host: api.github.com\n")
		b.WriteString("        port: 443\n")
		b.WriteString("        protocol: rest\n")
		b.WriteString("        enforcement: enforce\n")
		b.WriteString("        access: read-only\n")
		b.WriteString("    binaries:\n")
		b.WriteString("      - path: /app/.venv/bin/python\n")
		b.WriteString("      - path: /usr/bin/curl\n")
	}

	if opts.AllowArXiv {
		b.WriteString("  arxiv_readonly:\n")
		b.WriteString("    name: arxiv_readonly\n")
		b.WriteString("    endpoints:\n")
		b.WriteString("      - host: export.arxiv.org\n")
		b.WriteString("        port: 443\n")
		b.WriteString("        protocol: rest\n")
		b.WriteString("        enforcement: enforce\n")
		b.WriteString("        access: read-only\n")
		b.WriteString("    binaries:\n")
		b.WriteString("      - path: /app/.venv/bin/python\n")
	}

	return b.String()
}

// BuildSandboxPyproject renders an aiwatcher-style Python 3.14 + uv + uv_build + Marimo pyproject.toml.
func BuildSandboxPyproject(topic string) string {
	desc := strings.ReplaceAll(strings.TrimSpace(topic), `"`, `'`)
	if desc == "" {
		desc = "Scout research implementation lab"
	}

	return fmt.Sprintf(`[project]
name = "scout-research-lab"
version = "0.1.0"
description = "Scout Research Lab: %s"
readme = "README.md"
requires-python = ">=3.14"
license = "MIT"
dependencies = [
  "marimo>=0.26.1,<0.27",
  "orjson>=3.13,<4",
  "pydantic>=2.14,<3",
  "structlog>=26.1,<27",
]

[dependency-groups]
dev = [
  "mypy>=2.4,<3",
  "pytest>=9.2,<10",
  "ruff>=0.17.5,<0.18",
]
data = [
  "matplotlib>=3.11,<4",
  "numpy>=2.5,<3",
  "polars>=2.1,<2.2",
]

[build-system]
requires = ["uv_build>=0.13.9,<0.15.0"]
build-backend = "uv_build"

[tool.uv]
required-version = ">=0.13.9,<0.15.0"
default-groups = ["dev"]

[tool.uv.build-backend]
module-name = "experiments"
module-root = ""

[tool.marimo.experimental]
isolate_apps = true

[tool.marimo.runtime]
auto_instantiate = true

[tool.ruff]
target-version = "py314"
line-length = 100
extend-exclude = ["notebooks"]

[tool.ruff.lint]
select = ["E", "F", "I", "UP", "B", "C4", "SIM", "RUF", "ASYNC", "PTH", "BLE", "N", "S"]

[tool.ruff.lint.per-file-ignores]
"tests/*" = ["S101", "S104", "S105", "S106", "S603"]

[tool.mypy]
python_version = "3.14"
strict = true
files = ["experiments", "tests"]

[tool.pytest.ini_options]
testpaths = ["tests"]
`, desc)
}

// BuildSandboxDockerfile renders a Python 3.14 + uv + Marimo Dockerfile
// hardened for NVIDIA OpenShell sandboxes (modeled on aiwatcher/deploy/Dockerfile.notebooks).
func BuildSandboxDockerfile(marimoPort int) string {
	port := marimoPort
	if port < 1024 || port > 65535 {
		port = DefaultMarimoPort
	}

	return fmt.Sprintf(`# AgentInk Scout Research Lab — Python 3.14 + uv + uv_build + Marimo + OpenShell
FROM ghcr.io/astral-sh/uv:0.14.0 AS uv
FROM python:3.14-slim-bookworm

COPY --from=uv /uv /uvx /bin/

WORKDIR /sandbox

ENV UV_LINK_MODE=copy \
    UV_COMPILE_BYTECODE=1 \
    UV_PYTHON_DOWNLOADS=never \
    UV_NO_CACHE=1 \
    UV_PROJECT_ENVIRONMENT=/app/.venv

COPY pyproject.toml README.md ./
COPY experiments ./experiments
RUN uv sync --no-dev

COPY . ./

ENV PATH="/app/.venv/bin:$PATH" \
    HOME=/home/sandbox \
    PYTHONDONTWRITEBYTECODE=1 \
    OMP_NUM_THREADS=1 \
    OPENBLAS_NUM_THREADS=1 \
    MPLCONFIGDIR=/tmp/matplotlib

# Disable third-party marimo plugin auto-discovery inside the sandbox.
ENV MARIMO_CELL_EXECUTOR_ALLOWLIST="" \
    MARIMO_CELL_EXECUTOR_DENYLIST="" \
    MARIMO_KERNEL_LIFESPAN_ALLOWLIST="" \
    MARIMO_KERNEL_LIFESPAN_DENYLIST="" \
    MARIMO_SERVER_ASGI_MIDDLEWARE_ALLOWLIST="" \
    MARIMO_SERVER_ASGI_MIDDLEWARE_DENYLIST="" \
    MARIMO_SERVER_ASGI_LIFESPAN_ALLOWLIST="" \
    MARIMO_SERVER_ASGI_LIFESPAN_DENYLIST="" \
    MARIMO_CACHE_STORE_ALLOWLIST="" \
    MARIMO_CACHE_STORE_DENYLIST=""

RUN groupadd -g 1500 sandbox && \
    useradd -u 1500 -g 1500 -m -s /bin/bash sandbox && \
    mkdir -p /sandbox/artifacts && \
    chown -R 1500:1500 /sandbox /app

EXPOSE %d
USER 1500:1500

CMD ["marimo", "edit", "--headless", "--host", "0.0.0.0", "--port", "%d", "--no-token", "--watch", "--skip-update-check", "/sandbox/notebooks/research_lab.py"]
`, port, port)
}

const marimoNotebookTemplate = `import marimo

__generated_with = "0.26.1"
app = marimo.App(width="medium", app_title=%s)


@app.cell
def _():
    from pathlib import Path
    import marimo as mo

    return Path, mo


@app.cell
def _(mo):
    EXPEDITION_ID = %s
    TOPIC = %s
    OBJECTIVE = %s
    WAYPOINTS = %s

    mo.md(
        f"""
        # Scout Research Lab: {TOPIC}

        - **Expedition:** ` + "`{EXPEDITION_ID}`" + `
        - **Objective:** {OBJECTIVE or "Interactive research implementation & verification"}
        - **Sandbox:** NVIDIA OpenShell + Python 3.14 + ` + "`uv` / `uv_build`" + ` + Marimo
        """
    )
    return EXPEDITION_ID, OBJECTIVE, TOPIC, WAYPOINTS


@app.cell
def _(WAYPOINTS, mo):
    rows = []
    for wp in WAYPOINTS:
        detail = (wp["note"] or wp["goal"]).replace("\n", " ")
        rows.append(
            f"| ` + "`{wp['id']}`" + ` | **{wp['title']}** | ` + "`{wp['status']}`" + ` | {wp['sources']} | {detail} |"
        )
    table_md = (
        "## Etapy wyprawy\n\n"
        "| ID | Etap | Status | Źródła | Notatka / Cel |\n"
        "| --- | --- | --- | ---: | --- |\n"
        + ("\n".join(rows) if rows else "| - | Brak etapów | - | 0 | - |")
    )
    mo.md(table_md)
    return


@app.cell
def _(Path, mo):
    report_path = Path(__file__).resolve().parent.parent / "report.md"
    show_report = mo.ui.switch(value=True, label="Pokaż raport Markdown z wyprawy (report.md)")
    show_report
    return report_path, show_report


@app.cell
def _(mo, report_path, show_report):
    if show_report.value:
        if report_path.exists():
            mo.md(report_path.read_text(encoding="utf-8"))
        else:
            mo.callout(
                mo.md("Brak pliku ` + "`report.md`" + ` — zapisz raport z panelu Scout, aby pojawił się tutaj automatycznie."),
                kind="info",
            )
    return


@app.cell
def _(TOPIC, mo):
    sample_input = mo.ui.text(value=TOPIC, label="Próbka wejściowa eksperymentu")
    iterations = mo.ui.slider(start=10, stop=500, step=10, value=100, label="Liczba iteracji")
    mo.vstack([mo.md("## Interaktywny plac zabaw (implementacja researchu)"), sample_input, iterations])
    return iterations, sample_input


@app.cell
def _(iterations, mo, sample_input):
    tokens = sample_input.value.split()
    mo.md(
        f"""
        ### Wynik prototypu

        - Wejście: ` + "`{sample_input.value}`" + `
        - Tokeny: **{len(tokens)}**
        - Iteracje: **{iterations.value}**

        Dodaj moduły implementacji w ` + "`experiments/`" + ` i importuj je tutaj w izolowanym sandboxie OpenShell.
        """
    )
    return


if __name__ == "__main__":
    app.run()
`

// BuildMarimoNotebook renders an executable interactive Marimo notebook seeded
// with the Scout expedition's topic, waypoints, and live report.md viewer.
func BuildMarimoNotebook(exp api.ScoutExpedition) string {
	type nbWaypoint struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Status  string `json:"status"`
		Sources int    `json:"sources"`
		Goal    string `json:"goal"`
		Note    string `json:"note"`
	}

	wps := make([]nbWaypoint, 0, len(exp.Waypoints))
	for _, wp := range exp.Waypoints {
		wps = append(wps, nbWaypoint{
			ID:      wp.ID,
			Title:   wp.Title,
			Status:  wp.Status,
			Sources: wp.SourcesCount,
			Goal:    wp.Goal,
			Note:    wp.Note,
		})
	}

	topicJSON, _ := json.Marshal(exp.Topic)
	objJSON, _ := json.Marshal(exp.Objective)
	idJSON, _ := json.Marshal(exp.ID)
	wpsJSON, _ := json.MarshalIndent(wps, "", "  ")

	return fmt.Sprintf(marimoNotebookTemplate, string(topicJSON), string(idJSON), string(topicJSON), string(objJSON), string(wpsJSON))
}

// BuildOpenShellCommands generates copy-ready NVIDIA OpenShell + Marimo CLI commands.
func BuildOpenShellCommands(cfg api.ScoutSandboxConfig) api.ScoutSandboxCommands {
	port := cfg.MarimoPort
	if port < 1024 || port > 65535 {
		port = DefaultMarimoPort
	}

	name := sanitizeSandboxName(cfg.SandboxName)

	imageTag := strings.TrimSpace(cfg.ImageTag)
	if imageTag == "" {
		imageTag = "agentink/" + name + ":latest"
	}

	workDir := cfg.WorkspaceDir
	if workDir == "" {
		workDir = DefaultScoutLabDir
	}

	policyPath := cfg.PolicyPath
	if policyPath == "" {
		policyPath = filepath.Join(workDir, "openshell-policy.yaml")
	}

	buildCmd := fmt.Sprintf("docker build -t %s %s", shellQuotePOSIX(imageTag), shellQuotePOSIX(workDir))
	marimoCmd := fmt.Sprintf("marimo edit --headless --host 0.0.0.0 --port %d --no-token --watch --skip-update-check /sandbox/notebooks/research_lab.py", port)
	createCmd := fmt.Sprintf(
		"%s && openshell sandbox create --detach --name %s --from %s --policy %s --forward %d -- %s",
		buildCmd,
		shellQuotePOSIX(name),
		shellQuotePOSIX(imageTag),
		shellQuotePOSIX(policyPath),
		port,
		marimoCmd,
	)

	notebookPath := filepath.Join(workDir, "notebooks", "research_lab.py")

	return api.ScoutSandboxCommands{
		PolicyLintCmd:     "openshell policy lint " + shellQuotePOSIX(policyPath),
		BuildImageCmd:     buildCmd,
		CreateCmd:         createCmd,
		MarimoCmd:         marimoCmd,
		ForwardCmd:        fmt.Sprintf("openshell forward start %d %s", port, shellQuotePOSIX(name)),
		ConnectCmd:        "openshell sandbox connect " + shellQuotePOSIX(name),
		LogsCmd:           fmt.Sprintf("openshell logs %s --since 5m --source sandbox", shellQuotePOSIX(name)),
		StopCmd:           fmt.Sprintf("openshell forward stop %d ; openshell sandbox stop %s", port, shellQuotePOSIX(name)),
		UploadNotebookCmd: fmt.Sprintf("openshell sandbox upload --no-git-ignore %s %s /sandbox/notebooks/research_lab.py", shellQuotePOSIX(name), shellQuotePOSIX(notebookPath)),
		LocalMarimo:       fmt.Sprintf("uv run --project %s marimo edit --port %d --watch --skip-update-check %s", shellQuotePOSIX(workDir), port, shellQuotePOSIX(notebookPath)),
	}
}

// ScaffoldSandboxWorkspace writes a complete Python 3.14 + uv + uv_build + Marimo +
// OpenShell workspace under labDir and returns the populated ScoutSandboxConfig and relative file list.
func ScaffoldSandboxWorkspace(
	labDir string,
	exp api.ScoutExpedition,
	req api.InitScoutSandboxRequest,
) (api.ScoutSandboxConfig, []string, error) {
	baseCfg := DefaultSandboxConfig(exp.ID, exp.Topic, exp.Sandbox)
	baseCfg.Enabled = true

	if req.MarimoPort >= 1024 && req.MarimoPort <= 65535 {
		baseCfg.MarimoPort = req.MarimoPort
		baseCfg.MarimoURL = fmt.Sprintf("http://127.0.0.1:%d", req.MarimoPort)
	}

	opts := DefaultSandboxPolicyOptions()
	if req.AllowPyPI != nil {
		opts.AllowPyPI = *req.AllowPyPI
	}

	if req.AllowGitHub != nil {
		opts.AllowGitHub = *req.AllowGitHub
	}

	if req.AllowArXiv != nil {
		opts.AllowArXiv = *req.AllowArXiv
	}

	absDir, err := filepath.Abs(labDir)
	if err != nil {
		return api.ScoutSandboxConfig{}, nil, fmt.Errorf("scout: resolve sandbox dir: %w", err)
	}

	for _, sub := range []string{"", "experiments", "notebooks", "tests"} {
		if err := os.MkdirAll(filepath.Join(absDir, sub), 0o750); err != nil {
			return api.ScoutSandboxConfig{}, nil, fmt.Errorf("scout: mkdir sandbox %s: %w", sub, err)
		}
	}

	files := map[string]string{
		".dockerignore":             ".venv\n__pycache__\n*.pyc\n.pytest_cache\n.ruff_cache\n.mypy_cache\n",
		"pyproject.toml":            BuildSandboxPyproject(exp.Topic),
		"Dockerfile":                BuildSandboxDockerfile(baseCfg.MarimoPort),
		"openshell-policy.yaml":     BuildOpenShellPolicy(opts),
		"README.md":                 buildSandboxReadme(exp, *baseCfg),
		"experiments/__init__.py":   "\"\"\"Research implementation modules for this Scout expedition.\"\"\"\n",
		"experiments/py.typed":      "",
		"notebooks/research_lab.py": BuildMarimoNotebook(exp),
		"tests/test_smoke.py":       "import experiments\n\n\ndef test_package_imports() -> None:\n    assert experiments.__doc__ is not None\n",
	}

	if strings.TrimSpace(exp.ReportMarkdown) != "" {
		files["report.md"] = exp.ReportMarkdown
	}

	written := make([]string, 0, len(files))

	for rel, content := range files {
		full := filepath.Join(absDir, rel)
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			return api.ScoutSandboxConfig{}, nil, fmt.Errorf("scout: write sandbox %s: %w", rel, err)
		}

		written = append(written, rel)
	}

	sort.Strings(written)

	baseCfg.WorkspaceDir = absDir
	baseCfg.NotebookPath = filepath.Join(absDir, "notebooks", "research_lab.py")
	baseCfg.PolicyPath = filepath.Join(absDir, "openshell-policy.yaml")
	baseCfg.DockerfilePath = filepath.Join(absDir, "Dockerfile")
	baseCfg.Status = SandboxStatusReady

	return *baseCfg, written, nil
}

func buildSandboxReadme(exp api.ScoutExpedition, cfg api.ScoutSandboxConfig) string {
	return fmt.Sprintf(
		"# Scout Research Lab: %s\n\n- Expedition ID: `%s`\n- Sandbox: `%s` (NVIDIA OpenShell + Python 3.14 + `uv` / `uv_build` + Marimo)\n- Marimo URL: %s\n",
		exp.Topic,
		exp.ID,
		cfg.SandboxName,
		cfg.MarimoURL,
	)
}

func shellQuotePOSIX(s string) string {
	if s == "" {
		return "''"
	}

	if strings.IndexFunc(s, isUnsafeShellRune) == -1 {
		return s
	}

	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func isUnsafeShellRune(r rune) bool {
	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
		return false
	}

	return !strings.ContainsRune("/._-:=", r)
}
