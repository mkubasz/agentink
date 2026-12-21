package relaybranch

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mkubasz/agentink/internal/platform/redact"
)

// The limits of a fetch (INK-19 contract, section 8, step 2).
const (
	hostTimeout   = 5 * time.Minute
	gitHubTimeout = 15 * time.Minute
	sizeLimit     = 1 << 30
	sizePoll      = time.Second
	maxError      = 300
)

// The bounds of the work on the hub's own repository, so that one branch never
// holds the single worker for hours.
const (
	localTimeout = 2 * time.Minute  // one git call
	checkBudget  = 10 * time.Minute // the check of a branch, all its calls
	maxCommits   = 500              // the commits GitHub does not have that one check looks at
)

// What went wrong in git, as the worker treats it.
const (
	failNetwork = "network" // tried again later
	failLogin   = "login"   // GitHub refused who we are
	failFsck    = "fsck"
	failSize    = "size"
	failStale   = "stale" // the lease refused: GitHub's branch moved since the fetch
	failOther   = "other"
)

// gitError is a failure of git or ssh, with the end of what they said, masked.
type gitError struct {
	kind string
	said string
	code int // git's exit status, when it ran to its end
}

func (e *gitError) Error() string { return e.said }

func failKind(err error) string {
	var ge *gitError
	if errors.As(err, &ge) {
		return ge.kind
	}

	return failOther
}

var (
	networkRe = regexp.MustCompile(`(?i)could not resolve|connection (refused|timed out|reset|closed)|operation timed out|network is unreachable|no route to host|timed out|unable to access|hung up unexpectedly|kex_exchange_identification|broken pipe|ssh: connect to host|failed to connect|early eof`)
	loginRe   = regexp.MustCompile(`(?i)permission denied \(publickey|authentication failed|could not read (username|password)|terminal prompts disabled|invalid username or password|repository not found|returned error: 403\b|\bHTTP(/[0-9.]+)? 403\b|\b403 forbidden`)
	fsckRe    = regexp.MustCompile(`(?i)fsck|error in object|bad object|invalid object`)
	staleRe   = regexp.MustCompile(`\(stale info\)`)
	scopeRe   = regexp.MustCompile("(?i)without `?workflow`? scope")
)

// Git runs the hub's git for the branches of machines: the only place on the
// hub that fetches from a machine or from GitHub, and that pushes. Its fields
// are seams for tests; the zero value is the real programs.
type Git struct {
	Bin string // git
	SSH string // the program a fetch from a machine runs as ssh
	GH  string // gh; empty: never ask it

	// GHSignedIn says whether gh is signed in; nil asks gh itself.
	GHSignedIn func(ctx context.Context) bool
	// ProjectEnv is added when the project's own settings are read on the Mac.
	ProjectEnv []string

	HostTimeout, GitHubTimeout time.Duration
	Limit                      int64 // bytes the hub's repository may grow by in one fetch from a machine
	Poll                       time.Duration

	// The bounds of the work on the hub's own repository: one git call, the
	// check of a branch, and the commits one check looks at.
	LocalTimeout, CheckBudget time.Duration
	MaxCommits                int
}

func (g *Git) bin() string {
	if g.Bin == "" {
		return "git"
	}

	return g.Bin
}

func (g *Git) limits() (host, github time.Duration, limit int64, poll time.Duration) {
	host, github, limit, poll = g.HostTimeout, g.GitHubTimeout, g.Limit, g.Poll
	if host <= 0 {
		host = hostTimeout
	}

	if github <= 0 {
		github = gitHubTimeout
	}

	if limit <= 0 {
		limit = sizeLimit
	}

	if poll <= 0 {
		poll = sizePoll
	}

	return host, github, limit, poll
}

// baseEnv is the hub's environment without anything git takes from it, and
// without the owner's global or system settings: nobody sits at the hub, so git
// asks for nothing and fails where it would ask.
func baseEnv() []string {
	env := make([]string, 0, len(os.Environ())+8)

	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "SSH_ASKPASS") {
			continue
		}

		env = append(env, kv)
	}

	return append(env, "LC_ALL=C", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never", "GCM_INTERACTIVE=never")
}

