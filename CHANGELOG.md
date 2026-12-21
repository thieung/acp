# Changelog

## Unreleased

- `acp bots` supports Orca bots whose `bot.json` says `"agent": "antigravity"`. They no longer
  need a `skip` entry and hand-made links: `acp bots sync` puts the selected `ak-*` skills, from the
  AgentKit `codex` install (AgentKit has no Antigravity target), straight into the home's
  `.agents/skills/`, the folder Antigravity loads, with the same real folders and
  `.acp-bot-skill.json` markers as `<home>/skills/` for Claude Code and Codex bots. `acp bots`,
  `acp bots add`, `acp bots remove`, `--dry-run`, `--json`, `acp doctor` and `acp scan` treat them
  like the others, and Orca's own entries in `.agents/skills` stay. `acp bots --json` gives each home's
  `skills_folder`. A home with another agent is still reported and left alone.
- `acp bots` owns only what its `.acp-bot-skill.json` marker records. At the top of a home's skills
  folder that is the real folders with a valid marker; a symlink is never acp's, wherever it
  points, so acp no longer adopts or removes links into the bot source (older acp releases never
  made such links; they came from a manual workaround). A wanted skill held by a link is reported
  as blocked with the way out (`rm <link>`, then `acp bots sync`); an unwanted `ak-*` link into the
  bot source is kept and noted (`i` in the `acp bots` table, `kept` in each home of `--json`)
  without making the home unhealthy, also while the source has no skills for the home. A marker
  needs a SHA-256 of `SKILL.md`. Inside an acp folder, acp owns `SKILL.md` while it is a regular
  file whose hash matches the marker, and a link only when its raw target string is exactly
  `<marker source>/<entry name>`; anything else there (for example a `SKILL.md` linked into the
  source, or a `references` link through an alias under `runtime/bot-skills`, or one that reaches
  the source through a linked folder and `..`) is reported and kept by `bots sync` and
  `bots remove`.
- `acp bots sync` leaves every home untouched when the source did not refresh in that run
  (including a missing pin or an unreadable lock); each such home row then has a problem and is not
  ok. When the source has no skills for the home's runtime, it keeps every skill the selection
  still wants until a usable source exists.
