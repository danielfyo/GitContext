package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

const (
	authNone  = "none"
	authSSH   = "ssh"
	authHTTPS = "https"
	authGH    = "gh"
)

type Profile struct {
	Name       string `json:"name"`
	UserName   string `json:"user_name"`
	Email      string `json:"email"`
	Auth       string `json:"auth"`
	Host       string `json:"host,omitempty"`
	Login      string `json:"login,omitempty"`
	SSHKey     string `json:"ssh_key,omitempty"`
	SignKey    string `json:"sign_key,omitempty"`
	SignFormat string `json:"sign_format,omitempty"`
}

type Rule struct {
	Dir     string `json:"dir"`
	Profile string `json:"profile"`
}

type Config struct {
	Profiles []Profile `json:"profiles"`
	Rules    []Rule    `json:"rules"`
	// core.hooksPath that existed before the guard was enabled.
	PreviousHooks string `json:"previous_hooks,omitempty"`
}

var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func configDir() (string, error) {
	if d := os.Getenv("GCTX_HOME"); d != "" {
		return filepath.Abs(d)
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "gctx"), nil
}

func loadConfig() (*Config, error) {
	dir, err := configDir()
	if err != nil {
		return nil, err
	}
	c := &Config{}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("corrupt configuration in %s: %w", dir, err)
	}
	return c, nil
}

func (c *Config) save() error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "config.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "config.json"))
}

func (c *Config) profile(name string) *Profile {
	for i := range c.Profiles {
		if c.Profiles[i].Name == name {
			return &c.Profiles[i]
		}
	}
	return nil
}

func (p *Profile) validate() error {
	if !profileName.MatchString(p.Name) {
		return fmt.Errorf("invalid profile name: %q (use letters, numbers, . _ -)", p.Name)
	}
	if p.UserName == "" || p.Email == "" {
		return errors.New("name and email are required")
	}
	switch p.Auth {
	case authNone, authSSH:
	case authHTTPS, authGH:
		if p.Host == "" || p.Login == "" {
			return fmt.Errorf("%s authentication requires --host and --login", p.Auth)
		}
	default:
		return fmt.Errorf("unknown authentication: %q (none, ssh, https, gh)", p.Auth)
	}
	if p.SignFormat != "" && p.SignFormat != "ssh" && p.SignFormat != "openpgp" && p.SignFormat != "x509" {
		return fmt.Errorf("unknown signing format: %q (openpgp, ssh, x509)", p.SignFormat)
	}
	for _, v := range []string{p.UserName, p.Email, p.Host, p.Login, p.SSHKey, p.SignKey} {
		if strings.ContainsAny(v, "\r\n\x00") {
			return errors.New("values cannot contain line breaks")
		}
	}
	if strings.ContainsAny(p.Host, "/ \"'") || strings.ContainsAny(p.Login, " \"'`$\\;&|<>()") && p.Auth == authGH {
		return errors.New("host or login contains characters that are not allowed")
	}
	if strings.Contains(p.SSHKey, "'") {
		return errors.New("the SSH key path cannot contain single quotes")
	}
	return nil
}

// normalizeDir returns the real path, with "/" and a trailing slash, as includeIf compares it.
func normalizeDir(dir string) (string, error) {
	abs, err := filepath.Abs(expandHome(dir))
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return strings.TrimSuffix(filepath.ToSlash(abs), "/") + "/", nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func foldPath(p string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(p)
	}
	return p
}

// ruleFor returns the most specific rule that contains gitDir.
func (c *Config) ruleFor(gitDir string) *Rule {
	gitDir = foldPath(strings.TrimSuffix(filepath.ToSlash(gitDir), "/") + "/")
	var best *Rule
	for i := range c.Rules {
		r := &c.Rules[i]
		if strings.HasPrefix(gitDir, foldPath(r.Dir)) && (best == nil || len(r.Dir) > len(best.Dir)) {
			best = r
		}
	}
	return best
}

// sortRules puts the most specific folders last: in Git the last include wins.
func (c *Config) sortRules() {
	sort.SliceStable(c.Rules, func(i, j int) bool { return len(c.Rules[i].Dir) < len(c.Rules[j].Dir) })
}
