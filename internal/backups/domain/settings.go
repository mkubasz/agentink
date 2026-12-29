package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// TargetKind names a kind of backup target.
type TargetKind string

// The kinds of target.
const (
	KindLocal TargetKind = "local"
	KindSFTP  TargetKind = "sftp"
	KindS3    TargetKind = "s3"
)

// Kinds lists every kind in a fixed order.
var Kinds = []TargetKind{KindLocal, KindSFTP, KindS3}

// ErrInvalidSettings wraps every problem Settings.Validate finds.
var ErrInvalidSettings = errors.New("backups: invalid settings")

// DefaultKeep is the retention of a target that sets none (INK-52 Q4 = A).
const DefaultKeep = 7

// SecretRef is a reference to a secret, "secret:<scheme>:<name>", never a value (ADR 0051).
type SecretRef string

// Secret reference schemes.
const (
	SchemeEnv  = "env"
	SchemeFile = "file"
	SchemePM   = "pm"
)

var secretRef = regexp.MustCompile(`^secret:(env|file|pm):(\S+)$`)

// Parse splits a reference into its scheme and name, or reports it is not a reference.
func (r SecretRef) Parse() (scheme, name string, err error) {
	m := secretRef.FindStringSubmatch(string(r))
	if m == nil {
		return "", "", fmt.Errorf("%w: not a secret reference (want secret:env|file|pm:<name>)", ErrInvalidSettings)
	}

	return m[1], m[2], nil
}

// Valid reports whether r has the shape of a reference.
func (r SecretRef) Valid() bool { _, _, err := r.Parse(); return err == nil }

// String never returns a secret, only the reference.
func (r SecretRef) String() string { return string(r) }

// Retention keeps the newest Keep sets of a target; Days, when set, also keeps older sets while
// they are younger than that many days.
type Retention struct {
	Keep int `yaml:"keep" json:"keep"`
	Days int `yaml:"days,omitempty" json:"days,omitempty"`
}

// LocalSettings is the local directory target.
type LocalSettings struct {
	Enabled   bool      `yaml:"enabled" json:"enabled"`
	Path      string    `yaml:"path,omitempty" json:"path,omitempty"` // empty: the layout's default directory
	Retention Retention `yaml:"retention,omitempty" json:"retention,omitempty"`
}

// SFTPAuth holds the references of the SFTP credentials.
type SFTPAuth struct {
	Password   SecretRef `yaml:"password,omitempty" json:"password,omitempty"`
	PrivateKey SecretRef `yaml:"private_key,omitempty" json:"private_key,omitempty"`
}

// SFTPSettings is the SFTP target; the host key is pinned and there is no skip-verify switch.
type SFTPSettings struct {
	Enabled   bool      `yaml:"enabled" json:"enabled"`
	Host      string    `yaml:"host,omitempty" json:"host,omitempty"`
	Port      int       `yaml:"port,omitempty" json:"port,omitempty"`
	User      string    `yaml:"user,omitempty" json:"user,omitempty"`
	Dir       string    `yaml:"dir,omitempty" json:"dir,omitempty"`
	Auth      SFTPAuth  `yaml:"auth,omitempty" json:"auth,omitempty"`
	HostKey   string    `yaml:"host_key,omitempty" json:"host_key,omitempty"`
	Retention Retention `yaml:"retention,omitempty" json:"retention,omitempty"`
}

// S3Settings is the S3 target (any S3-compatible endpoint).
type S3Settings struct {
	Enabled   bool      `yaml:"enabled" json:"enabled"`
	Endpoint  string    `yaml:"endpoint,omitempty" json:"endpoint,omitempty"` // empty: the AWS default
	Region    string    `yaml:"region,omitempty" json:"region,omitempty"`
	Bucket    string    `yaml:"bucket,omitempty" json:"bucket,omitempty"`
	Prefix    string    `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	PathStyle bool      `yaml:"path_style,omitempty" json:"path_style,omitempty"`
	AccessKey SecretRef `yaml:"access_key,omitempty" json:"access_key,omitempty"`
	SecretKey SecretRef `yaml:"secret_key,omitempty" json:"secret_key,omitempty"`
	Retention Retention `yaml:"retention,omitempty" json:"retention,omitempty"`
}

// Targets groups the three target settings.
type Targets struct {
	Local LocalSettings `yaml:"local,omitempty" json:"local,omitempty"`
	SFTP  SFTPSettings  `yaml:"sftp,omitempty" json:"sftp,omitempty"`
	S3    S3Settings    `yaml:"s3,omitempty" json:"s3,omitempty"`
}

// Schedule is the optional daily run, off by default (Q4 = A).
type Schedule struct {
	Enabled bool   `yaml:"enabled" json:"enabled"`
	At      string `yaml:"at,omitempty" json:"at,omitempty"` // "HH:MM", local time of the hub
}

// Encryption names the key of the always-on age encryption (Q3 = C): a reference to a passphrase
// or an age identity, and an owner-chosen label that the manifest records. There is no switch.
type Encryption struct {
	Key   SecretRef `yaml:"key" json:"key"`
	KeyID string    `yaml:"key_id" json:"key_id"`
}

// Settings is the content of instance/backup.yaml (ADR 0051). It holds references, never secrets.
type Settings struct {
	Version    int        `yaml:"version,omitempty" json:"version,omitempty"`
	Targets    Targets    `yaml:"targets" json:"targets"`
	Schedule   Schedule   `yaml:"schedule,omitempty" json:"schedule,omitempty"`
	Encryption Encryption `yaml:"encryption" json:"encryption"`
}

var (
	keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	hostKey      = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}=?$`)
)

