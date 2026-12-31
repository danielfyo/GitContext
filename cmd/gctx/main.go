package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const usage = `gctx: the right identity in every repository

  gctx                      status: repo, branch, identity and remotes
  gctx add [profile]        create or edit a profile (wizard)
  gctx ls                   list profiles and rules
  gctx use [profile]        assign a profile to this repository
  gctx unuse                remove this repository's assignment
  gctx dir <profile> [path] use the profile for everything under a folder
  gctx undir [path]         remove a folder rule
  gctx login [profile]      authenticate and test the remote account
  gctx br [branch]          show or switch branches (-c branch: create)
  gctx rm <profile>         delete a profile
  gctx guard on|off         block commit/push with the wrong identity
  gctx init <shell>         integration with zsh, bash, fish or powershell
  gctx version              show the installed version
`

var stdin = bufio.NewReader(os.Stdin)

func ask(label, def string) (string, error) {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line, err := stdin.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		fmt.Println()
		return "", errors.New("input cancelled")
	}
	if line = strings.TrimSpace(line); line == "" {
		return def, nil
	}
	return line, nil
}

// choose returns the index picked by number or by name.
func choose(label string, options []string) (int, error) {
	for i, o := range options {
		fmt.Printf("  %d) %s\n", i+1, o)
	}
	answer, err := ask(label, "")
	if err != nil {
		return 0, err
	}
	if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(options) {
		return n - 1, nil
	}
	for i, o := range options {
		if o == answer {
			return i, nil
		}
	}
	return 0, errors.New("invalid option")
}

func pickProfile(c *Config, args []string) (*Profile, error) {
	if len(args) > 0 {
		if p := c.profile(args[0]); p != nil {
			return p, nil
		}
		return nil, fmt.Errorf("profile %q does not exist (gctx add %s)", args[0], args[0])
	}
	if len(c.Profiles) == 0 {
		return nil, errors.New("there are no profiles yet: create one with gctx add")
	}
	names := make([]string, len(c.Profiles))
	for i, p := range c.Profiles {
		names[i] = p.Name
	}
	i, err := choose("Profile", names)
	if err != nil {
		return nil, err
	}
	return &c.Profiles[i], nil
}

func cmdStatus() error {
	ctx, err := currentContext()
	if err != nil {
		name, email := ident("GIT_AUTHOR_IDENT")
		fmt.Printf("%s\nGlobal identity: %s <%s>\n", err, name, email)
		return nil
	}
	fmt.Printf("Repo:      %s (%s)\nBranch:    %s\nIdentity:  %s <%s>\n",
		cyan(ctx.Repo.Name), ctx.Repo.Root, ctx.Repo.Branch, ctx.Name, ctx.Email)
	switch {
	case ctx.Source == "":
		fmt.Println("Profile:   " + yellow("⚠ none → gctx use (or gctx add if you have no profiles)"))
	case ctx.Expected != nil:
		fmt.Printf("Profile:   %s, from %s (auth: %s)\n", ctx.Expected.Name, ctx.Source, ctx.Expected.Auth)
	}
	for _, p := range ctx.Problems {
		fmt.Println(red("  ✖ " + p))
	}
	remotes, _ := git("remote")
	for _, name := range strings.Fields(remotes) {
		url, _ := git("remote", "get-url", "--push", name)
		rm, ok := parseRemote(url)
		account := "local path"
		if ok {
			account = "account cannot be determined"
			if rm.scheme != "ssh" {
				user := rm.user
				if user == "" {
					user = gitGet("--get-urlmatch", "credential.username", "https://"+rm.host)
				}
				if user != "" {
					account = "user " + user
				}
			} else if cmd := gitGet("core.sshCommand"); strings.Contains(cmd, " -i ") {
				account = "profile key (" + cmd + ")"
			}
		}
		fmt.Printf("Remote:    %s %s → %s\n", name, redactURL(url), account)
		if ctx.Expected != nil {
			if p := remoteProblem(ctx.Expected, url); p != "" {
				fmt.Println(red("  ✖ " + p))
			}
		}
	}
	if !guardActive() {
		fmt.Println(yellow("Guard is off → gctx guard on"))
	}
	return nil
}

