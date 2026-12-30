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

const usage = `gctx: la identidad correcta en cada repositorio

  gctx                     estado: repo, rama, identidad y remotos
  gctx add [perfil]        crear o editar un perfil (asistente)
  gctx ls                  listar perfiles y reglas
  gctx use [perfil]        asignar un perfil a este repositorio
  gctx unuse               quitar la asignación de este repositorio
  gctx dir <perfil> [ruta] usar el perfil en todo lo que haya bajo una carpeta
  gctx undir [ruta]        quitar la regla de una carpeta
  gctx login [perfil]      autenticar y probar la cuenta remota
  gctx br [rama]           ver o cambiar de rama (-c rama: crear)
  gctx rm <perfil>         borrar un perfil
  gctx guard on|off        bloquear commit/push con la identidad equivocada
  gctx init <shell>        integración con zsh, bash, fish o powershell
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
		return "", errors.New("entrada cancelada")
	}
	if line = strings.TrimSpace(line); line == "" {
		return def, nil
	}
	return line, nil
}

// choose devuelve el índice elegido por número o por nombre.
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
	return 0, errors.New("opción no válida")
}

func pickProfile(c *Config, args []string) (*Profile, error) {
	if len(args) > 0 {
		if p := c.profile(args[0]); p != nil {
			return p, nil
		}
		return nil, fmt.Errorf("no existe el perfil %q (gctx add %s)", args[0], args[0])
	}
	if len(c.Profiles) == 0 {
		return nil, errors.New("aún no hay perfiles: crea uno con gctx add")
	}
	names := make([]string, len(c.Profiles))
	for i, p := range c.Profiles {
		names[i] = p.Name
	}
	i, err := choose("Perfil", names)
	if err != nil {
		return nil, err
	}
	return &c.Profiles[i], nil
}

func cmdStatus() error {
	ctx, err := currentContext()
	if err != nil {
		name, email := ident("GIT_AUTHOR_IDENT")
		fmt.Printf("%s\nIdentidad global: %s <%s>\n", err, name, email)
		return nil
	}
	fmt.Printf("Repo:      %s (%s)\nRama:      %s\nIdentidad: %s <%s>\n",
		cyan(ctx.Repo.Name), ctx.Repo.Root, ctx.Repo.Branch, ctx.Name, ctx.Email)
	switch {
	case ctx.Source == "":
		fmt.Println("Perfil:    " + yellow("⚠ ninguno → gctx use (o gctx add si no tienes perfiles)"))
	case ctx.Expected != nil:
		fmt.Printf("Perfil:    %s, por %s (auth: %s)\n", ctx.Expected.Name, ctx.Source, ctx.Expected.Auth)
	}
	for _, p := range ctx.Problems {
		fmt.Println(red("  ✖ " + p))
	}
	remotes, _ := git("remote")
	for _, name := range strings.Fields(remotes) {
		url, _ := git("remote", "get-url", "--push", name)
		rm, ok := parseRemote(url)
		account := "ruta local"
		if ok {
			account = "cuenta no determinable"
			if rm.scheme != "ssh" {
				user := rm.user
				if user == "" {
					user = gitGet("--get-urlmatch", "credential.username", "https://"+rm.host)
				}
				if user != "" {
					account = "usuario " + user
				}
			} else if cmd := gitGet("core.sshCommand"); strings.Contains(cmd, " -i ") {
				account = "llave del perfil (" + cmd + ")"
			}
		}
		fmt.Printf("Remoto:    %s %s → %s\n", name, redactURL(url), account)
		if ctx.Expected != nil {
			if p := remoteProblem(ctx.Expected, url); p != "" {
				fmt.Println(red("  ✖ " + p))
			}
		}
	}
	if !guardActive() {
		fmt.Println(yellow("Protección desactivada → gctx guard on"))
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
	flags.StringVar(&p.UserName, "name", "", "nombre para los commits")
	flags.StringVar(&p.Email, "email", "", "correo para los commits")
	flags.StringVar(&p.Auth, "auth", "", "none, ssh, https o gh")
	flags.StringVar(&p.Host, "host", "", "servidor, p. ej. github.com")
	flags.StringVar(&p.Login, "login", "", "usuario remoto (https, gh)")
	flags.StringVar(&p.SSHKey, "key", "", "llave SSH privada")
	flags.StringVar(&p.SignKey, "sign-key", "", "llave de firma (opcional)")
	flags.StringVar(&p.SignFormat, "sign-format", "", "openpgp, ssh o x509")
	if err := flags.Parse(args); err != nil {
		return err
	}
	wizard := flags.NFlag() == 0
	if name == "" {
		if name, err = ask("Nombre del perfil (p. ej. consultor)", ""); err != nil {
			return err
		}
	}
	p.Name = name
	if old := c.profile(name); old != nil {
		// Los flags no indicados conservan su valor.
		merged := *old
		values := map[string]*string{"name": &merged.UserName, "email": &merged.Email, "auth": &merged.Auth, "host": &merged.Host,
			"login": &merged.Login, "key": &merged.SSHKey, "sign-key": &merged.SignKey, "sign-format": &merged.SignFormat}
		flags.Visit(func(f *flag.Flag) { *values[f.Name] = f.Value.String() })
		p = merged
	}
	if wizard {
		if p.UserName, err = ask("Nombre para los commits", p.UserName); err != nil {
			return err
		}
		if p.Email, err = ask("Correo para los commits", p.Email); err != nil {
			return err
		}
		fmt.Println("Autenticación: ssh, https (OAuth/token vía tu gestor de credenciales), gh (GitHub CLI), none")
		def := p.Auth
		if def == "" {
			def = authSSH
		}
		if p.Auth, err = ask("Método", def); err != nil {
			return err
		}
		if p.Auth != authNone {
			def = p.Host
			if def == "" {
				def = "github.com"
			}
			if p.Host, err = ask("Servidor", def); err != nil {
				return err
			}
		}
		switch p.Auth {
		case authSSH:
			def = p.SSHKey
			if def == "" {
				def = "~/.ssh/id_ed25519_" + p.Name
			}
			if p.SSHKey, err = ask("Llave SSH", def); err != nil {
				return err
			}
		case authHTTPS, authGH:
			if p.Login, err = ask("Usuario en "+p.Host, p.Login); err != nil {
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
	fmt.Println(green("✔ perfil " + p.Name + " guardado"))
	if p.Auth != authNone {
		fmt.Println("  Autentícalo con: gctx login " + p.Name)
	}
	return nil
}

func cmdList() error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	if len(c.Profiles) == 0 {
		fmt.Println("No hay perfiles → gctx add")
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
	fmt.Println(green(fmt.Sprintf("✔ %s usa %s <%s>", r.Name, p.Name, p.Email)))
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
	fmt.Println("✔ asignación del repositorio eliminada")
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
		return errors.New("la ruta contiene caracteres que Git interpreta como patrón")
	}
	if !remove {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("no es una carpeta: %s", dir)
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
		return fmt.Errorf("no hay regla para %s", dir)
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
		fmt.Println("✔ regla eliminada: " + dir)
	} else {
		fmt.Println(green("✔ " + dir + " → " + p.Name))
	}
	return nil
}

func cmdRemove(args []string) error {
	if len(args) != 1 {
		return errors.New("uso: gctx rm <perfil>")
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
			return fmt.Errorf("el perfil se usa en %s (gctx undir %s)", r.Dir, r.Dir)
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
	fmt.Println("✔ perfil eliminado")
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
			return errors.New("instala GitHub CLI: https://cli.github.com")
		}
		if exec.Command("gh", "auth", "token", "--hostname", p.Host, "--user", p.Login).Run() != nil {
			fmt.Printf("Inicia sesión como %s\n", p.Login)
			if err := interactive("gh", "auth", "login", "--hostname", p.Host); err != nil {
				return err
			}
		}
		if err := exec.Command("gh", "auth", "token", "--hostname", p.Host, "--user", p.Login).Run(); err != nil {
			return fmt.Errorf("gh no tiene sesión para %s en %s", p.Login, p.Host)
		}
		fmt.Println(green("✔ sesión disponible para " + p.Login))
	case authHTTPS:
		return loginHTTPS(p)
	default:
		fmt.Println("Este perfil no usa autenticación remota.")
	}
	return nil
}

func loginSSH(p *Profile) error {
	if p.SSHKey == "" {
		fmt.Println("Perfil sin llave propia: se usa tu configuración de SSH/agente.")
	} else {
		key := expandHome(p.SSHKey)
		if _, err := os.Stat(key); os.IsNotExist(err) {
			answer, err := ask("No existe "+key+". ¿Generar una llave ed25519? (s/n)", "n")
			if err != nil || !strings.EqualFold(answer, "s") {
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
			fmt.Printf("\nAñade esta llave pública a tu cuenta de %s:\n\n%s\n", p.Host, pub)
			if _, err := ask("Pulsa Enter cuando esté añadida", ""); err != nil {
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
	// Muchos servidores devuelven error aunque la autenticación funcione.
	_ = interactive("ssh", append(args, "git@"+host)...)
	fmt.Println("Comprueba en el mensaje anterior que la cuenta sea la correcta.")
	return nil
}

func loginHTTPS(p *Profile) error {
	helpers := globalHelpers()
	if len(helpers) == 0 {
		return errors.New("no hay gestor de credenciales configurado; instala Git Credential Manager: https://github.com/git-ecosystem/git-credential-manager")
	}
	for _, h := range helpers {
		if h == "store" || strings.HasPrefix(h, "store ") {
			fmt.Println(yellow("⚠ el helper 'store' guarda el token en texto plano"))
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
	// La salida contiene el secreto: solo se reenvía al gestor, nunca se imprime.
	secret, err := fill.Output()
	if err != nil {
		return errors.New("no se completó la autenticación")
	}
	approve := exec.Command("git", append(opts, "credential", "approve")...)
	approve.Stdin, approve.Stderr = strings.NewReader(string(secret)), os.Stderr
	if err := approve.Run(); err != nil {
		return err
	}
	fmt.Println(green("✔ credencial entregada a tu gestor; el servidor la validará en el próximo fetch/push"))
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
		return errors.New("uso: gctx br [rama] | gctx br -c rama")
	}
	out, err := git("for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return err
	}
	branches := strings.Fields(out)
	if len(branches) == 0 {
		return errors.New("todavía no hay ramas con commits")
	}
	current, _ := git("symbolic-ref", "--quiet", "--short", "HEAD")
	fmt.Println("Rama actual: " + cyan(current))
	i, err := choose("Cambiar a", branches)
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
			return errors.New("uso: gctx init zsh|bash|fish|powershell")
		}
		s, err := initScript(rest[0])
		fmt.Print(s)
		return err
	case "guard":
		if len(rest) == 0 {
			return errors.New("uso: gctx guard on|off")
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
			fmt.Println(green("✔ protección activada"))
		case "off":
			if err := guardOff(c); err != nil {
				return err
			}
			fmt.Println("✔ protección desactivada")
		default:
			return errors.New("uso: gctx guard on|off")
		}
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		return fmt.Errorf("comando desconocido: %s\n\n%s", cmd, usage)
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
