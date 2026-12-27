// Package githost reads what a launch on a registered machine needs from the
// project's repository: its GitHub origin and its author settings.
package githost

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/gitrepo"
)

// GitHubHost is the only host a machine clones from.
const GitHubHost = "github.com"

// ReadTimeout bounds one question to a repository's settings. Only tests change it,
// before they start: a busy machine must not fail them.
var ReadTimeout = 5 * time.Second

// ErrNoGitHubOrigin means that a machine would have nowhere to clone from.
var ErrNoGitHubOrigin = errors.New("dispatchmission: the project has no origin on GitHub, so a machine cannot clone it")

// Config is a setting of the repository in dir, empty when it is not set.
func Config(ctx context.Context, dir, key string) string {
	ctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()

	out, err := gitrepo.Output(ctx, dir, "config", "--get", key)
	if err != nil {
		return "" // not set: the machine's git then asks for it itself
	}

	return strings.TrimSpace(string(out))
}

// Origin is the https address of the project's origin, whatever form it has
// here: an SSH address needs a key even for a public repository.
func Origin(ctx context.Context, dir string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()

	out, err := gitrepo.Output(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("%w (%s)", ErrNoGitHubOrigin, dir)
	}

	repo, ok := Repo(strings.TrimSpace(string(out)))
	if !ok {
		return "", fmt.Errorf("%w (%s)", ErrNoGitHubOrigin, dir)
	}

	return "https://" + GitHubHost + "/" + repo + ".git", nil
}

// Repo takes owner/repo out of git@github.com:o/r.git, ssh://git@github.com/o/r
// or https://github.com/o/r.
func Repo(origin string) (string, bool) {
	rest, scp := strings.CutPrefix(origin, "git@"+GitHubHost+":")
	if !scp {
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Hostname(), GitHubHost) {
			return "", false
		}

		rest = u.Path
	}

	repo := strings.TrimSuffix(strings.Trim(rest, "/"), ".git")
	owner, name := path.Split(repo)

	return repo, owner != "" && name != "" && strings.Count(repo, "/") == 1
}