func cmdAdd(args []string) error {
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	c, err := loadConfig()
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("add", flag.ContinueOnError)
	var p Profile
	flags.StringVar(&p.UserName, "name", "", "name for commits")
	flags.StringVar(&p.Email, "email", "", "email for commits")
	flags.StringVar(&p.Auth, "auth", "", "none, ssh, https or gh")
	flags.StringVar(&p.Host, "host", "", "server, e.g. github.com")
	flags.StringVar(&p.Login, "login", "", "remote user (https, gh)")
	flags.StringVar(&p.SSHKey, "key", "", "SSH private key")
	flags.StringVar(&p.SignKey, "sign-key", "", "signing key (optional)")
	flags.StringVar(&p.SignFormat, "sign-format", "", "openpgp, ssh or x509")
	if err := flags.Parse(args); err != nil {
		return err
	}
	wizard := flags.NFlag() == 0
	if name == "" {
		if name, err = ask("Profile name (e.g. consultant)", ""); err != nil {
			return err
		}
	}
	p.Name = name
	if old := c.profile(name); old != nil {
		// Flags that were not given keep their value.
		merged := *old
		values := map[string]*string{"name": &merged.UserName, "email": &merged.Email, "auth": &merged.Auth, "host": &merged.Host,
			"login": &merged.Login, "key": &merged.SSHKey, "sign-key": &merged.SignKey, "sign-format": &merged.SignFormat}
		flags.Visit(func(f *flag.Flag) { *values[f.Name] = f.Value.String() })
		p = merged
	}
	if wizard {
		if p.UserName, err = ask("Name for commits", p.UserName); err != nil {
			return err
		}
		if p.Email, err = ask("Email for commits", p.Email); err != nil {
			return err
		}
		fmt.Println("Authentication: ssh, https (OAuth/token via your credential manager), gh (GitHub CLI), none")
		def := p.Auth
		if def == "" {
			def = authSSH
		}
		if p.Auth, err = ask("Method", def); err != nil {
			return err
		}
		if p.Auth != authNone {
			def = p.Host
			if def == "" {
				def = "github.com"
			}
			if p.Host, err = ask("Server", def); err != nil {
				return err
			}
		}
		switch p.Auth {
		case authSSH:
			def = p.SSHKey
			if def == "" {
				def = "~/.ssh/id_ed25519_" + p.Name
			}
			if p.SSHKey, err = ask("SSH key", def); err != nil {
				return err
			}
		case authHTTPS, authGH:
			if p.Login, err = ask("User on "+p.Host, p.Login); err != nil {
				return err
			}
		}
	}
	if p.Auth == "" {
		p.Auth = authNone
	}
	if p.SSHKey != "" && !strings.HasPrefix(p.SSHKey, "~") {
		if p.SSHKey, err = filepath.Abs(p.SSHKey); err != nil {
			return err
		}
	}
	if err := p.validate(); err != nil {
		return err
	}
	if old := c.profile(name); old != nil {
		*old = p
	} else {
		c.Profiles = append(c.Profiles, p)
	}
	if err := c.save(); err != nil {
		return err
	}
	if err := syncRules(c); err != nil {
		return err
	}
	fmt.Println(green("✔ profile " + p.Name + " saved"))
	if p.Auth != authNone {
		fmt.Println("  Authenticate it with: gctx login " + p.Name)
	}
	return nil
}

func cmdList() error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if len(c.Profiles) == 0 {
		fmt.Println("No profiles → gctx add")
		return nil
	}
	active := ""
	if ctx, err := currentContext(); err == nil && ctx.Expected != nil {
		active = ctx.Expected.Name
	}
	for _, p := range c.Profiles {
		mark := " "
		if p.Name == active {
			mark = "*"
		}
		fmt.Printf("%s %-14s %s <%s>  %s %s %s\n", mark, p.Name, p.UserName, p.Email, p.Auth, p.Host, p.Login)
	}
	for _, r := range c.Rules {
		fmt.Printf("  %s → %s\n", r.Dir, r.Profile)
	}
	return nil
}

func cmdUse(args []string) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	r, err := currentRepo()
	if err != nil {
		return err
	}
	p, err := pickProfile(c, args)
	if err != nil {
		return err
	}
	if err := applyLocal(c, r, p); err != nil {
		return err
	}
	fmt.Println(green(fmt.Sprintf("✔ %s uses %s <%s>", r.Name, p.Name, p.Email)))
	for _, problem := range mismatches(p) {
		fmt.Println(yellow("  ⚠ " + problem))
	}
	return nil
}

