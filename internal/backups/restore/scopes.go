package restore

import (
	"encoding/json"
	"path"
	"strings"

	"github.com/mkubasz/agentink/internal/backups/domain"
	"github.com/mkubasz/agentink/internal/platform/tenancy"
)

func tenancyScope(s domain.Scope) tenancy.Scope {
	return tenancy.Scope{User: s.User(), Profile: s.Profile()}
}

// instanceDir names the instance part in pending.json.
const instanceDir = "instance"

// profileDirName is the directory name of a profile in pending.json: users/<user>/profiles/<profile>.
func profileDirName(s domain.Scope) string {
	return path.Join("users", s.User(), "profiles", s.Profile())
}

// profileSpec turns "users/<u>/profiles/<p>" into "<u>/<p>", or returns something that does not parse.
func profileSpec(dir string) string {
	parts := strings.Split(dir, "/")
	if len(parts) != 4 || parts[0] != "users" || parts[2] != "profiles" {
		return ""
	}

	return parts[1] + "/" + parts[3]
}

// dirsFor lists the directories a restore of scope replaces: the instance and every profile of the
// set for the whole instance, or one profile directory.
func dirsFor(m domain.Manifest, scope domain.Scope) []string {
	if !scope.IsInstance() {
		return []string{profileDirName(scope)}
	}

	dirs := []string{instanceDir}

	for _, p := range m.Profiles {
		s, err := domain.ProfileScope(p.User, p.Profile)
		if err == nil {
			dirs = append(dirs, profileDirName(s))
		}
	}

	return dirs
}

// dirOfPart is the directory name a logical part path belongs to.
func dirOfPart(p string) string {
	if strings.HasPrefix(p, "instance/") {
		return instanceDir
	}

	parts := strings.SplitN(p, "/", 5)
	if len(parts) < 5 {
		return ""
	}

	return strings.Join(parts[:4], "/")
}

// relInDir is the path of a part relative to its directory.
func relInDir(p string) string {
	if strings.HasPrefix(p, "instance/") {
		return strings.TrimPrefix(p, "instance/")
	}

	parts := strings.SplitN(p, "/", 5)

	return parts[4]
}

func jsonUnmarshal(raw []byte, v any) error { return json.Unmarshal(raw, v) }