// run is one git command. watch, when set, is called every poll while it runs
// and ends it by returning an error.
func (g *Git) run(ctx context.Context, env []string, watch func() error, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, g.bin(), args...) //nolint:gosec // fixed program; every argument is the hub's own or checked before
	cmd.Env = env

	// A fetch is several programs: git, ssh, index-pack. Ending git alone would
	// leave the others, so the whole group goes.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second

	var stdout, stderr bytes.Buffer

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return "", tooLong(args)
		}

		return "", fmt.Errorf("relaybranch: git: %w", err)
	}

	done := make(chan error, 1)

	go func() { done <- cmd.Wait() }()

	err, stopped := g.wait(cmd, done, watch)

	switch {
	case stopped != nil:
		return "", stopped
	case ctx.Err() != nil:
		return "", tooLong(args)
	case errors.Is(err, exec.ErrWaitDelay):
		return strings.TrimSpace(stdout.String()), nil
	case err != nil:
		ge := classify(stderr.String(), err)

		var exit *exec.ExitError
		if errors.As(err, &exit) {
			ge.code = exit.ExitCode()
		}

		return "", ge
	default:
		return strings.TrimSpace(stdout.String()), nil
	}
}

func (g *Git) wait(cmd *exec.Cmd, done <-chan error, watch func() error) (err, stopped error) {
	if watch == nil {
		return <-done, nil
	}

	_, _, _, poll := g.limits()
	tick := time.NewTicker(poll)

	defer tick.Stop()

	for {
		select {
		case err := <-done:
			return err, nil
		case <-tick.C:
			if stopped := watch(); stopped != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				return <-done, stopped
			}
		}
	}
}

// subcommand is git's command among its options.
func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" || args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}

	return ""
}

// tooLong is a git call that ran out of its time: tried again later, like the network.
func tooLong(args []string) error {
	return &gitError{kind: failNetwork, said: "git " + subcommand(args) + " took too long"}
}

func classify(said string, err error) *gitError {
	said = reason(said)

	text := clip(said)
	if text == "" {
		text = err.Error()
	}

	switch {
	case scopeRe.MatchString(said):
		const missing = "GitHub refuses a workflow file from a token without its `workflow` scope: run `gh auth refresh -s workflow`. "

		return &gitError{kind: failOther, said: missing + clipTo(said, maxError-len(missing))}
	case staleRe.MatchString(said):
		return &gitError{kind: failStale, said: text}
	case fsckRe.MatchString(said):
		return &gitError{kind: failFsck, said: text}
	case loginRe.MatchString(said):
		return &gitError{kind: failLogin, said: text}
	case networkRe.MatchString(said):
		return &gitError{kind: failNetwork, said: text}
	default:
		return &gitError{kind: failOther, said: text}
	}
}

// reason drops the lines of a failed push that say no more than that it failed
// and where to, so that the line with GitHub's reason fits in the error.
func reason(said string) string {
	var keep []string

	for _, line := range strings.Split(said, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "To ") || strings.HasPrefix(trimmed, "hint:") || strings.HasPrefix(trimmed, "error: failed to push some refs") {
			continue
		}

		keep = append(keep, line)
	}

	return strings.Join(keep, "\n")
}

// clip is the end of what a program said, where the reason stands: masked like
// an activity record and at most 300 characters.
func clip(said string) string { return clipTo(said, maxError) }

func clipTo(said string, limit int) string {
	said = strings.Join(strings.Fields(redact.Patterns(said)), " ")
	if r := []rune(said); len(r) > limit {
		said = "…" + string(r[len(r)-limit+1:])
	}

	return said
}