func cmdUnuse() error {
	if _, err := currentRepo(); err != nil {
		return err
	}
	if err := unapply(); err != nil {
		return err
	}
	fmt.Println("✔ repository assignment removed")
	return nil
}

func cmdDir(args []string, remove bool) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	var p *Profile
	if !remove {
		if p, err = pickProfile(c, args); err != nil {
			return err
		}
		if len(args) > 0 {
			args = args[1:]
		}
	}
	path := "."
	if len(args) > 0 {
		path = args[0]
	}
	dir, err := normalizeDir(path)
	if err != nil {
		return err
	}
	if strings.ContainsAny(dir, "*?[\r\n") {
		return errors.New("the path contains characters that Git treats as a pattern")
	}
	if !remove {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("not a folder: %s", dir)
		}
	}
	rules := []Rule{}
	found := false
	for _, r := range c.Rules {
		if foldPath(r.Dir) == foldPath(dir) {
			found = true
			continue
		}
		rules = append(rules, r)
	}
	if remove && !found {
		return fmt.Errorf("there is no rule for %s", dir)
	}
	if !remove {
		rules = append(rules, Rule{Dir: dir, Profile: p.Name})
	}
	c.Rules = rules
	c.sortRules()
	if err := c.save(); err != nil {
		return err
	}
	if err := syncRules(c); err != nil {
		return err
	}
	if remove {
		fmt.Println("✔ rule removed: " + dir)
	} else {
		fmt.Println(green("✔ " + dir + " → " + p.Name))
	}
	return nil
}

func cmdRemove(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: gctx rm <profile>")
	}
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if _, err := pickProfile(c, args); err != nil {
		return err
	}
	for _, r := range c.Rules {
		if r.Profile == args[0] {
			return fmt.Errorf("the profile is used in %s (gctx undir %s)", r.Dir, r.Dir)
		}
	}
	for i, p := range c.Profiles {
		if p.Name == args[0] {
			c.Profiles = append(c.Profiles[:i], c.Profiles[i+1:]...)
			break
		}
	}
	if err := c.save(); err != nil {
		return err
	}
	dir, err := profilesDir()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, args[0]+".gitconfig")); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("✔ profile deleted")
	return nil
}

func cmdLogin(args []string) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	p, err := pickProfile(c, args)
	if err != nil {
		return err
	}
	switch p.Auth {
	case authSSH:
		return loginSSH(p)
	case authGH:
		if _, err := exec.LookPath("gh"); err != nil {
			return errors.New("install GitHub CLI: https://cli.github.com")
		}
		if exec.Command("gh", "auth", "token", "--hostname", p.Host, "--user", p.Login).Run() != nil {
			fmt.Printf("Sign in as %s\n", p.Login)
			if err := interactive("gh", "auth", "login", "--hostname", p.Host); err != nil {
				return err
			}
		}
		if err := exec.Command("gh", "auth", "token", "--hostname", p.Host, "--user", p.Login).Run(); err != nil {
			return fmt.Errorf("gh has no session for %s on %s", p.Login, p.Host)
		}
		fmt.Println(green("✔ session available for " + p.Login))
	case authHTTPS:
		return loginHTTPS(p)
	default:
		fmt.Println("This profile does not use remote authentication.")
	}
	return nil
}

func loginSSH(p *Profile) error {
	if p.SSHKey == "" {
		fmt.Println("Profile without its own key: your SSH config/agent is used.")
	} else {
		key := expandHome(p.SSHKey)
		if _, err := os.Stat(key); os.IsNotExist(err) {
			answer, err := ask(key+" does not exist. Generate an ed25519 key? (y/n)", "n")
			if err != nil || !strings.EqualFold(answer, "y") {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
				return err
			}
			if err := interactive("ssh-keygen", "-t", "ed25519", "-C", p.Email, "-f", key); err != nil {
				return err
			}
		}
		if pub, err := os.ReadFile(key + ".pub"); err == nil {
			fmt.Printf("\nAdd this public key to your %s account:\n\n%s\n", p.Host, pub)
			if _, err := ask("Press Enter once it has been added", ""); err != nil {
				return err
			}
		}
	}
	if p.Host == "" {
		return nil
	}
	host := p.Host
	if host == "dev.azure.com" {
		host = "ssh.dev.azure.com"
	}
	args := []string{"-T"}
	if p.SSHKey != "" {
		args = append(args, "-i", expandHome(p.SSHKey), "-o", "IdentitiesOnly=yes")
	}
	// Many servers return an error even when authentication works.
	_ = interactive("ssh", append(args, "git@"+host)...)
	fmt.Println("Check in the message above that the account is the right one.")
	return nil
}

