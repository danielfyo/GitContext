package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func color(code, s string) string {
	if os.Getenv("NO_COLOR") != "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func red(s string) string    { return color("31", s) }
func green(s string) string  { return color("32", s) }
func yellow(s string) string { return color("33", s) }
func cyan(s string) string   { return color("36", s) }

// printPrompt imprime la línea de contexto; fuera de un repositorio no imprime nada.
func printPrompt() {
	ctx, err := currentContext()
	if err != nil {
		return
	}
	who := ""
	switch {
	case ctx.Source == "":
		who = yellow(fmt.Sprintf("⚠ sin perfil (%s) → gctx use", ctx.Email))
	case len(ctx.Problems) > 0:
		name := "?"
		if ctx.Expected != nil {
			name = ctx.Expected.Name
		}
		who = red(fmt.Sprintf("✖ %s ≠ %s → gctx", ctx.Email, name))
	default:
		who = green("● " + ctx.Expected.Name + " <" + ctx.Email + ">")
	}
	fmt.Printf("%s  %s  %s\n", cyan(ctx.Repo.Name), "⎇ "+ctx.Repo.Branch, who)
}

func initScript(shell string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exe = filepath.ToSlash(exe)
	switch shell {
	case "zsh":
		return fmt.Sprintf("_gctx_precmd() { %s prompt }\nautoload -Uz add-zsh-hook\nadd-zsh-hook precmd _gctx_precmd\n", shellQuote(exe)), nil
	case "bash":
		return fmt.Sprintf(`_gctx_precmd() { local s=$?; %s prompt; return $s; }
case ";${PROMPT_COMMAND};" in
  *_gctx_precmd*) ;;
  *) PROMPT_COMMAND="_gctx_precmd${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;;
esac
`, shellQuote(exe)), nil
	case "fish":
		q := "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(exe) + "'"
		return fmt.Sprintf("function _gctx_precmd --on-event fish_prompt\n    %s prompt\nend\n", q), nil
	case "powershell", "pwsh":
		q := "'" + strings.ReplaceAll(exe, "'", "''") + "'"
		return fmt.Sprintf(`if (-not $global:GctxPrompt) {
  [Console]::OutputEncoding = [Text.Encoding]::UTF8
  $global:GctxPrompt = $function:prompt
  function global:prompt {
    $code = $global:LASTEXITCODE
    & %s prompt | Out-Host
    $global:LASTEXITCODE = $code
    & $global:GctxPrompt
  }
}
`, q), nil
	}
	return "", fmt.Errorf("shell no soportado: %q (zsh, bash, fish, powershell)", shell)
}