// WithDefaults fills the retention of an enabled target and the version.
func (s Settings) WithDefaults() Settings {
	if s.Version == 0 {
		s.Version = 1
	}

	fill := func(r *Retention) {
		if r.Keep == 0 {
			r.Keep = DefaultKeep
		}
	}

	fill(&s.Targets.Local.Retention)
	fill(&s.Targets.SFTP.Retention)
	fill(&s.Targets.S3.Retention)

	return s
}

// Enabled lists the enabled targets in the fixed order of Kinds.
func (s Settings) Enabled() []TargetKind {
	var out []TargetKind

	for _, k := range Kinds {
		if s.IsEnabled(k) {
			out = append(out, k)
		}
	}

	return out
}

// IsEnabled reports whether the target of kind k is enabled.
func (s Settings) IsEnabled(k TargetKind) bool {
	switch k {
	case KindLocal:
		return s.Targets.Local.Enabled
	case KindSFTP:
		return s.Targets.SFTP.Enabled
	case KindS3:
		return s.Targets.S3.Enabled
	}

	return false
}

// RetentionOf is the retention of the target of kind k.
func (s Settings) RetentionOf(k TargetKind) Retention {
	switch k {
	case KindLocal:
		return s.Targets.Local.Retention
	case KindSFTP:
		return s.Targets.SFTP.Retention
	case KindS3:
		return s.Targets.S3.Retention
	}

	return Retention{}
}

// Validate reports every problem at once, wrapped in ErrInvalidSettings, so a boot error is loud
// and complete. The encryption key is required: there is no unencrypted mode (Q3 = C).
func (s Settings) Validate() error {
	var p []string

	if !s.Encryption.Key.Valid() {
		p = append(p, "encryption.key must be a secret reference (secret:env|file|pm:<name>): sets are always encrypted")
	}

	if !keyIDPattern.MatchString(s.Encryption.KeyID) {
		p = append(p, "encryption.key_id must be a label of letters, digits, '.', '_' or '-'")
	}

	p = append(p, s.validateTargets()...)

	if s.Schedule.Enabled && !clockPattern.MatchString(s.Schedule.At) {
		p = append(p, "schedule.at must be HH:MM when the schedule is enabled")
	}

	if len(p) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalidSettings, strings.Join(p, "; "))
	}

	return nil
}

func (s Settings) validateTargets() []string {
	var p []string

	check := func(name string, r Retention) {
		if r.Keep < 0 || r.Days < 0 {
			p = append(p, name+".retention must not be negative")
		}
	}

	check("targets.local", s.Targets.Local.Retention)
	check("targets.sftp", s.Targets.SFTP.Retention)
	check("targets.s3", s.Targets.S3.Retention)

	p = append(p, s.validateSFTP()...)
	p = append(p, s.validateS3()...)

	return p
}

type namedRef struct {
	name string
	ref  SecretRef
}

func (s Settings) validateSFTP() []string {
	var p []string

	if t := s.Targets.SFTP; t.Enabled {
		for _, f := range []struct{ name, value string }{{"host", t.Host}, {"user", t.User}, {"dir", t.Dir}} {
			if f.value == "" {
				p = append(p, "targets.sftp."+f.name+" is required")
			}
		}

		if !hostKey.MatchString(t.HostKey) {
			p = append(p, "targets.sftp.host_key must pin the server key as SHA256:<base64> (there is no skip-verify)")
		}

		if t.Auth.Password == "" && t.Auth.PrivateKey == "" {
			p = append(p, "targets.sftp.auth needs a password or private_key reference")
		}

		p = append(p, badRefs("targets.sftp.auth", []namedRef{{"password", t.Auth.Password}, {"private_key", t.Auth.PrivateKey}})...)
	}

	return p
}

func (s Settings) validateS3() []string {
	var p []string

	if t := s.Targets.S3; t.Enabled {
		if t.Bucket == "" || t.Region == "" {
			p = append(p, "targets.s3.bucket and region are required")
		}

		if t.Endpoint != "" && !strings.HasPrefix(t.Endpoint, "https://") {
			p = append(p, "targets.s3.endpoint must be an https:// URL")
		}

		if t.AccessKey == "" || t.SecretKey == "" {
			p = append(p, "targets.s3.access_key and secret_key references are required")
		}

		p = append(p, badRefs("targets.s3", []namedRef{{"access_key", t.AccessKey}, {"secret_key", t.SecretKey}})...)
	}

	return p
}

// badRefs reports the non-empty values that are not references (a literal secret).
func badRefs(prefix string, refs []namedRef) []string {
	var p []string

	for _, r := range refs {
		if r.ref != "" && !r.ref.Valid() {
			p = append(p, prefix+"."+r.name+" must be a secret reference, never a value")
		}
	}

	return p
}
