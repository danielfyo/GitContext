package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gctx-bin")
	if err != nil {
		panic(err)
	}
	binary = filepath.Join(dir, "gctx.exe")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type env struct {
	t    *testing.T
	home string
}

func newEnv(t *testing.T) env {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GCTX_HOME", filepath.Join(home, "gctx"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("NO_COLOR", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_SSH_COMMAND", "GCTX_SKIP"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	e := env{t, home}
	e.must(home, "git", "config", "--global", "user.name", "Global")
	e.must(home, "git", "config", "--global", "user.email", "global@x.test")
	return e
}

func (e env) run(dir, name string, args ...string) (string, error) {
	if name == "gctx" {
		name = binary
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (e env) must(dir, name string, args ...string) string {
	e.t.Helper()
	out, err := e.run(dir, name, args...)
	if err != nil {
		e.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func (e env) fails(dir, want, name string, args ...string) {
	e.t.Helper()
	out, err := e.run(dir, name, args...)
	if err == nil || !strings.Contains(out, want) {
		e.t.Fatalf("%s %v: se esperaba fallo con %q, err=%v\n%s", name, args, want, err, out)
	}
}

func (e env) repo(rel string) string {
	dir := filepath.Join(e.home, rel)
	e.must(e.home, "git", "init", "-q", "-b", "main", dir)
	return dir
}

func (e env) profiles() {
	e.must(e.home, "gctx", "add", "consultor", "--name", "Ana C", "--email", "ana@consultora.test", "--auth", "https", "--host", "github.com", "--login", "ana-c")
	e.must(e.home, "gctx", "add", "cliente", "--name", "Ana X", "--email", "ana@cliente.test", "--auth", "ssh", "--host", "github.com", "--key", filepath.Join(e.home, "key"))
}

func TestFolderRulesAndOverride(t *testing.T) {
	e := newEnv(t)
	e.profiles()
	if err := os.MkdirAll(filepath.Join(e.home, "work", "cliente"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.must(e.home, "gctx", "dir", "consultor", filepath.Join(e.home, "work"))
	e.must(e.home, "gctx", "dir", "cliente", filepath.Join(e.home, "work", "cliente"))

	email := func(dir string) string { return e.must(dir, "git", "config", "user.email") }
	outer, inner, other := e.repo("work/a"), e.repo("work/cliente/b"), e.repo("other")
	for dir, want := range map[string]string{outer: "ana@consultora.test", inner: "ana@cliente.test", other: "global@x.test"} {
		if got := email(dir); got != want {
			t.Errorf("%s: %s, se esperaba %s", dir, got, want)
		}
	}

	// La asignación manual gana y no hereda la llave SSH de la carpeta.
	e.must(inner, "gctx", "use", "consultor")
	if got := email(inner); got != "ana@consultora.test" {
		t.Errorf("override: %s", got)
	}
	if got := e.must(inner, "git", "config", "core.sshCommand"); got != "ssh" {
		t.Errorf("sshCommand heredado: %s", got)
	}
	e.must(inner, "gctx", "unuse")
	if got := email(inner); got != "ana@cliente.test" {
		t.Errorf("unuse: %s", got)
	}

	e.must(e.home, "gctx", "undir", filepath.Join(e.home, "work", "cliente"))
	if got := email(inner); got != "ana@consultora.test" {
		t.Errorf("undir: %s", got)
	}
	e.fails(e.home, "se usa en", "gctx", "rm", "consultor")
}

func TestGuardBlocksWrongIdentity(t *testing.T) {
	e := newEnv(t)
	e.profiles()
	e.must(e.home, "gctx", "guard", "on")
	dir := e.repo("r")
	ran := filepath.Join(dir, "hook-ran")
	hook := "#!/bin/sh\ntouch hook-ran\n"
	if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}

	out := e.must(dir, "git", "commit", "--allow-empty", "-m", "sin perfil")
	if !strings.Contains(out, "no tiene perfil") {
		t.Errorf("falta el aviso: %s", out)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Error("no se ejecutó el hook propio del repositorio")
	}

	e.must(dir, "gctx", "use", "cliente")
	e.must(dir, "git", "commit", "--allow-empty", "-m", "correcto")
	e.must(dir, "git", "config", "user.email", "ana@consultora.test")
	e.fails(dir, "commit bloqueado", "git", "commit", "--allow-empty", "-m", "cruzado")
	t.Setenv("GCTX_SKIP", "1")
	e.must(dir, "git", "commit", "--allow-empty", "-m", "forzado")

	e.must(e.home, "gctx", "guard", "off")
	if out, _ := e.run(e.home, "git", "config", "--global", "core.hooksPath"); out != "" {
		t.Errorf("hooksPath sin restaurar: %s", out)
	}
}

func TestTokensAreNotShown(t *testing.T) {
	const raw = "https://ghp_abc123@github.com/a/b.git"
	if rm, _ := parseRemote(raw); rm.user != "" {
		t.Errorf("usuario: %s", rm.user)
	}
	if got := redactURL(raw); got != "https://github.com/a/b.git" {
		t.Errorf("url: %s", got)
	}
}

func TestRemoteProblem(t *testing.T) {
	ssh := &Profile{Name: "c", Auth: authSSH, Host: "github.com"}
	https := &Profile{Name: "d", Auth: authHTTPS, Host: "dev.azure.com", Login: "org"}
	cases := []struct {
		p   *Profile
		url string
		ok  bool
	}{
		{ssh, "git@github.com:a/b.git", true},
		{ssh, "ssh://git@ssh.github.com:443/a/b.git", true},
		{ssh, "/tmp/repo.git", true},
		{ssh, `C:\repos\x.git`, true},
		{ssh, "https://github.com/a/b.git", false},
		{ssh, "git@gitlab.com:a/b.git", false},
		{https, "https://org@dev.azure.com/org/p/_git/r", true},
		{https, "https://otro@dev.azure.com/org/p/_git/r", false},
	}
	for _, c := range cases {
		if got := remoteProblem(c.p, c.url); (got == "") != c.ok {
			t.Errorf("%s: %q", c.url, got)
		}
	}
}