// repo is the hub's own bare repository of a project.
func (g *Git) repo(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return fmt.Errorf("relaybranch: %w", err)
	}

	// A folder that is there already (a repository that lost its HEAD) is made
	// again in place and never removed: its machines' copies may be the only ones.
	made := true
	if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
		made = false
	} else if err != nil {
		return fmt.Errorf("relaybranch: %w", err)
	}

	ctx, cancel := g.local(ctx)
	defer cancel()

	// No template: no hooks, nothing of the owner's.
	if _, err := g.run(ctx, baseEnv(), nil, "init", "--quiet", "--bare", "--template=", dir); err != nil {
		if !made {
			return err
		}

		// A repository half made would pass for one next time.
		return errors.Join(err, os.RemoveAll(dir))
	}

	return nil
}

// local bounds a git call on the Mac by LocalTimeout, unless its caller bounds
// it already: a check gives all its calls one budget.
func (g *Git) local(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}

	return context.WithTimeout(ctx, cmp.Or(g.LocalTimeout, localTimeout))
}

// git is a command in the hub's repository that reaches nobody.
func (g *Git) git(ctx context.Context, repo string, args ...string) (string, error) {
	ctx, cancel := g.local(ctx)
	defer cancel()

	return g.run(ctx, baseEnv(), nil, append([]string{"-C", repo, "-c", "core.hooksPath=/dev/null"}, args...)...)
}

// settings are the project's own settings on the Mac that a fetch from GitHub
// and a push use: its key, its credential helper, its URL rewrites and HTTP.
type settings struct {
	ssh  string
	keys []string // key, value, key, value…
}

var settingKeyRe = regexp.MustCompile(`^(credential\..*|url\..*|http\..*)$`)

func (g *Git) settings(ctx context.Context, checkout string) (settings, error) {
	env := append(os.Environ(), "LC_ALL=C")
	env = append(env, g.ProjectEnv...)

	ctx, cancel := g.local(ctx)
	defer cancel()

	out, err := g.run(ctx, env, nil, "-C", checkout, "config", "-z", "--get-regexp", `^(core\.sshcommand|credential\..*|url\..*|http\..*)$`)
	if err != nil && out == "" {
		if absent(err) { // nothing set
			return settings{}, nil
		}

		return settings{}, err
	}

	var s settings

	for _, entry := range strings.Split(out, "\x00") {
		key, value, _ := strings.Cut(entry, "\n")

		switch {
		case key == "core.sshcommand":
			s.ssh = value
		case settingKeyRe.MatchString(key):
			s.keys = append(s.keys, key, value)
		}
	}

	return s, nil
}

// env passes the settings in GIT_CONFIG_COUNT variables, never in argv, and
// adds BatchMode to the ssh command.
func (s settings) env(extra ...string) []string {
	env := baseEnv()

	n := 0
	for i := 0; i+1 < len(s.keys); i += 2 {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, s.keys[i]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, s.keys[i+1]))
		n++
	}

	for i := 0; i+1 < len(extra); i += 2 {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, extra[i]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, extra[i+1]))
		n++
	}

	ssh := s.ssh
	if ssh == "" {
		ssh = "ssh"
	}

	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(n), "GIT_SSH_COMMAND="+ssh+" -o BatchMode=yes")
}

// origin is the project's GitHub address on the Mac: where it fetches from, and
// where it pushes to.
func (g *Git) origin(ctx context.Context, checkout string) (fetch, push string, err error) {
	env := append(os.Environ(), "LC_ALL=C")
	env = append(env, g.ProjectEnv...)

	ctx, cancel := g.local(ctx)
	defer cancel()

	fetch, err = g.run(ctx, env, nil, "-C", checkout, "config", "--get", "remote.origin.url")

	switch {
	case err == nil && fetch != "":
	case err == nil || absent(err):
		return "", "", errors.New("git names no origin") // the worker says whose
	default:
		return "", "", err
	}

	push, err = g.run(ctx, env, nil, "-C", checkout, "config", "--get", "remote.origin.pushurl")

	switch {
	case err != nil && !absent(err):
		return "", "", err
	case push == "":
		push = fetch
	}

	return fetch, push, nil
}

