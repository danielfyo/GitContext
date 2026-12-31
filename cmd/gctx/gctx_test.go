package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		e.t.Fatalf("%s %v: expected failure with %q, err=%v\n%s", name, args, want, err, out)
	}
}

func (e env) repo(rel string) string {
	dir := filepath.Join(e.home, rel)
	e.must(e.home, "git", "init", "-q", "-b", "main", dir)
	return dir
}

func (e env) profiles() {
	e.must(e.home, "gctx", "add", "consultant", "--name", "Ana C", "--email", "ana@consulting.test", "--auth", "https", "--host", "github.com", "--login", "ana-c")
	e.must(e.home, "gctx", "add", "client", "--name", "Ana X", "--email", "ana@client.test", "--auth", "ssh", "--host", "github.com", "--key", filepath.Join(e.home, "key"))
}

func TestFolderRulesAndOverride(t *testing.T) {
	e := newEnv(t)
	e.profiles()
	if err := os.MkdirAll(filepath.Join(e.home, "work", "client"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.must(e.home, "gctx", "dir", "consultant", filepath.Join(e.home, "work"))
	e.must(e.home, "gctx", "dir", "client", filepath.Join(e.home, "work", "client"))

	email := func(dir string) string { return e.must(dir, "git", "config", "user.email") }
	outer, inner, other := e.repo("work/a"), e.repo("work/client/b"), e.repo("other")
	for dir, want := range map[string]string{outer: "ana@consulting.test", inner: "ana@client.test", other: "global@x.test"} {
		if got := email(dir); got != want {
			t.Errorf("%s: %s, expected %s", dir, got, want)
		}
	}

	// The manual assignment wins and does not inherit the folder's SSH key.
	e.must(inner, "gctx", "use", "consultant")
	if got := email(inner); got != "ana@consulting.test" {
		t.Errorf("override: %s", got)
	}
	if got := e.must(inner, "git", "config", "core.sshCommand"); got != "ssh" {
		t.Errorf("inherited sshCommand: %s", got)
	}
	e.must(inner, "gctx", "unuse")
	if got := email(inner); got != "ana@client.test" {
		t.Errorf("unuse: %s", got)
	}

	e.must(e.home, "gctx", "undir", filepath.Join(e.home, "work", "client"))
	if got := email(inner); got != "ana@consulting.test" {
		t.Errorf("undir: %s", got)
	}
	e.fails(e.home, "is used in", "gctx", "rm", "consultant")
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

	out := e.must(dir, "git", "commit", "--allow-empty", "-m", "no profile")
	if !strings.Contains(out, "has no profile") {
		t.Errorf("missing warning: %s", out)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Error("the repository's own hook did not run")
	}

	e.must(dir, "gctx", "use", "client")
	e.must(dir, "git", "commit", "--allow-empty", "-m", "correct")
	e.must(dir, "git", "config", "user.email", "ana@consulting.test")
	e.fails(dir, "commit blocked", "git", "commit", "--allow-empty", "-m", "crossed")
	t.Setenv("GCTX_SKIP", "1")
	e.must(dir, "git", "commit", "--allow-empty", "-m", "forced")

	e.must(e.home, "gctx", "guard", "off")
	if out, _ := e.run(e.home, "git", "config", "--global", "core.hooksPath"); out != "" {
		t.Errorf("hooksPath not restored: %s", out)
	}
}

func TestGuardSurvivesMovedExecutable(t *testing.T) {
	e := newEnv(t)
	e.profiles()
	e.must(e.home, "gctx", "guard", "on")
	dir := e.repo("r")
	e.must(dir, "gctx", "use", "client")
	e.must(dir, "git", "config", "user.email", "ana@consulting.test")

	// Simulate an upgrade: the recorded path is gone but gctx is in PATH.
	hook := filepath.Join(e.home, "gctx", "hooks", "pre-commit")
	script := hookScript("pre-commit", filepath.ToSlash(filepath.Join(e.home, "gone")), "")
	if err := os.WriteFile(hook, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(e.home, "bin")
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, filepath.Base(binary)), data, 0o755); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(bin, "gctx")
	if runtime.GOOS != "windows" {
		if err := os.Rename(name+".exe", name); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	e.fails(dir, "commit blocked", "git", "commit", "--allow-empty", "-m", "crossed")
}

func TestTokensAreNotShown(t *testing.T) {
	const raw = "https://ghp_abc123@github.com/a/b.git"
	if rm, _ := parseRemote(raw); rm.user != "" {
		t.Errorf("user: %s", rm.user)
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
		{https, "https://other@dev.azure.com/org/p/_git/r", false},
	}
	for _, c := range cases {
		if got := remoteProblem(c.p, c.url); (got == "") != c.ok {
			t.Errorf("%s: %q", c.url, got)
		}
	}
}
