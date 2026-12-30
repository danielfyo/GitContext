package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

type Context struct {
	Config   *Config
	Repo     *Repo
	Expected *Profile
	Source   string // "repositorio" o "carpeta <ruta>"
	Name     string
	Email    string
	Problems []string
}

// ident devuelve nombre y correo que Git usaría realmente, incluidas las variables de entorno.
func ident(kind string) (string, string) {
	out, err := git("var", kind)
	if err != nil {
		return "", ""
	}
	open, end := strings.LastIndex(out, "<"), strings.LastIndex(out, ">")
	if open < 0 || end < open {
		return "", ""
	}
	return strings.TrimSpace(out[:open]), out[open+1 : end]
}

func currentContext() (*Context, error) {
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	r, err := currentRepo()
	if err != nil {
		return nil, err
	}
	ctx := &Context{Config: c, Repo: r}
	ctx.Name, ctx.Email = ident("GIT_AUTHOR_IDENT")

	name, source := gitGet("--local", "gctx.profile"), "repositorio"
	if name == "" {
		if rule := c.ruleFor(r.GitDir); rule != nil {
			name, source = rule.Profile, "carpeta "+rule.Dir
		}
	}
	if name == "" {
		return ctx, nil
	}
	ctx.Source = source
	if ctx.Expected = c.profile(name); ctx.Expected == nil {
		ctx.Problems = []string{fmt.Sprintf("el perfil %q ya no existe", name)}
		return ctx, nil
	}
	ctx.Problems = mismatches(ctx.Expected)
	return ctx, nil
}

func mismatches(p *Profile) []string {
	var out []string
	for _, kind := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		who := "autor"
		if kind == "GIT_COMMITTER_IDENT" {
			who = "committer"
		}
		name, email := ident(kind)
		if name != p.UserName || !strings.EqualFold(email, p.Email) {
			out = append(out, fmt.Sprintf("el %s sería %s <%s>, se esperaba %s <%s>", who, name, email, p.UserName, p.Email))
		}
	}
	switch p.Auth {
	case authSSH:
		if p.SSHKey == "" {
			break
		}
		if os.Getenv("GIT_SSH_COMMAND") != "" {
			out = append(out, "la variable GIT_SSH_COMMAND anula la llave SSH del perfil")
		} else if gitGet("core.sshCommand") != sshCommand(p) {
			out = append(out, "la llave SSH configurada no es la del perfil")
		}
	case authHTTPS, authGH:
		target := credentialURL(p.Host)
		if got := gitGet("--get-urlmatch", "credential.username", target); got != p.Login {
			out = append(out, fmt.Sprintf("el usuario HTTPS de %s es %q, se esperaba %q", p.Host, got, p.Login))
		}
		if p.Auth == authGH && gitGet("--get-urlmatch", "credential.helper", target) != ghHelper(p) {
			out = append(out, "las credenciales no vienen de la cuenta de GitHub CLI del perfil")
		}
	}
	return out
}

type remote struct{ scheme, host, user string }

// parseRemote devuelve ok=false para rutas locales.
func parseRemote(raw string) (remote, bool) {
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" {
			return remote{}, false
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme == "git+ssh" || scheme == "ssh+git" {
			scheme = "ssh"
		}
		user := u.User.Username()
		if looksLikeToken(user) {
			user = ""
		}
		return remote{scheme, strings.ToLower(u.Hostname()), user}, true
	}
	// Sintaxis scp: [usuario@]host:ruta
	host, _, ok := strings.Cut(raw, ":")
	if !ok || len(host) < 2 || strings.ContainsAny(host, `/\`) {
		return remote{}, false
	}
	user := ""
	if i := strings.LastIndex(host, "@"); i >= 0 {
		user, host = host[:i], host[i+1:]
	}
	return remote{"ssh", strings.ToLower(host), user}, true
}

func looksLikeToken(s string) bool {
	for _, prefix := range []string{"ghp_", "gho_", "ghu_", "ghs_", "github_pat_", "glpat-", "ATBB", "ATCTT"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return len(s) >= 40 && !strings.Contains(s, "@")
}

// redactURL oculta usuarios o tokens incrustados en URLs http(s).
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil || !strings.HasPrefix(u.Scheme, "http") {
		return raw
	}
	u.User = nil
	return u.String()
}

// sshHostname resuelve alias de ~/.ssh/config.
func sshHostname(host string) string {
	if strings.HasPrefix(host, "-") {
		return host
	}
	out, err := exec.Command("ssh", "-G", host).Output()
	if err != nil {
		return host
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "hostname "); ok {
			return strings.ToLower(v)
		}
	}
	return host
}

func canonicalHost(h string) string {
	switch h = strings.ToLower(h); h {
	case "ssh.github.com":
		return "github.com"
	case "altssh.gitlab.com":
		return "gitlab.com"
	case "altssh.bitbucket.org":
		return "bitbucket.org"
	case "ssh.dev.azure.com":
		return "dev.azure.com"
	}
	return h
}

func remoteProblem(p *Profile, raw string) string {
	if p.Auth == authNone {
		return ""
	}
	rm, ok := parseRemote(raw)
	if !ok {
		return ""
	}
	isSSH := rm.scheme == "ssh"
	if isSSH != (p.Auth == authSSH) {
		return fmt.Sprintf("el remoto usa %s pero el perfil %q se autentica por %s", rm.scheme, p.Name, p.Auth)
	}
	host := rm.host
	if isSSH {
		host = sshHostname(host)
	}
	if p.Host != "" && canonicalHost(host) != canonicalHost(p.Host) {
		return fmt.Sprintf("el remoto está en %s y el perfil %q es de %s", host, p.Name, p.Host)
	}
	if !isSSH && rm.user != "" && p.Login != "" && rm.user != p.Login {
		return fmt.Sprintf("la URL del remoto fija el usuario %q, se esperaba %q", rm.user, p.Login)
	}
	return ""
}
