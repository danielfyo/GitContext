package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func git(args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	s := strings.TrimRight(out.String(), "\r\n")
	if err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return s, fmt.Errorf("git %s: %s: %w", args[0], msg, err)
		}
		return s, fmt.Errorf("git %s: %w", args[0], err)
	}
	return s, nil
}

// gitGet devuelve "" si la clave no existe.
func gitGet(args ...string) string {
	s, err := git(append([]string{"config"}, args...)...)
	if err != nil {
		return ""
	}
	return s
}

func exitCode(err error) int {
	var e *exec.ExitError
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return -1
}

func interactive(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

type Repo struct {
	Root   string
	GitDir string
	Name   string
	Branch string
}

func currentRepo() (*Repo, error) {
	out, err := git("rev-parse", "--absolute-git-dir", "--show-toplevel")
	if err != nil {
		return nil, errors.New("esta carpeta no es un repositorio Git")
	}
	lines := strings.Split(out, "\n")
	if len(lines) < 2 {
		return nil, errors.New("esta carpeta no tiene árbol de trabajo")
	}
	r := &Repo{GitDir: lines[0], Root: lines[1]}
	r.Name = r.Root[strings.LastIndex(r.Root, "/")+1:]
	if r.Branch, err = git("symbolic-ref", "--quiet", "--short", "HEAD"); err != nil {
		hash, _ := git("rev-parse", "--short", "HEAD")
		r.Branch = "HEAD suelto " + hash
	}
	return r, nil
}