- `acp bots sync` removes one of acp's skill folders only when `bot-homes.json` drops the name
  (excluded, or no longer listed under `skills`), never because the source install lacks it
  ([#28](https://github.com/thieung/acp/issues/28)). A selected skill the source does not have (an
  incomplete or stale install, an index pointing at an old location, another version under
  `--offline`) stays byte for byte and is reported: the home is not ok, `--json` lists it under a
  new `unsourced` key, and the sync prints `! <bot>: <skill> is selected but the <kit> source
  install for <target> does not have it; kept (drop it from skills or add it to exclude to remove
  it)` and exits 1, also when the source has no skills at all for the home's runtime. `acp bots`,
  `--dry-run` and `acp doctor` report it the same way; `acp scan` and the MCP `acp_scan` no
  longer plan to remove it and report it with a new `bot_skill_unsourced` finding (the home, the
  kept skill and how to drop it; no fix command). Behaviour
  change from v0.2.0-beta.3: with `skills: "all"`, a skill the kit dropped stays until it is
  added to `exclude`, where it used to be removed at the next sync.
- `acp bots add` and `acp bots remove` refuse `--apply` together with `--dry-run` (exit 2) before
  writing anything; `--dry-run` belongs to `acp bots sync`.
- `acp bots` follow-ups ([#26](https://github.com/thieung/acp/issues/26)):
  - A marker's `SKILL.md` digest must be 64 lower-case hex digits, as acp writes it; a folder
    whose marker has any other spelling (upper case included) is not acp's.
  - The kept note compares a link's target with the bot source after resolving both, so a link
    written through an alias of the control plane (`/tmp` for `/private/tmp`, a linked
    `ACP_ROOT`), even a dangling one, is listed. `acp bots sync` now prints one `i` line per kept
    link; the exit code and health do not change.
  - `acp bots remove --apply` writes `bot-homes.json` first, then cleans each home that left it. A
    home it cannot clean is reported, the other homes are still cleaned and the exit code is 1;
    `acp bots remove <home> --apply` (or `--discover <dir> --apply`) finishes a home that is
    already out of the registration. It also takes an emptied `.agents` out of an antigravity home.
  - acp lists its marker folders in the other runtime's skills folder of a home whose agent
    changed (`skills/` or `.agents/skills/`) under a new `leftover` key (`.agents/skills/ak-cook`),
    with an `i` line in the `acp bots` table and the `acp bots sync` output. It does not remove
    them, and they do not change the exit code or health.
  - The kept note follows a link's raw target as the system does, so a target that goes through
    a link and then `..` out of the bot source is not listed.
- `acp link` and `acp sync` link a worktree's runtime entry points (`.claude/settings.json`,
  `.claude/settings.local.json`, `.codex/config.toml`, `.codex/hooks.json`) last, after every
  hook, script, agent, skill and `.agentkit` file. A Claude Code or Codex session already starting
  in a new worktree picks up `settings.json` as soon as it appears; before, it could run a
  SessionStart hook that was not linked yet ("Cannot find module .../session-init.cjs"). A run that
  stops part way (the hook's timeout) now leaves no entry point behind. Replacing a stale link
  makes the new link under a temporary name and renames it over the old one, so the path never
  goes missing.
- `acp sync` acts on the manifest's `plugins`. In the main checkout it runs
  `claude plugin install <name> --scope project` when the plugin is not installed for that
  checkout, `claude plugin enable <name> --scope project` when it is installed but disabled, and
  nothing when it is enabled; `--dry-run` only reports. Each plugin's `rules` are linked as
  `.claude/rules/<rule>.md` -> `<control plane>/rules/<rule>.md`, and a rule the manifest drops
  loses its link. Worktrees get the plugin through the mirrored `.claude/settings.json`, without a
  `claude` call. A missing `claude` (or `ACP_CLAUDE`), a marketplace not in
  `known_marketplaces.json`, or a failed `claude` call is an issue for that plugin; the rest of
  the sync goes on. `acp status` and `acp doctor` stop showing a project as healthy while a
  declared plugin is missing, disabled, off its version pin, still enabled at user scope, or its
  rules are unlinked; `acp status --json` lists each project's `plugins`. `claude` calls are bounded
  by `ACP_CLAUDE_TIMEOUT` (default 5m).
- Bot homes get AgentKit skills without the rest of AgentKit. `bot-homes.json` in the control
  plane registers homes that are not git repos, such as Orca's `~/.orca/bots/<bot>/`
  (`acp bots add --discover ~/.orca/bots --apply`; a folder counts when it has a `bot.json`, whose
  `agent` picks Claude Code or Codex). acp installs the kit once with `ak kit init` into
  `runtime/bot-skills/<kit>-<channel>/` at the channel's pin and puts the selected `ak-*` skills
  into each home's `skills/`: a real folder per skill with a copy of `SKILL.md` (Orca links only
  real folders, and Codex skips a symlinked `SKILL.md`), the skill's other files linked into the
  source, and a `.acp-bot-skill.json` marker. Hooks, rules, agents and settings stay in the source
  folder. `acp bots sync` refreshes copies, removes skills the selection dropped and reports
  anything acp did not make instead of touching it; `acp sync --all` and `acp upgrade` include it,
  and `acp status`, `acp doctor`, `acp scan` (`bot_source_outdated`, `bot_links_drift`,
  `bot_link_blocked`, `bot_home_invalid`) and the dashboard report bot homes.
- English is the default for `acp scan`, `acp explain`, the explanations `acp mcp` returns and
  the `acp web` dashboard, which were Vietnamese only. `ACP_LANG=vi`, or `LC_ALL`, `LC_MESSAGES`
  or `LANG` starting with `vi` when `ACP_LANG` is unset, keeps them Vietnamese (`ACP_LANG=en`
  forces English). The catalog is `internal/scan/catalog_en.json` next to `catalog_vi.json`, and a
  test keeps their codes and `{params}` in step. `--json` keys, finding codes, severities and fix
  commands do not change. `acp.app` passes `ACP_LANG` from the login shell to the dashboard.
- Skill presets for AgentKit skills. `acp skills set <id> --preset minimal,pr` installs short,
  combinable lists instead of a whole kit: `minimal` (brainstorm, plan, cook, test, git, fix,
  debug, scout, vault) and `continuity` (journal, handoff, watzup, sumup) for any kit; `pr`,
  `frontend`, `backend` and `pipeline` for engineer; `marketing` for marketing. `all` brings
  the primary kit back. Each preset goes to its kit, an added kit included, and acp refuses a
  preset for a kit the project does not use. `--add` and `--remove` in the same call edit the
  list. `project-defaults.json` takes `agentkit.skills` (presets or a list of skill names), so
  `acp new` can start projects with a short list; its dry run names the skills.
- `scripts/build-release.sh` and `scripts/build-desktop.sh` run on their own with a version
  manager's `GOROOT` while another go is first on `PATH`: like `scripts/verify.sh`, they switch to
  the go that owns `GOROOT` instead of failing with "compile: version X does not match go tool
  version Y". The three share `scripts/lib/use-goroot-go.sh`.
- acp is MIT licensed (`LICENSE`, also in each release archive). The install docs no longer assume
  a private repository: README, `install.sh` and `site/index.html` lead with
  `curl -fsSL https://raw.githubusercontent.com/thieung/acp/main/install.sh | sh` (the newest
  release), keep `gh release download` as an option and stop naming `v0.2.0-beta.1`. README gains
  Prerequisites, a Quickstart, a Linux/VPS note (headless `ak login --license-key`, an SSH tunnel
  for `acp web`), Uninstall and License sections.
- `acp link` and `acp sync` report errors they used to drop. When the link ledger cannot record
  a link, the run stops with an issue instead of making a link a later unlink would not find.
  When `ak` fails and putting back a link it needed moved fails too, the run names that link.
  When linking over a real folder fails and its copy cannot be moved back, the run says where the
  copy is. The dashboard's hooks panel answers 502 instead of an empty list when the envelope
  does not decode.
- Development: `scripts/verify.sh` runs `shellcheck` and `golangci-lint` 2 (`.golangci.yml`)
  first, each skipped with a note when it is missing. The `internal/commands` tests run in
  parallel (`testkit.NewParallel`), about 30 s instead of 95 s. Reading an undeclared flag in a
  command handler panics, and a test checks every handler's flag names from the source.
  `AGENTS.md` (also `CLAUDE.md`) gives coding agents the commands and the rules no check enforces.

## 0.2.0-beta.1 — 2026-11-04

- `acp scan`, `acp explain` and the MCP tools `acp_scan`/`acp_explain` understand the manifest
  key `plugins` (Claude Code plugins pinned per project). New codes `plugin_not_installed`,
  `plugin_not_enabled`, `plugin_version_drift`, `plugin_user_scope_enabled` and
  `plugin_runtime_unsupported` match the Python acp's `status` and `sync --dry-run`; each names
  the `claude plugin ...` command to run. Scan only reads `installed_plugins.json` and the two
  `settings.json` files.
- A project can use several AgentKit kits. `acp kit add <id> --kit NAME` adds a kit to
  `agentkit.extra_kits` next to the primary kit, sharing its channel and targets, and
  `acp kit remove <id> --kit NAME` uninstalls it. `acp sync` installs the primary kit first on
  each target and, on Codex, refreshes it again after another kit ran so its shared agents win
  ([bestagentkits/agentkit#2980](https://github.com/bestagentkits/agentkit/issues/2980)); after
  an uninstall it refreshes the primary kit, which writes back the shared files the uninstall
  deleted ([bestagentkits/agentkit#2981](https://github.com/bestagentkits/agentkit/issues/2981)).
  `acp status`, `acp skills list|set`, `acp scan`, `acp upgrade` and the dashboard cover every
  kit; status and skills list put added kits under `agentkit.extra_kits`.
- acp now notices AgentKit files that went missing while the installed version still matches,
  for example after uninstalling a sibling kit that shared them
  ([bestagentkits/agentkit#2981](https://github.com/bestagentkits/agentkit/issues/2981)). It
  reads the files each target's install recorded in
  `.agentkit/adapters/<target>/<kit>/.agentkit/native-skill-paths.json` and judges only the ones
  inside the checkout:
  - `acp scan` reports the new code `kit_files_missing`, with `acp sync` as the fix.
  - `acp status` adds `files_missing` to each target and marks the target not ok, so
    `acp doctor` exits 1.
  - `acp sync` runs `ak kit refresh` at the same version, which writes the files back.
- `acp link` (and so `acp sync` and the worktree hook) removes links an older acp made in
  worktrees to the main checkout's per-checkout state, such as `.claude/agent-memory`, hook logs
  and runtime files. acp stopped mirroring these, but left the old links, so `git status` kept
  listing them and the `untracked_acp_links` fix that `acp scan` offered changed nothing. Only a
  link to the same path in the main checkout is removed; the data stays in the main checkout.
- `acp init` no longer records the control plane when `ACP_ROOT` is set. The variable already
  wins over the record, and a one-shell override such as a throwaway control plane moved the
  root that other shells, the app and the hooks use. `acp init --root <dir>` without `ACP_ROOT`
  records it.
- New `acp new <path>`: create a folder (or git init an existing one, or take an existing repo),
  add it to the fleet, install AgentKit for `--runtimes` (default `claude`) and link personal
  skills from `project-defaults.json` plus `--skills`. When acp ran `git init`, the paths it and
  AgentKit created go into a marked `.git/info/exclude` block; `acp remove --yes` removes it. A
  failed run finishes by re-running `acp new`. The dashboard has a "Tạo dự án mới" form.
- New macOS app, `acp.app`: a Swift + WKWebView shell around the bundled acp. It shows the `acp
  web` dashboard, gives acp a clean, allow-listed environment and offers to move itself to
  Applications. Sparkle updates it once a feed and key are configured.
  `scripts/build-desktop.sh` builds a universal app and DMG, and `scripts/tests/desktop-smoke.sh`
  launches it. A release attaches the DMG only when it is signed and notarized.
- The GitHub CI workflows (`ci.yml`, `desktop.yml`) are gone. `scripts/verify.sh` runs the same
  checks on your machine (macOS, Linux in Docker, the macOS app), and `.githooks/pre-push` runs it
  on each pushed commit once `git config core.hooksPath .githooks` is set.
- `acp setup login --api-key-stdin` signs in to AgentKit with an API key read from stdin. The
  key reaches `ak` on stdin only, never argv, the environment, logs or output. The dashboard has
  a sign-in form for it.
- `acp setup link-cli` points `~/.local/bin/acp` at the running binary. It replaces only another
  acp, backing up a curl-installed one first. `acp setup install-clt` opens Apple's installer
  for the Command Line Tools, and `acp setup` reports both.
- `acp connect` registers `acp mcp` with Claude Code and Codex through their own CLIs.
- `acp web --exit-with-parent` stops when stdin closes. acp refuses to wire hooks, links or MCP
  to a binary on a path that vanishes (temp builds, disk images, App Translocation).
  `install.sh` leaves a link to `acp.app`'s binary alone.
- acp is now a single Go binary for macOS and Linux (arm64, amd64), replacing the Python
  package. It installs from GitHub Releases through `install.sh`, which checks sha256.
- New `acp scan` and `acp explain`: a read-only health check with stable finding codes,
  severities and plain-language explanations.
- `acp web` is a dashboard where every change applies only from a fresh preview. `acp mcp`
  has read-only tools (scan, status, explain, fix preview); agents cannot apply changes.
- Links: acp never removes or replaces a git-tracked path. Each checkout keeps a ledger of
  the links acp made, and each worktree its own exclude file. `acp unlink` removes everything
  acp made.
- Dropped: the automatic fix agent, the `acp fix` commands and the MCP tools that wrote
  changes.
- The guide in `site/` describes the Go binary: install from a release, `acp scan` and
  `acp explain`, the preview-first dashboard and the read-only MCP tools.
- The guide is redesigned around a track-plan diagram of a fleet sync, set in Barlow and
  Barlow Condensed (self-hosted, with Vietnamese subsets), with an output pane under every step.

## 0.1.0 — 2026-10-26

- First release as a package, extracted from `scripts/acp` of the agent-control-plane repo.
- `acp init DIR` creates a control plane from the bundled template and records it as the
  default root; acp finds its root from `$ACP_ROOT`, the folder you are in, or that record.
- `acp mcp` serves the fleet commands as MCP tools over stdio (`mcp` SDK 2.x, answering both
  2025 and 2026 protocol clients). Changing tools preview until `apply` is set, and syncs
  started from MCP never open a fix session.
- `acp web` serves the bilingual guide at `/guide/`; the web UI links to it.
- The worktree session hook now runs `python -m acp link --hook` with `ACP_ROOT`, so it works
  from an installed package; hooks written by `scripts/acp` are still recognised.