// gitHub runs a command that reaches GitHub with the project's settings; when
// GitHub refuses the login and gh is signed in, once more over HTTPS with gh.
func (g *Git) gitHub(ctx context.Context, s settings, address string, args func(address string) []string) (string, error) {
	_, timeout, _, _ := g.limits()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, err := g.run(ctx, s.env(), nil, args(address)...)
	if failKind(err) != failLogin {
		return out, err
	}

	https, ok := gitHubHTTPS(address)
	if !ok || g.GH == "" || !g.signedIn(ctx) {
		return "", &gitError{kind: failLogin, said: clip("GitHub refused the login and gh is not signed in: start an SSH agent with the key, or run `gh auth login`. " + err.Error())}
	}

	return g.run(ctx, s.env("credential.helper", "", "credential.helper", "!"+g.GH+" auth git-credential"), nil, args(https)...)
}

func (g *Git) signedIn(ctx context.Context) bool {
	if g.GHSignedIn != nil {
		return g.GHSignedIn(ctx)
	}

	cmd := exec.CommandContext(ctx, g.GH, "auth", "status") //nolint:gosec // the hub's own gh
	cmd.Env = baseEnv()

	return cmd.Run() == nil
}

var scpLikeRe = regexp.MustCompile(`^(?:[A-Za-z0-9_.-]+@)?github\.com:([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// gitHubHTTPS is the HTTPS address of a GitHub repository given over SSH.
func gitHubHTTPS(address string) (string, bool) {
	if m := scpLikeRe.FindStringSubmatch(address); m != nil {
		return "https://github.com/" + m[1] + ".git", true
	}

	u, err := url.Parse(address)
	if err != nil || u.Hostname() != "github.com" || u.Scheme == "https" {
		return "", false
	}

	return "https://github.com/" + strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git") + ".git", true
}

// fetchGitHub brings every branch of GitHub into refs/remotes/origin, and its
// default branch into refs/remotes/origin/HEAD.
func (g *Git) fetchGitHub(ctx context.Context, repo string, s settings, address string) error {
	objects := filepath.Join(repo, "objects")
	known := files(objects)

	_, err := g.gitHub(ctx, s, address, func(address string) []string {
		return []string{
			"-C", repo, "-c", "core.hooksPath=/dev/null", "-c", "gc.auto=0", "-c", "maintenance.auto=false",
			"fetch", "--quiet", "--prune", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
			"--", address, "+refs/heads/*:refs/remotes/origin/*",
		}
	})
	if err != nil {
		// A pack cut by the network or the time limit would grow with every retry.
		// Whole packs stay: a fetch that failed on one ref may have moved others to them.
		removeNewParts(objects, known)

		return err
	}

	out, _ := g.gitHub(ctx, s, address, func(address string) []string {
		return []string{"-C", repo, "ls-remote", "--symref", "--", address, "HEAD"}
	})
	head := defaultBranch(out)

	for _, name := range []string{head, "main", "master"} {
		if name != "" && g.has(ctx, repo, "refs/remotes/origin/"+name) {
			_, err := g.git(ctx, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/"+name)

			return err
		}
	}

	return nil
}

func defaultBranch(lsRemote string) string {
	for _, line := range strings.Split(lsRemote, "\n") {
		if ref, ok := strings.CutPrefix(line, "ref: refs/heads/"); ok {
			name, _, _ := strings.Cut(ref, "\t")

			return name
		}
	}

	return ""
}

// has says whether ref names a commit in the hub's repository.
func (g *Git) has(ctx context.Context, repo, ref string) bool {
	_, err := g.git(ctx, repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")

	return err == nil
}

// sshURL is the address of a clone on a machine: the host's part is what the
// owner typed, the path is the only thing the machine says.
func sshURL(address, dir string) (string, error) {
	if strings.HasPrefix(address, "-") || !repoDirRe.MatchString(dir) || strings.Contains(dir, "..") {
		return "", fmt.Errorf("relaybranch: bad address %q or path %q", address, dir)
	}

	return "ssh://" + address + dir, nil
}

// fetchHost brings the ready ref of a branch from a machine into
// refs/hosts/<host>/<branch>: checked object by object, without tags,
// submodules, hooks or anything of the owner's ssh forwarded, and stopped after
// five minutes or when the repository grew by the limit.
func (g *Git) fetchHost(ctx context.Context, repo, host, address, dir, branch string) error {
	address, err := sshURL(address, dir)
	if err != nil {
		return &gitError{kind: failOther, said: err.Error()}
	}

	timeout, _, limit, _ := g.limits()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ssh := g.SSH
	if ssh == "" {
		ssh = "ssh"
	}

	env := append(baseEnv(), "GIT_ALLOW_PROTOCOL=ssh", "GIT_PROTOCOL_FROM_USER=0", "GIT_SSH_VARIANT=ssh",
		"GIT_SSH_COMMAND="+shellQuote(ssh)+" -o BatchMode=yes -o ForwardAgent=no -o ClearAllForwardings=yes -o ForwardX11=no -o PermitLocalCommand=no")

	packs := filepath.Join(repo, "objects")
	before, known := size(packs), files(packs)

	grew := func() error {
		if size(packs)-before > limit {
			return &gitError{kind: failSize, said: fmt.Sprintf("the branch from %s is over %d MB; the hub stopped the fetch", host, limit>>20)}
		}

		return nil
	}

	_, err = g.run(ctx, env, grew,
		"-C", repo, "-c", "transfer.fsckObjects=true", "-c", "fetch.fsckObjects=true", "-c", "core.hooksPath=/dev/null",
		"-c", "fetch.unpackLimit=1", "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "submodule.recurse=false",
		"fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head",
		"--", address, "+refs/agentink/ready/"+branch+":refs/hosts/"+host+"/"+branch)
	if err == nil {
		err = grew()
	}

	// Whatever stopped it, a failed fetch leaves nothing: a pack cut at the time
	// limit or by the network would otherwise grow with every retry.
	if err != nil {
		_, _ = g.git(context.WithoutCancel(ctx), repo, "update-ref", "-d", "refs/hosts/"+host+"/"+branch)

		removeNew(packs, known)
	}

	return err
}

// push sends one commit to one branch of GitHub, with a lease on what the hub
// last saw there, and nothing else: no tag, no hook, no prompt. Without
// --porcelain, git says why GitHub refused the ref on stderr, where it is read.
func (g *Git) push(ctx context.Context, repo string, s settings, address, commit, branch, lease string) error {
	_, err := g.gitHub(ctx, s, address, func(address string) []string {
		return []string{
			"-C", repo, "-c", "core.hooksPath=/dev/null", "-c", "push.followTags=false", "-c", "push.recurseSubmodules=no",
			"push", "--quiet", "--no-verify", "--no-follow-tags", "--no-signed",
			"--force-with-lease=refs/heads/" + branch + ":" + lease,
			"--", address, commit + ":refs/heads/" + branch,
		}
	})

	return err
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func size(dir string) int64 {
	var n int64

	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}

		return nil
	})

	return n
}

func files(dir string) map[string]bool {
	out := map[string]bool{}

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out[path] = true
		}

		return nil
	})

	return out
}

// removeNewParts takes away only the temporary files that a stopped fetch left:
// a part of a pack, of its index.
func removeNewParts(dir string, known map[string]bool) {
	for path := range files(dir) {
		if !known[path] && strings.HasPrefix(filepath.Base(path), "tmp_") {
			_ = os.Remove(path)
		}
	}
}

// removeNew takes away what a stopped fetch left: only the hub writes there,
// one fetch at a time, so every new file is its.
func removeNew(dir string, known map[string]bool) {
	for path := range files(dir) {
		if !known[path] {
			_ = os.Remove(path)
		}
	}
}
