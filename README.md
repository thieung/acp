# acp

One control plane for the skills, agents and hooks that Claude Code and Codex get in each of
your projects. acp installs AgentKit at the version you pinned, links your own skills, and
reaches into every git worktree.

acp is a single Go binary for macOS and Linux (arm64, amd64). It has three faces: the
terminal, a local web dashboard, and a read-only MCP server for agents.

## Prerequisites

- macOS or Linux, arm64 or amd64.
- `git`. On macOS without it, `acp setup install-clt --apply` opens Apple's installer for the
  Command Line Tools.
- [Claude Code](https://docs.claude.com/en/docs/claude-code) and/or Codex, the agents acp sets
  up projects for.
- For the AgentKit layer: the AgentKit `ak` CLI and an AgentKit account or licence.
  `acp setup install-ak --apply` runs AgentKit's official installer, and `acp setup` shows
  whether `ak` is installed and signed in. Without AgentKit, add repos with
  `acp add --no-agentkit`: acp still links your personal skills into every repo and worktree.

## Quickstart

```bash
curl -fsSL https://raw.githubusercontent.com/thieung/acp/main/install.sh | sh   # also runs acp init
acp init                         # create or adopt ~/agent-control-plane (safe to rerun)
acp setup install-ak --apply     # optional: AgentKit's ak CLI, then `acp setup login`
acp add ~/code/my-repo           # add a repo and sync it once (--no-agentkit without ak)
acp sync                         # inside the repo or any of its worktrees, later on
acp status                       # what each repo and worktree has, and what drifted
```

`acp scan` explains anything that looks off in plain language, and `acp web` opens the same
fleet in a local dashboard.

## Install

```bash
# newest release
curl -fsSL https://raw.githubusercontent.com/thieung/acp/main/install.sh | sh
# a specific release; tags are listed on https://github.com/thieung/acp/releases
curl -fsSL https://raw.githubusercontent.com/thieung/acp/main/install.sh | ACP_VERSION=<tag> sh
# or with the GitHub CLI
gh release download <tag> -R thieung/acp -p install.sh -O - | ACP_VERSION=<tag> sh
```

The installer:
1. Picks the archive for your machine from the release's `checksums.txt` and checks its sha256.
2. Puts `acp` in `~/.local/bin` (`ACP_INSTALL_DIR`).
3. Runs `acp init`.

Without `ACP_VERSION` it installs the newest release, prereleases included, whichever release the
script itself came from; only `ACP_VERSION=<tag>` installs a specific one. It downloads through `gh` when `gh` is installed and signed in, otherwise with curl.
It only replaces an earlier acp binary or a link to the old Python `scripts/acp`; anything else
at that path stops it. `ACP_NO_INIT=1` skips init. To update acp, run the installer again.

From source: `go build -o ~/.local/bin/acp ./cmd/acp` (Go 1.26).

### Linux and VPS

- Sign in to AgentKit without a browser or prompt: `ak login --license-key <key> --device-name
  <name>` (the device name defaults to the hostname), or pipe an API key to
  `acp setup login --api-key-stdin`.
- `acp web` listens on `127.0.0.1` only and does not accept other hosts. To use it from your
  laptop, forward the same port over SSH, then open the `sign in:` URL that acp prints:

  ```bash
  ssh -L 8780:127.0.0.1:8780 you@your-vps     # on your laptop
  acp web --no-open --print-url                # on the VPS, in that SSH session
  ```

## Use

```bash
acp                    # fleet table: AgentKit version, personal skills, worktrees
acp sync               # sync the project you are in (main checkout or worktree)
acp upgrade            # ak binary + newest kit pin of the channel + sync the fleet
acp add [path]         # add a repo to the fleet, then sync it
acp new <path>         # create (or git init) a project, add it, AgentKit for claude by default
acp remove <id> --yes  # drop a repo and remove the links acp made
acp doctor             # like status, exit 1 on drift
acp scan               # read-only health check in plain language
acp explain <code>     # what a scan finding means and how to fix it
acp web                # dashboard on 127.0.0.1:8780; every change is previewed first
acp mcp                # MCP server over stdio: scan, status, explain, fix preview
acp skills set <id> --add herdr --remove ak-shopify   # preview; add --apply to write
acp skills set <id> --preset minimal,pr --apply   # a short list of AgentKit skills (see below)
acp kit add <id> --apply
acp kit add <id> --kit marketing --apply      # a second kit next to the project's kit
acp kit remove <id> --kit marketing --apply   # uninstall it again
acp setup              # is ak installed and signed in, doctor, pins
acp setup install-ak --apply
acp setup login --api-key-stdin <key.txt   # sign in to AgentKit without a terminal prompt
acp setup link-cli     # preview pointing ~/.local/bin/acp at this binary; add --apply
acp setup install-clt  # macOS: open Apple's installer for the Command Line Tools (git); add --apply
acp connect            # preview registering acp mcp with Claude Code and Codex; add --apply
acp bots               # bot homes (Orca bots): AgentKit skills only, see below
acp describe --json    # every command's contract for agents (acp.describe/2)
acp describe --names-only   # one command name per line, e.g. for a script's command picker
acp describe --prefix 'skills ' --names-only   # only the names starting with the text typed so far, e.g. for shell completion
```

Every command takes `--json` and prints `{schema_version, kind, data}`, plus `error` when it
fails. `acp sync --dry-run` previews.

## New projects

`acp new <path>` makes a project in one step. A missing folder is created (its parent must exist),
an existing folder that is not a repo gets `git init`, and an existing repo is added like
`acp add`. acp then installs AgentKit for the runtimes you pick and links personal skills.

```bash
acp new ~/code/foo                              # AgentKit for Claude Code only
acp new ~/code/foo --runtimes claude,codex --skills html,html-plan
acp new ~/code/foo --dry-run                    # every step, nothing written
```

Defaults come from `project-defaults.json` in the control plane; flags win over it, and
`--skills` adds to its skills:

```json
{
  "schemaVersion": 1,
  "agentkit": {"kit": "engineer", "channel": "beta"},
  "runtimes": ["claude"],
  "skills": ["html"]
}
```

Without the file acp uses `engineer`, `beta`, `claude`, every skill of the kit and no personal
skills. `agentkit.skills` picks the kit's AgentKit skills for new projects: presets such as
`"minimal,pr"` (see [Skill presets](#skill-presets)) or a list of skill names. A typo or a wrong
type in the file is an error, and so is a preset made for another kit than the new project's.

- No commit is made. When acp ran `git init`, it lists the paths AgentKit and acp created in a
  marked block of `.git/info/exclude`, so a first `git add -A` does not commit them. Files that
  were already in the folder, and files you add later, stay visible. Skills added later with
  `acp skills set` are not added to the block. `acp remove <id> --yes` takes the block out.
- acp refuses `/`, your home folder, the control plane, agent homes, folders inside another
  repo, `.git` folders and bare repos, and creating or git-initing anything outside your home
  folder. It stops before writing anything when the channel has no kit pin (run `acp upgrade`)
  or `ak` is missing, unless you pass `--no-sync`.
- If AgentKit fails part way, or you passed `--no-sync`, acp keeps what it made and tells you
  to run `acp new <path>` again, which finishes the job with the settings and id the first run
  chose (flags that would change them are refused). Once a run finished, `acp new` on the same
  folder points you to `acp sync`.
- acp warns when the session-start hooks are missing (`acp hooks install`); worktrees you add
  later link themselves only with them.

The dashboard has the same flow under "New project".

## Skill presets

A full kit installs every skill it has, and each one's description sits in the agent's context.
Presets install short lists of AgentKit skills instead. They cover AgentKit skills only;
personal skills stay as the manifest's `skills` lists them. Combine presets with commas.

| Preset | Kit | AgentKit skills |
|---|---|---|
| `minimal` | any | `ak-brainstorm`, `ak-plan`, `ak-cook`, `ak-test`, `ak-git`, `ak-fix`, `ak-debug`, `ak-scout`, `ak-vault` |
| `continuity` | any | `ak-journal`, `ak-handoff`, `ak-watzup`, `ak-sumup` |
| `pr` | engineer | `ak-code-review`, `ak-review-pr`, `ak-ship` |
| `frontend` | engineer | `ak-frontend-design`, `ak-ui-styling`, `ak-web-testing`, `ak-agent-browser` |
| `backend` | engineer | `ak-backend-development`, `ak-databases`, `ak-security`, `ak-deploy` |
| `pipeline` | engineer | `ak-vibe`, `ak-worktree`, `ak-docs`, `ak-research` and the `pr` skills |
| `marketing` | marketing | `ak-copywriting`, `ak-content-marketing`, `ak-seo`, `ak-social`, `ak-campaign`, `ak-marketing-planning`, `ak-marketing-research` |
| `all` | | every skill of the primary kit (the default); not combined with others |

```bash
acp skills set <id> --preset minimal                        # preview the manifest diff and the sync
acp skills set <id> --preset minimal,pr --apply             # everyday coding through pull requests
acp skills set <id> --preset minimal,pr,frontend --apply    # plus UI work
acp skills set <id> --preset minimal,pipeline --apply       # issue to PR with ak-vibe
acp skills set <id> --preset minimal,continuity --add ak-docs --apply   # presets plus one skill
acp skills set <id> --add ak-tanstack --apply               # add one later; the list stays
acp skills set <id> --preset all --apply                    # back to the whole kit
```

- `any` presets hold only the core skills every kit ships, so they go to the primary kit. A kit's
  preset goes to that kit, primary or added with `acp kit add`; acp refuses it when the project
  does not use the kit.
- A kit a preset reaches gets the presets' list as its whole `skills`, and its `exclude` goes;
  `--add` and `--remove` in the same call then edit that list. Kits no preset reaches keep their
  selection, and `all` resets the primary kit only.
- `acp sync` reinstalls a kit with `ak kit init <kit> --fresh --skills <list>` when its list
  changes, and `acp upgrade` keeps the list. ak takes the names with the `ak-` prefix.
- The agents, rules and hooks of the kit are installed either way; a preset narrows the skills only.

## Several kits in one project

A project can use more than one AgentKit kit, for example engineer and marketing. The first kit
(`agentkit.kit`) is the primary kit; `acp kit add <id> --kit NAME` adds another to
`agentkit.extra_kits`. Every kit shares the project's channel and targets, has its own pin in
`agentkit-releases.lock.json` (`acp upgrade` pins every kit the fleet uses) and its own skill
selection:

```json
"agentkit": {"kit": "engineer", "channel": "beta", "targets": ["claude-code", "codex"], "skills": "all",
  "extra_kits": [{"kit": "marketing", "skills": "all", "exclude": ["mk-seo"]}]}
```

- `acp sync` installs the primary kit first on each target, so on Claude Code it owns the files
  the kits share (ak keeps the first owner). On Codex the last kit to write a shared agent wins
  ([bestagentkits/agentkit#2980](https://github.com/bestagentkits/agentkit/issues/2980)), so
  after another kit ran there acp refreshes the primary kit once more.
- `acp kit remove <id> --kit NAME` runs `ak kit uninstall`, which can delete files the primary
  kit shares ([bestagentkits/agentkit#2981](https://github.com/bestagentkits/agentkit/issues/2981)),
  then refreshes the primary kit on each target and syncs. acp does not remove the primary kit.
- `acp skills set` changes the kit whose catalog has the skill. `acp status`, `acp scan` and
  `acp skills list` report each kit; scan findings for an added kit name it in the subject.

## Bot homes

Some agents run in a home that is not a git repo, such as an Orca bot in `~/.orca/bots/<bot>/`.
`acp bots` gives them AgentKit skills only: no hooks, rules, agents or settings.

```bash
acp bots add --discover ~/.orca/bots          # preview bot-homes.json; add --apply to write and sync
acp bots add --discover ~/.orca/bots --preset minimal,pr --apply   # a short list of skills for every bot
acp bots                                      # source install and one row per home
acp bots sync --dry-run                       # what a sync would change
acp bots remove ~/.orca/bots/scout --apply    # leave one bot out and take acp's skills out of it
```

`bot-homes.json` in the control plane:

```json
{"schemaVersion": 1,
 "agentkit": {"kit": "engineer", "channel": "beta", "skills": "all", "exclude": []},
 "discover": ["~/.orca/bots"], "homes": [], "skip": []}
```

- A subfolder of a `discover` folder is a bot home when it has a `bot.json`; `homes` lists more,
  `skip` leaves discovered ones out. `bot.json`'s `agent` (`claude`, `codex` or `antigravity`)
  picks the skills of that AgentKit target; an `antigravity` bot gets the `codex` skills, since
  AgentKit has no Antigravity target and both load the same `.agents/skills` layout. A home with
  another agent is reported and left alone. `skills` takes `all`, presets or a list of skill names; `exclude` drops some.
- acp runs `ak kit init` once per target into `runtime/bot-skills/<kit>-<channel>/` at the
  channel's pin. `acp sync --all` and `acp upgrade` refresh it like a project, and `acp upgrade`
  keeps the kit in the pin even when no project uses it.
- Each selected skill becomes a real folder in the home's skills folder: a copy of `SKILL.md`, the
  skill's other files linked into the source, and a `.acp-bot-skill.json` marker. For `claude` and
  `codex` bots that folder is `<home>/skills/`: Orca links only real folders of a bot's skills into
  `.claude/skills` and `.agents/skills`, and Codex skips a skill whose `SKILL.md` is a symlink. For
  `antigravity` bots it is `<home>/.agents/skills/`, the folder Antigravity loads itself; skills
  Orca or you put there stay as they are. Other than that folder, acp never writes `.claude`,
  `.agents`, `AGENTS.md`, `CLAUDE.md` or `bot.json` in a home.
- A sync copies a `SKILL.md` the source changed and removes skills the selection dropped. Only
  `bot-homes.json` removes a skill: acp removes one of its skill folders when the name is excluded
  or no longer listed under `skills`, never because the source install lacks it (an incomplete or
  stale install, another version under `--offline`). A selected skill the source does not have
  stays as it is and is reported (`unsourced` in `--json`, the home is not ok, `acp bots sync`
  exits 1 and `acp scan` shows `bot_skill_unsourced`), also when the source has no skills at all
  for the home's runtime; drop it from `skills` or add it to `exclude` to remove it. With `skills: "all"`, a
  skill the kit dropped therefore stays until you exclude it. acp owns
  only what the marker records: at the top of the home's skills folder, the real folders with a
  valid `.acp-bot-skill.json` (with a SHA-256 of `SKILL.md`); inside one, `SKILL.md` while it is a
  regular file whose hash matches the marker, and a link only when its raw target string is exactly
  `<marker source>/<entry name>` (a path that reaches the same place another way is not). A symlink in the skills folder is
  never acp's, wherever it points: a wanted skill held by one is reported as blocked (`rm` the link,
  then `acp bots sync`), and an unwanted `ak-*` link into the bot source is kept and noted (`i` in
  the `acp bots` table and in the `acp bots sync` output, `kept` in `--json`) without making the
  home unhealthy. A
  folder without acp's marker, a `SKILL.md` changed by hand or anything else acp did not put in a
  skill folder is reported and left alone, by `bots sync` and `bots remove` alike.
- When the source did not refresh in a sync (a failed install, a missing pin or an unreadable
  lock), every home that gets skills from it is left as it is and its row has a problem. `acp
  status`, `acp doctor` and `acp scan` report bot homes too.
- A bot whose agent changed (for example `codex` to `antigravity`, or `antigravity` to `claude`)
  still has acp's skills in the skills folder of its previous runtime. acp keeps no record of the
  previous agent, so it looks in the other runtime's skills folder of the home (`skills/` or
  `.agents/skills/`) and lists acp's marker folders there as `leftover` (for example
  `.agents/skills/ak-cook`), with an `i` line in the `acp bots` table and in the `acp bots sync`
  output. It does not remove them: the bot may still read them, through Orca's links or while the
  new runtime's copy is blocked. A leftover does not change the exit code or health; once nothing
  uses one, remove it by hand (`rm -r <home>/skills/ak-cook`).
- `acp bots remove --apply` writes `bot-homes.json` first, then takes acp's skills out of each home
  that left it. A home it cannot clean (something acp did not make in one of its skill folders) is
  reported, the other homes are still cleaned and the exit code is 1; once the cause is gone,
  `acp bots remove <home> --apply` (or `--discover <dir> --apply`) cleans a home that is already
  out of the registration.
- Skills that call files under `.claude/hooks/` of the project they run in (`ak-github`,
  `ak-review-pr`, `ak-ship` read `.claude/hooks/lib/*.cjs`) do not find them in a bot home; they
  fall back or fail at that step.

## Where acp looks

`acp init` creates or adopts a control plane (`projects/`, the AgentKit lock, the machine
overlay, `runtime/`, `AGENTS.md`). It ships no personal skills.

init records the control plane it set up, so later commands find it without `ACP_ROOT`. With
`ACP_ROOT` set it records nothing: the variable already wins, and it is usually a one-shell
override, such as a throwaway control plane, that must not move the root other shells, the app
and the hooks use. Run `acp init --root <dir>` without `ACP_ROOT` to record one.

Without `--root`, init uses the first of these that applies, so rerunning the installer never moves the control plane:
1. `ACP_ROOT`.
2. The control plane it recorded last time.
3. `~/agent-control-plane`.

Other commands look in this order:
1. `ACP_ROOT`.
2. The git checkout you are in, if it is a control plane with `projects.local.json`.
3. The recorded root.
4. `~/agent-control-plane`.

## Links and worktrees

acp links skills into each checkout and worktree. It never removes or replaces a path that git tracks.

Each checkout keeps a ledger of the links acp made at `<git-dir>/acp-links.json`. Each worktree also gets its own exclude file at `<git-dir>/acp-exclude`, so its links stay out of `git status`. The exclude is wired up like this:
- The repo config has `[includeIf "gitdir:<that git dir>"] path = <git-dir>/acp-config`.
- `acp-config` sets `core.excludesFile` to `acp-exclude`.

This exclude applies to that worktree only:
- A worktree added from it inherits nothing.
- A worktree recreated under the same name does not reuse the old exclude.
- The main checkout gets no exclude.

The runtime entry points (`.claude/settings.json`, `.claude/settings.local.json`,
`.codex/config.toml`, `.codex/hooks.json`) are linked last, after every hook, script, agent and
skill they may run, so a session already starting in a new worktree never sees a config whose hooks
are missing. A stale link is replaced by renaming a new one over it.

`acp unlink` removes everything acp made. Every write holds a per-repo lock and has timeouts.

## Scan, web and MCP

`acp scan`, `acp explain`, the MCP explanations and the dashboard are in English. Set
`ACP_LANG=vi`, or run with a Vietnamese locale (`LANG`/`LC_ALL` starting with `vi`), for
Vietnamese; `ACP_LANG=en` forces English. Only the wording changes: `--json` keys, finding codes,
severities and fix commands stay the same in both languages.

`acp scan` writes nothing. It checks each project, each worktree and the shared pieces (hooks, MCP servers, global skills, ak), with 20 seconds for each part. Each finding has a stable code, a severity (`error`, `warn`, `decide`, `info`) and four plain-language parts: what happened, why it matters, what happens if you ignore it, and what to do. A finding that acp can fix also carries the preview command.

Plugins a manifest declares (`plugins: [{name: <plugin>@<marketplace>, runtime: claude, version, rules}]`)
are checked against what Claude Code records: `~/.claude/plugins/installed_plugins.json` and the
`enabledPlugins` of the main checkout's `.claude/settings.json` and of `~/.claude/settings.json`.
The codes are `plugin_not_installed`, `plugin_not_enabled`, `plugin_version_drift`,
`plugin_user_scope_enabled` and `plugin_runtime_unsupported`. Each carries the `claude plugin
install|enable|update|disable` command a person runs; scan never runs `claude` itself.

For example, `acp scan` reports `plugin_not_enabled` when a plugin the project declares is installed for its main checkout but not enabled there. To understand the finding before acting on it:

```bash
acp scan
acp explain plugin_not_enabled
```

`acp explain` prints what happened, why it matters, what happens if you ignore it and what to do.
Installing and enabling are separate project-scope steps: `claude plugin install --scope project`
records the plugin for this checkout in `installed_plugins.json`, while `claude plugin enable --scope project`
adds it to `enabledPlugins` in the checkout's `.claude/settings.json`, which is what lets Claude Code
load it. Both acp commands only inspect and explain the finding; neither enables the plugin.

`acp web` listens on loopback only. The URL carries a one-time code, which the server exchanges for a bearer token, and it refuses unknown Host and Origin headers. A change goes through these steps:
1. The server runs the preview and keeps a digest of its result.
2. You apply only while that digest still matches.
3. Right before applying, the server runs the preview again. If the result changed, it returns 409.

One change runs at a time.

`acp web --port 0 --no-open --print-url --exit-with-parent` is how an app runs the dashboard. It
picks a free port and prints the `sign in:` line without a terminal. It stops when its stdin
closes, after waiting for a running change.

`acp mcp` has four read-only tools: `acp_scan`, `acp_status`, `acp_explain`, `acp_fix_preview`. An agent cannot apply anything through MCP. A person runs the command or uses the dashboard.

```bash
acp connect --apply    # or by hand:
claude mcp add --scope user acp -- ~/.local/bin/acp mcp
codex mcp add acp -- ~/.local/bin/acp mcp
```

## Desktop app (macOS)

`acp.app` is for people who do not use a terminal. It bundles acp and shows the same dashboard
in a window. From there you can:
- Sign in to AgentKit with an API key. The key reaches `ak` on stdin only.
- Point `~/.local/bin/acp` at the bundled binary.
- Connect `acp mcp` to Claude Code and Codex.

Each change is previewed first. Sparkle keeps the app up to date once a release is signed.

Drag `acp.app` from the DMG to Applications. `install.sh` leaves a `~/.local/bin/acp` that points
into the app alone. To use the CLI on its own again, remove that link and reinstall.

Releases attach the DMG only when it is signed with a Developer ID and notarized. Building,
signing, the secrets the maintainer supplies and removing the app are covered in
[desktop/README.md](desktop/README.md).

## Uninstall

```bash
acp hooks uninstall              # if you installed the session-start hooks
acp status                       # lists the project ids
acp remove <id> --yes            # per project: drop it from the fleet and remove acp's links
acp unlink [path]                # any checkout or worktree that still has acp links
claude mcp remove --scope user acp; codex mcp remove acp   # if you ran acp connect --apply
rm ~/.local/bin/acp              # or the ACP_INSTALL_DIR you chose
rm -rf ~/agent-control-plane ~/.config/acp   # the control plane and its recorded location
```

acp never removes what AgentKit installed in a repo; use `ak` for that. If your control plane
is in git or somewhere other than `~/agent-control-plane`, keep or delete that folder as you
see fit. The desktop app is removed as described in [desktop/README.md](desktop/README.md).

## Develop

```bash
go vet ./... && go test -race ./...
sh scripts/build-release.sh v0.0.0-dev && sh scripts/tests/test-install.sh
cd desktop && swift test && cd ..                    # macOS app
sh scripts/build-desktop.sh v0.0.0-dev && sh scripts/tests/desktop-smoke.sh dist/desktop/acp.app v0.0.0-dev
```

There is no CI on GitHub. `sh scripts/verify.sh` runs every check on your machine, in a throwaway
copy so the checkout and `dist/` stay untouched:
1. `go vet`, `go test -race` and the installer tests on macOS.
2. The same in a `golang` container of the `go.mod` version, as a non-root user (needs Docker, for
   example OrbStack; `--skip-linux` leaves it out).
3. `swift test`, then builds the app (signed ad hoc) and runs its smoke test, which opens the app
   for a moment (`--skip-desktop` leaves it out).

`--rev REV` checks one commit instead of the working tree. To run it before every push:

```bash
git config core.hooksPath .githooks
```

The hook checks each pushed commit once. It skips the app when the push changes nothing the app
is built from, and passes `ACP_VERIFY_FLAGS` (for example `--skip-linux`) on to verify.sh.

Pushing a tag `v*` runs the release workflow on GitHub Actions:
1. It builds four archives (darwin/linux × arm64/amd64).
2. It writes `checksums.txt` and `install.sh`.
3. It creates the GitHub Release. A tag with a `-` in it is a prerelease.
4. When the signing and notary secrets exist, it builds, notarizes and smokes `acp.app`. Then it attaches the DMG and `desktop-checksums.txt`.

`site/index.html` is the bilingual guide (English and Vietnamese); open it in a browser.

## License

acp is released under the [MIT License](LICENSE).