func loginHTTPS(p *Profile) error {
	helpers := globalHelpers()
	if len(helpers) == 0 {
		return errors.New("no credential manager configured; install Git Credential Manager: https://github.com/git-ecosystem/git-credential-manager")
	}
	for _, h := range helpers {
		if h == "store" || strings.HasPrefix(h, "store ") {
			fmt.Println(yellow("⚠ the 'store' helper saves the token in plain text"))
		}
	}
	base := "credential." + credentialURL(p.Host)
	opts := []string{"-c", base + ".username=" + p.Login}
	if p.Host == "dev.azure.com" {
		opts = append(opts, "-c", base+".useHttpPath=true")
	}
	input := fmt.Sprintf("protocol=https\nhost=%s\nusername=%s\n", p.Host, p.Login)
	if p.Host == "dev.azure.com" {
		input += "path=" + p.Login + "\n"
	}
	fill := exec.Command("git", append(opts, "credential", "fill")...)
	fill.Stdin, fill.Stderr = strings.NewReader(input+"\n"), os.Stderr
	// The output contains the secret: it is only passed back to the manager, never printed.
	secret, err := fill.Output()
	if err != nil {
		return errors.New("authentication was not completed")
	}
	approve := exec.Command("git", append(opts, "credential", "approve")...)
	approve.Stdin, approve.Stderr = strings.NewReader(string(secret)), os.Stderr
	if err := approve.Run(); err != nil {
		return err
	}
	fmt.Println(green("✔ credential handed to your manager; the server will validate it on the next fetch/push"))
	return nil
}

func cmdBranch(args []string) error {
	if _, err := currentRepo(); err != nil {
		return err
	}
	switch {
	case len(args) == 2 && args[0] == "-c":
		return interactive("git", "switch", "-c", args[1])
	case len(args) == 1:
		return interactive("git", "switch", args[0])
	case len(args) > 1:
		return errors.New("usage: gctx br [branch] | gctx br -c branch")
	}
	out, err := git("for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return err
	}
	branches := strings.Fields(out)
	if len(branches) == 0 {
		return errors.New("there are no branches with commits yet")
	}
	current, _ := git("symbolic-ref", "--quiet", "--short", "HEAD")
	fmt.Println("Current branch: " + cyan(current))
	i, err := choose("Switch to", branches)
	if err != nil {
		return err
	}
	return interactive("git", "switch", branches[i])
}

func run(args []string) error {
	if len(args) == 0 {
		return cmdStatus()
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "status", "who":
		return cmdStatus()
	case "add":
		return cmdAdd(rest)
	case "ls":
		return cmdList()
	case "use":
		return cmdUse(rest)
	case "unuse":
		return cmdUnuse()
	case "dir":
		return cmdDir(rest, false)
	case "undir":
		return cmdDir(rest, true)
	case "rm":
		return cmdRemove(rest)
	case "login":
		return cmdLogin(rest)
	case "br", "branch":
		return cmdBranch(rest)
	case "prompt":
		printPrompt()
	case "init":
		if len(rest) != 1 {
			return errors.New("usage: gctx init zsh|bash|fish|powershell")
		}
		s, err := initScript(rest[0])
		fmt.Print(s)
		return err
	case "guard":
		if len(rest) == 0 {
			return errors.New("usage: gctx guard on|off")
		}
		if rest[0] == "commit" || rest[0] == "push" {
			url := ""
			if len(rest) > 1 {
				url = rest[1]
			}
			return runGuard(rest[0], url)
		}
		c, err := loadConfig()
		if err != nil {
			return err
		}
		switch rest[0] {
		case "on":
			if err := guardOn(c); err != nil {
				return err
			}
			fmt.Println(green("✔ guard enabled"))
		case "off":
			if err := guardOff(c); err != nil {
				return err
			}
			fmt.Println("✔ guard disabled")
		default:
			return errors.New("usage: gctx guard on|off")
		}
	case "version", "-v", "--version":
		fmt.Println("gctx " + buildVersion())
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		return fmt.Errorf("unknown command: %s\n\n%s", cmd, usage)
	}
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		if !errors.Is(err, errBlocked) {
			fmt.Fprintln(os.Stderr, red("gctx: "+err.Error()))
		}
		os.Exit(1)
	}
}
