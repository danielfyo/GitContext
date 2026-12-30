# GitContext (`gctx`)

La identidad de Git correcta en cada repositorio, siempre a la vista. No reemplaza a `git`.

## Instalación

Requiere Git 2.30+ y Go 1.22+.

```bash
git clone https://github.com/danielfyo/GitContext && cd GitContext
go install ./cmd/gctx      # instala en $(go env GOPATH)/bin, que debe estar en el PATH
```

Muestra el contexto antes de cada prompt añadiendo una línea a tu shell:

| Shell | Fichero | Línea |
|---|---|---|
| Zsh | `~/.zshrc` | `eval "$(gctx init zsh)"` |
| Bash | `~/.bashrc` | `eval "$(gctx init bash)"` |
| Fish | `~/.config/fish/config.fish` | `gctx init fish \| source` |
| PowerShell | `$PROFILE` | `gctx init powershell \| Out-String \| Invoke-Expression` |

## Inicio rápido

```bash
gctx add consultor                  # asistente
gctx add cliente
gctx dir consultor ~/trabajo        # regla por carpeta
gctx dir cliente ~/trabajo/cliente  # la más específica gana
gctx use consultor                  # excepción en el repo actual
gctx login cliente                  # autenticar y probar
gctx guard on                       # bloquear identidades cruzadas
gctx                                # estado
```

Prioridad: `gctx use` en el repo → carpeta más específica → sin perfil (se usa tu
configuración actual y se muestra una alerta).

| Comando | Acción |
|---|---|
| `gctx` | repo, rama, identidad, perfil y remotos |
| `gctx add [perfil]` | crear o editar (`--name --email --auth --host --login --key --sign-key --sign-format`) |
| `gctx ls` / `gctx rm <perfil>` | listar / borrar |
| `gctx use [perfil]` / `gctx unuse` | asignar o quitar en este repo |
| `gctx dir <perfil> [ruta]` / `gctx undir [ruta]` | reglas por carpeta |
| `gctx br [rama]` / `gctx br -c rama` | ver, cambiar o crear ramas |
| `gctx login [perfil]` | autenticación remota |
| `gctx guard on\|off` | protección de commit y push |

## Autenticación

| `--auth` | Cómo funciona |
|---|---|
| `ssh` | una llave por perfil (`login` puede generarla). Sin `--key`, usa tu agente/`~/.ssh/config` |
| `https` | tu gestor de credenciales. Con [Git Credential Manager](https://github.com/git-ecosystem/git-credential-manager): navegador (OAuth), código de dispositivo o token |
| `gh` | la cuenta indicada de GitHub CLI |
| `none` | solo identidad de commits |

`gctx` no guarda contraseñas ni tokens.

## Cómo funciona

- Las carpetas usan `includeIf` de Git, así que también afectan a IDEs y otras herramientas.
- `gctx use` escribe en `.git/config`; `unuse` retira solo lo que añadió.
- `guard` activa `core.hooksPath` global y reenvía a los hooks existentes del repo (o a tu
  `hooksPath` anterior). Saltar una vez: `GCTX_SKIP=1 git commit ...`.

## Límites

- Un repo con `core.hooksPath` propio (p. ej. Husky) no pasa por la protección.
- La protección cubre commit, merge y push; no `rebase` ni `cherry-pick` locales (sí su push).
- Con `ssh`, la cuenta real la decide el servidor según la llave; compruébala con `gctx login`.
- Si mueves el ejecutable, ejecuta de nuevo `gctx guard on`.
