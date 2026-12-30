package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type setting struct{ key, value string }

const managedKey = "gctx.managed"

func credentialURL(host string) string { return "https://" + host }

func sshCommand(p *Profile) string {
	return fmt.Sprintf("ssh -i '%s' -o IdentitiesOnly=yes", filepath.ToSlash(expandHome(p.SSHKey)))
}

func ghHelper(p *Profile) string {
	return fmt.Sprintf(`!f() { test "$1" = get || exit 0; t=$(gh auth token --hostname '%s' --user '%s') || exit 1; echo 'username=%s'; echo "password=$t"; }; f`,
		p.Host, p.Login, p.Login)
}

// settings es la configuración Git que materializa un perfil.
// Un valor repetido para la misma clave se añade en orden.
func settings(p *Profile) []setting {
	s := []setting{{"user.name", p.UserName}, {"user.email", p.Email}}
	switch p.Auth {
	case authSSH:
		if p.SSHKey != "" {
			s = append(s, setting{"core.sshCommand", sshCommand(p)})
		}
	case authHTTPS, authGH:
		base := "credential." + credentialURL(p.Host)
		s = append(s, setting{base + ".username", p.Login})
		if p.Auth == authGH {
			// El helper vacío descarta los heredados para que no respondan con otra cuenta.
			s = append(s, setting{base + ".helper", ""}, setting{base + ".helper", ghHelper(p)})
		} else if p.Host == "dev.azure.com" {
			s = append(s, setting{base + ".useHttpPath", "true"})
		}
	}
	if p.SignKey != "" {
		format := p.SignFormat
		if format == "" {
			format = "openpgp"
		}
		s = append(s,
			setting{"user.signingKey", expandHome(p.SignKey)},
			setting{"gpg.format", format},
			setting{"commit.gpgSign", "true"},
			setting{"tag.gpgSign", "true"})
	}
	return s
}

// overrides añade lo necesario para que el perfil de una regla de carpeta
// no se filtre en un repositorio asignado a otro perfil.
func overrides(p *Profile, rule *Profile) []setting {
	s := settings(p)
	if rule == nil || rule.Name == p.Name {
		return s
	}
	has := map[string]bool{}
	for _, v := range s {
		has[v.key] = true
	}
	if rule.Auth == authSSH && rule.SSHKey != "" && !has["core.sshCommand"] {
		s = append(s, setting{"core.sshCommand", "ssh"})
	}
	if rule.Auth == authGH {
		base := "credential." + credentialURL(rule.Host) + ".helper"
		if !has[base] {
			s = append(s, setting{base, ""})
			for _, h := range globalHelpers() {
				s = append(s, setting{base, h})
			}
		}
	}
	if rule.SignKey != "" && p.SignKey == "" {
		s = append(s, setting{"commit.gpgSign", "false"}, setting{"tag.gpgSign", "false"})
	}
	return s
}

func globalHelpers() []string {
	var all []string
	for _, scope := range []string{"--system", "--global"} {
		if out := gitGet(scope, "--includes", "--get-all", "credential.helper"); out != "" {
			all = append(all, strings.Split(out, "\n")...)
		}
	}
	return all
}

// unapply borra de .git/config solo lo que gctx escribió antes.
func unapply() error {
	keys := gitGet("--local", "--get-all", managedKey)
	for _, k := range strings.Split(keys, "\n") {
		if k == "" {
			continue
		}
		// Código 5: la clave ya no existe.
		if _, err := git("config", "--local", "--unset-all", k); err != nil && exitCode(err) != 5 {
			return err
		}
	}
	for _, k := range []string{managedKey, "gctx.profile"} {
		if _, err := git("config", "--local", "--unset-all", k); err != nil && exitCode(err) != 5 {
			return err
		}
	}
	return nil
}

func applyLocal(c *Config, r *Repo, p *Profile) error {
	if err := unapply(); err != nil {
		return err
	}
	var rule *Profile
	if m := c.ruleFor(r.GitDir); m != nil {
		rule = c.profile(m.Profile)
	}
	seen := map[string]bool{}
	for _, s := range overrides(p, rule) {
		if !seen[s.key] {
			seen[s.key] = true
			if _, err := git("config", "--local", "--add", managedKey, s.key); err != nil {
				return err
			}
			if _, err := git("config", "--local", "--replace-all", s.key, s.value); err != nil {
				return err
			}
		} else if _, err := git("config", "--local", "--add", s.key, s.value); err != nil {
			return err
		}
	}
	_, err := git("config", "--local", "gctx.profile", p.Name)
	return err
}

func profilesDir() (string, error) {
	d, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "profiles"), nil
}

// syncRules regenera los ficheros de perfil y los includeIf de la configuración global.
func syncRules(c *Config) error {
	dir, err := profilesDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	prefix := filepath.ToSlash(dir) + "/"

	// Se quitan y se vuelven a añadir para que queden al final y ganen a [user].
	out := gitGet("--global", "--null", "--get-regexp", `^includeif\..*\.path$`)
	done := map[string]bool{}
	for _, entry := range strings.Split(out, "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok || !strings.HasPrefix(value, prefix) || done[key] {
			continue
		}
		done[key] = true
		// Solo elimina los valores que apuntan a ficheros de gctx.
		if _, err := git("config", "--global", "--fixed-value", "--unset-all", key, value); err != nil && exitCode(err) != 5 {
			return err
		}
	}

	for i := range c.Profiles {
		p := &c.Profiles[i]
		file := filepath.Join(dir, p.Name+".gitconfig")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			return err
		}
		for _, s := range settings(p) {
			if _, err := git("config", "--file", file, "--add", s.key, s.value); err != nil {
				return err
			}
		}
	}

	condition := "gitdir:"
	if runtime.GOOS == "windows" {
		condition = "gitdir/i:"
	}
	c.sortRules()
	for _, r := range c.Rules {
		key := "includeIf." + condition + r.Dir + ".path"
		if _, err := git("config", "--global", "--add", key, prefix+r.Profile+".gitconfig"); err != nil {
			return err
		}
	}
	return nil
}
