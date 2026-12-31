# GitContext (`gctx`)

The right Git identity in every repository, always visible. It does not replace `git`.

## Installation

Requires Git 2.30+. Files for every release are on the
[releases page](https://github.com/danielfyo/GitContext/releases/latest).

### Windows

| Method | How |
|---|---|
| Setup wizard | `gctx_windows_<amd64\|arm64>_setup.exe` |
| MSI | `gctx_windows_<amd64\|arm64>.msi` |
| PowerShell | `irm https://raw.githubusercontent.com/danielfyo/GitContext/main/scripts/install.ps1 \| iex` |
| Scoop | `scoop bucket add gctx https://github.com/danielfyo/GitContext` then `scoop install gctx` |
| WinGet ¹ | `winget install danielfyo.gctx` |
| Chocolatey ¹ | `choco install gctx` |
| Portable | `gctx_windows_<arch>.zip` |

### macOS

| Method | How |
|---|---|
| Homebrew | `brew tap danielfyo/gctx https://github.com/danielfyo/GitContext` then `brew install --cask gctx` |
| Package | `gctx_darwin_universal.pkg` |
| Script | `curl -fsSL https://raw.githubusercontent.com/danielfyo/GitContext/main/scripts/install.sh \| sh` |
| Portable | `gctx_darwin_<amd64\|arm64>.tar.gz` |

### Linux

| Method | How |
|---|---|
| Debian / Ubuntu | `sudo apt install ./gctx_linux_amd64.deb` |
| Fedora / RHEL | `sudo dnf install ./gctx_linux_amd64.rpm` |
| Alpine | `sudo apk add --allow-untrusted ./gctx_linux_amd64.apk` |
| Arch | `sudo pacman -U ./gctx_linux_amd64.pkg.tar.zst`, or `yay -S gctx-bin` ¹ |
| Script | `curl -fsSL https://raw.githubusercontent.com/danielfyo/GitContext/main/scripts/install.sh \| sh` |
| Portable | `gctx_linux_<amd64\|arm64\|386\|armv6>.tar.gz` |

### From source

Requires Go 1.22+.

```bash
go install github.com/danielfyo/GitContext/cmd/gctx@latest
```

¹ Available once the package is accepted by that registry.

The Windows and macOS installers are not code-signed yet, so the system warns before running them.

## Shell integration

Show the context before every prompt by adding one line to your shell:

| Shell | File | Line |
|---|---|---|
| Zsh | `~/.zshrc` | `eval "$(gctx init zsh)"` |
| Bash | `~/.bashrc` | `eval "$(gctx init bash)"` |
| Fish | `~/.config/fish/config.fish` | `gctx init fish \| source` |
| PowerShell | `$PROFILE` | `gctx init powershell \| Out-String \| Invoke-Expression` |

## Quick start

```bash
gctx add consultant              # wizard
gctx add client
gctx dir consultant ~/work       # folder rule
gctx dir client ~/work/client    # the most specific one wins
gctx use consultant              # exception in the current repo
gctx login client                # authenticate and test
gctx guard on                    # block crossed identities
gctx                             # status
```

Priority: `gctx use` in the repo → most specific folder → no profile (your current
configuration is used and a warning is shown).

| Command | Action |
|---|---|
| `gctx` | repo, branch, identity, profile and remotes |
| `gctx add [profile]` | create or edit (`--name --email --auth --host --login --key --sign-key --sign-format`) |
| `gctx ls` / `gctx rm <profile>` | list / delete |
| `gctx use [profile]` / `gctx unuse` | assign or remove in this repo |
| `gctx dir <profile> [path]` / `gctx undir [path]` | folder rules |
| `gctx br [branch]` / `gctx br -c branch` | show, switch or create branches |
| `gctx login [profile]` | remote authentication |
| `gctx guard on\|off` | commit and push protection |

## Authentication

| `--auth` | How it works |
|---|---|
| `ssh` | one key per profile (`login` can generate it). Without `--key`, uses your agent/`~/.ssh/config` |
| `https` | your credential manager. With [Git Credential Manager](https://github.com/git-ecosystem/git-credential-manager): browser (OAuth), device code or token |
| `gh` | the given GitHub CLI account |
| `none` | commit identity only |

`gctx` does not store passwords or tokens.

## How it works

- Folder rules use Git's `includeIf`, so they also apply to IDEs and other tools.
- `gctx use` writes to `.git/config`; `unuse` removes only what it added.
- `guard` sets a global `core.hooksPath` and forwards to the repo's existing hooks (or to your
  previous `hooksPath`). Skip it once with `GCTX_SKIP=1 git commit ...`.

## Limitations

- A repo with its own `core.hooksPath` (e.g. Husky) bypasses the guard.
- The guard covers commit, merge and push; not local `rebase` or `cherry-pick` (their push is covered).
- With `ssh`, the server decides the actual account based on the key; check it with `gctx login`.
- If you move the executable, run `gctx guard on` again.

## Contributing

Code, comments, commit messages and pull requests are written in English.
Commits follow [Conventional Commits](https://www.conventionalcommits.org/).

## Releasing

Push a `v*` tag to build and publish a release. Homebrew and Scoop are updated automatically.
WinGet submission requires a fork of `microsoft/winget-pkgs` at `danielfyo/winget-pkgs`
and a `WINGET_TOKEN` Actions repository secret: use a classic personal access token with
`public_repo` scope from an account that can push to the fork and submit pull requests.
Do not share the token in issues or chat. The release checks access to the fork before
publishing, then GoReleaser opens a WinGet pull request; Microsoft must approve it before
the package appears in the catalog.

Chocolatey and AUR are published only when their repository secret exists:

| Registry | Secret | Also needed |
|---|---|---|
| Chocolatey | `CHOCOLATEY_API_KEY` | a chocolatey.org account; packages are moderated |
| AUR | `AUR_KEY` (SSH private key) | an AUR account with the public key |

## License

[MIT](LICENSE)
