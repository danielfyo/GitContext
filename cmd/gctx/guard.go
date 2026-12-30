package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Con core.hooksPath global Git ignora .git/hooks, así que se reenvían todos.
// Se omiten push-to-checkout y proc-receive porque su mera existencia cambia el comportamiento.
var hookNames = []string{
	"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit",
	"prepare-commit-msg", "commit-msg", "post-commit", "pre-rebase", "post-checkout",
	"post-merge", "pre-push", "pre-receive", "update", "post-receive", "post-update",
	"reference-transaction", "pre-auto-gc", "post-rewrite", "sendemail-validate",
	"post-index-change",
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func hookScript(name, exe, previous string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n# Generado por gctx. No editar.\n")
	if name == "pre-commit" || name == "pre-merge-commit" || name == "pre-push" {
		args := "guard commit"
		if name == "pre-push" {
			args = `guard push "$2"`
		}
		q := shellQuote(exe)
		fmt.Fprintf(&b, "if [ -x %s ]; then\n\t%s %s </dev/null || exit 1\nelse\n\techo 'gctx no encontrado: ejecuta \"gctx guard on\" de nuevo' >&2\nfi\n", q, q, args)
	}
	if previous != "" {
		fmt.Fprintf(&b, "hook=%s/%s\n", shellQuote(previous), name)
	} else {
		fmt.Fprintf(&b, "hook=\"$(git rev-parse --git-common-dir)/hooks/%s\"\n", name)
	}
	b.WriteString("if [ -x \"$hook\" ]; then\n\texec \"$hook\" \"$@\"\nfi\n")
	return b.String()
}

func hooksDir() (string, error) {
	d, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Join(d, "hooks")), nil
}

func guardOn(c *Config) error {
	dir, err := hooksDir()
	if err != nil {
		return err
	}
	current := gitGet("--global", "--type=path", "core.hooksPath")
	if current != "" && filepath.ToSlash(current) != dir {
		c.PreviousHooks = filepath.ToSlash(current)
		if err := c.save(); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, name := range hookNames {
		script := hookScript(name, filepath.ToSlash(exe), c.PreviousHooks)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			return err
		}
	}
	_, err = git("config", "--global", "core.hooksPath", dir)
	return err
}

func guardActive() bool {
	dir, err := hooksDir()
	return err == nil && filepath.ToSlash(gitGet("--type=path", "core.hooksPath")) == dir
}

func guardOff(c *Config) error {
	dir, err := hooksDir()
	if err != nil {
		return err
	}
	if filepath.ToSlash(gitGet("--global", "--type=path", "core.hooksPath")) != dir {
		return nil
	}
	if c.PreviousHooks != "" {
		_, err = git("config", "--global", "core.hooksPath", c.PreviousHooks)
	} else {
		_, err = git("config", "--global", "--unset", "core.hooksPath")
	}
	if err != nil {
		return err
	}
	c.PreviousHooks = ""
	return c.save()
}

var errBlocked = errors.New("operación bloqueada")

func runGuard(action, url string) error {
	if os.Getenv("GCTX_SKIP") == "1" {
		return nil
	}
	ctx, err := currentContext()
	if err != nil {
		// Repositorios sin árbol de trabajo: no hay contexto que comprobar.
		if _, repoErr := currentRepo(); repoErr != nil {
			return nil
		}
		return err
	}
	if ctx.Source == "" {
		fmt.Fprintf(os.Stderr, "%s este repositorio no tiene perfil; se usará %s <%s>\n  Configúralo con: gctx use\n",
			yellow("gctx ⚠"), ctx.Name, ctx.Email)
		return nil
	}
	problems := ctx.Problems
	if action == "push" && ctx.Expected != nil {
		if p := remoteProblem(ctx.Expected, url); p != "" {
			problems = append(problems, p)
		}
	}
	if len(problems) == 0 {
		return nil
	}
	fmt.Fprintf(os.Stderr, "%s %s bloqueado en %s\n", red("gctx ✖"), action, ctx.Repo.Name)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "  - "+p)
	}
	hint := "gctx use"
	if ctx.Expected != nil {
		hint = "gctx use " + ctx.Expected.Name
	}
	fmt.Fprintf(os.Stderr, "  Corregir:  %s\n  Saltar:    GCTX_SKIP=1 git %s ...\n", hint, action)
	return errBlocked
}
