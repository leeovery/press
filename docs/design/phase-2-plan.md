# press phase 2: the build plan

This plan and the other records moved to `docs/design/` on 30 Nov, `DESIGN.md` becoming `docs/design/design.md`. Messages and file lists quoted below are as they were when written; press's messages now point at the user docs.

Phase 2 rebuilds press as a Go CLI as `leeovery/press`, public before its first release (slice P; Lee, 26 Nov): a new public repo takes that name, its history starting at F1's commit, and the old private repo is deleted (Lee, 28 Nov). The decisions are in `docs/design/design.md`, decisions 6 to 11, and this plan builds them. Decision 11 (Lee, 30 Nov) makes press building blocks, its process config: §9 builds it, and wins where §1 to §8 differ, each marked where it changes. Phase 1's names (`docs/design/phase-1.md`) are used exactly as they are:
- `APPLE_SIGNING_PASSWORD`;
- the signing keychain, `~/Library/Keychains/signing.keychain-db`;
- kit's `apple-signing` step;
- the App Store Connect key, which notarises too, in `[app_store_connect]` (`key_id`, `issuer`, `key`);
- no notary profile.

Implementer agents build from this plan, slice by slice, some in parallel, without asking. Each slice says:
- what to build;
- the files it may touch;
- what it depends on;
- the tests it must have;
- the calls already made.

Where the design left a choice open, this plan makes it in one line marked **Call**, with its reason.

What it was written from:
- the Python press: kit-config's `macbook/home/bin/press`, 2,481 lines, and `macbook/home/.local/share/press/press_test.py`, 2,248 lines;
- phase 1's change to it, kit-config branch `phase-1-signing`, commit 3ffd6ca;
- the machine config, before and after phase 1;
- every project's `.press.toml` and `.mint.toml`;
- tick's GoReleaser workflow and portal's `scripts/release-*`;
- the tap, `leeovery/homebrew-tools`;
- switchboard's, kit's and stitch's conventions, and the house Go skills in `~/Code/agentic-skills/go/skills/`.

## 0. Rules for every slice

- **Go 1.27** (`go 1.27`, as kit, stitch and switchboard have it). The module is `github.com/leeovery/press`. `cmd/press` holds `main`, and everything else lives under `internal/`, one package per job.
- **Dependencies:** `github.com/spf13/cobra` and `github.com/BurntSushi/toml`, nothing else outside the standard library.
  - **Call:** cobra and BurntSushi/toml, as kit and switchboard use them. Stitch's pflag and go-toml/v2 are the other house pair. The cobra pair is used by two of the three Go CLIs press releases, and `MetaData.Undecoded` gives the strict refusal of unknown keys that press needs.
- **Gates**, which CLAUDE.md lists and `scripts/gate` runs: `gofmt -l .` prints nothing, `go vet ./...`, `scripts/test-isolated`, `golangci-lint run`, `go build ./...` and `scripts/personal-data-scan`. `.golangci.yml` is go-quality's drop-in (`go-quality/references/golangci.yml`), as stitch's is, with depguard's domain named in §3.4.
- **Test isolation** as switchboard does it (§3.3):
  - `testguard.Main` in every package with tests;
  - the sandbox;
  - no real tool ever runs in the default suite.

  Only the smoke test, build tag `smoke`, touches real tools.
- **Nothing personal** in code, tests, fixtures, docs or commit messages, because the repo goes public with its history. Use:
  - team `ABCDE12345`;
  - App Store Connect key `KEY1234567`;
  - issuer `00000000-0000-0000-0000-000000000000`;
  - `Example Ltd`, `Someone`, `com.example.*`, `/Users/someone`.

  Real values live only in kit-config.
- **Errors say what's wrong and how to put it right,** in one message, as today's press does: "The signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names. kit status apple-signing says what's wrong, and kit apply puts it right."
  - Tests pin whole messages.
  - Wrap with `%w`, and handle an error once.
  - An outside tool's failure is always said inside press's words for what it was doing.
- **Tests:**
  - the standard `testing` package;
  - tables where the rows differ only by data;
  - names of the form `TestSubject_Behaviour`;
  - `t.Parallel()` except where a test changes the process;
  - every wait in a `testing/synctest` bubble.
- **One slice, one branch, one PR** into main in its own repo, marked ready, with the gates passing.
- **Schema 1 is frozen.** Code that reads it changes only to fix a bug proven against a real old tag. Schema 2 keys are only ever added, never renamed, once a project uses it: until then, §9.2 redefines it in place (decision 11).

## 1. The CLI

### 1.1 Verbs

**§9.4 replaces this table:** `prepare` and `upload` go for `press run <workflow> <version>`, and `archive`, `github-release`, `tap` and `testflight` join the blocks. The version comes only from the command line.

Today's names are kept. Mint runs `check` in preflight, `prepare` in pre_tag and `upload` in post_release.

| Verb | Arguments | Does |
|---|---|---|
| `press check` | `[<version>]` | Checks this Mac can sign and notarise. In a project, it also checks the config, the checkout, the files the worktree needs, the tap template and, for App Store projects, Xcode and App Store Connect. It changes nothing. |
| `press build` | `[<version> [<ref>]]` | Builds HEAD, or the ref, in a worktree of its own. App Store projects archive and export an .ipa. |
| `press sign` | `[--dev] [<folder>]` | Signs what was built, inside out. With a folder, it signs the parts `.press.toml` lists found there. `--dev` signs with no timestamp, for everyday builds. |
| `press notarise` | | Sends what ships to Apple's notary service with the App Store Connect key, and waits for its verdict. |
| `press staple` | | Staples the ticket to each app that ships. |
| `press verify` | `[--dev] [<folder>]` | Checks signatures, versions, tickets and Gatekeeper. `--dev` skips the ticket and Gatekeeper. |
| `press package` | | Makes the archives, then unpacks each and checks it. |
| `press sum` | | Writes the SHA-256 sums. |
| `press keep` | | Keeps the release with its commit, and prunes kept releases over 30 days old. |
| `press prepare` | `[<version> [<ref>]]` | Runs check (quiet), build, then every step of the project's pipeline, then keep. This is mint's pre_tag. |
| `press upload` | `[<version>] [--dry-run]` | Uploads the kept release, building the tag again if what's kept doesn't fit it. Developer ID projects then tell the tap. App Store projects upload to TestFlight and wait on Apple's processing. |
| `press version` | | Prints `press version <version>`, as `press --version` does. |
| `press help` | `[<verb>]` | Shows help, or one verb's help. Bare `press`, `--help` and `-h` do the same. |

- The steps `sign`, `notarise`, `staple`, `verify`, `package` and `sum` apply only to Developer ID projects. On an App Store project each fails with exit 1, as today: "press sign doesn't apply to an App Store project: Xcode signs the app as it archives it, and App Store Connect checks it once it's uploaded. press prepare archives and keeps it; press upload sends it."
- A step run alone reads the project config from the worktree built (`<work>/tree/.press.toml`), so it uses the config of the commit built.

### 1.2 Flags

| Flag | Verbs | Meaning |
|---|---|---|
| `--dev` | sign, verify | No secure timestamp, no ticket, no Gatekeeper: for builds that never leave the Mac. sitrep's `app/build` and spaceman's `scripts/build` run `press sign --dev <folder>`, and that keeps working unchanged. |
| `--dry-run` | upload | Says what would go up, be built again or be sent to the tap, and sends nothing. Under §9.4, it's the publishing blocks' and `press run`'s, for a workflow of publishing blocks alone. |
| `--help`, `-h` | all | The verb's help, on stdout, exit 0. |
| `--version` | root | Same as `press version`. |

- A ref comes only after a version (`press build 1.2.3 v1.2.3`). A ref alone is a usage error, "a ref comes after a version".
- Cobra settings: `SilenceErrors`, `SilenceUsage`, and `CompletionOptions.DisableDefaultCmd = true`.
- Help texts fit 80 columns.

### 1.3 Environment

**§9.1:** press reads no `MINT_*` variable. The version comes from the command line and the tag from the project's `tag`; whether press runs under mint no longer matters, as the tap reads its own file's version, not GitHub's latest release.

| Variable | Read for |
|---|---|
| `MINT_NEW_VERSION` | The version when none is given. Its presence also means press runs under mint, so the latest-release check is asked 5 times, 3 seconds apart, as today. |
| `MINT_VERSION_TAG` | The tag. Without it, the tag is `v<version>`. |
| `MINT_PREVIOUS_VERSION`, `MINT_BUMP`, `MINT_DRY_RUN` | Not read. Mint runs no hooks on a dry run. |
| `PRESS_CONFIG_DIR` | The folder holding `account.toml` and `machine.toml`. Default `~/.config/press`. |
| the machine's `password_variable` (`APPLE_SIGNING_PASSWORD`) | The signing keychain's password, tried before the password file. |
| `HOME` | Expands `~` in config paths. |
| `PATH` | Where tools are found. Xcode runs with Apple's folders first. |

Only `cmd/press/main.go` reads the process. Everything below it is handed `Getenv`, the home folder, the temp folder and the streams.

### 1.4 Exit codes

| Code | Meaning |
|---|---|
| 0 | Done. |
| 1 | Failed: the message says what's wrong and the fix. |
| 2 | Usage: a command line press can't read. Help follows on stderr. |
| 3 | Config: `.press.toml`, `account.toml` or `machine.toml` is missing, unreadable or invalid. The message names the file and the key. |
| 4 | Waiting: Apple hasn't finished notarising or processing, or the tap's run is still going, within press's wait. Running the same command again picks it up. §9 drops the tap's run: the tap block pushes within the run. |
| 130 | Interrupted: Ctrl-C or SIGTERM, wherever it lands. |

`failure.ExitCode(err)` is the one table. Nothing else picks a code.

### 1.5 What it says, and its logs

These carry over from today's press:
- **Every line goes to stderr and to the run's log.** Mint shows the stderr of a hook that fails.
- **Where the log is:**
  - A release's log is `<logs>/<name>-<version>.log`, shared by every verb of that release.
  - Any other run, such as `sign --dev`, logs to `<logs>/<name>-<verb>-<yyyymmdd-hhmmss>.log`.
  - Logs are pruned at 30 days, and only this project's.
- **Privacy:** the folder is 0700 and each file 0600.
- **The header line:** `== press <args>, <time>, logged to <path>`, said on stderr except by `check`.
- **Commands in the log:** each command is logged as `$ <argv>`, followed by its output.
  - A secret command is logged as `$ <name> … (secret)`, with no output.
  - A command's standard input is never logged.
  - The App Store Connect token never passes through a command.
- **Failures:** the last line is `press: <message>`.
- **Help** goes to stdout.
- **Same folders as before:** press keeps today's cache and log layout. So Go press finds a release the Python press kept, and the reverse.

## 2. Config, schema 2

### 2.1 The files, and where they live

| File | Where | Holds |
|---|---|---|
| `.press.toml` | each project's root, committed | What the project builds and ships: its builds and its outputs. |
| `account.toml` | `~/.config/press/` (or `$PRESS_CONFIG_DIR`) | Facts about Lee's Apple and GitHub accounts, the same on every Mac: the team, the identity kinds, the App Store Connect key, the tap. |
| `machine.toml` | `~/.config/press/` (or `$PRESS_CONFIG_DIR`) | What can differ between Macs: the keychain path, the password's variable and file, the folders, and how this Mac puts things right. Optional: without it, every key takes its default. |
| `processes.toml` | `~/.config/press/` (or `$PRESS_CONFIG_DIR`) | Named processes, each a set of workflows that are ordered lists of blocks (§9.2). Optional: needed only by a project that names a process. |

- **Call:** two files in one folder, not one file with sections.
  - The account file holds only shared facts. So it is identical on every Mac and can be copied or shared whole.
  - The machine file holds per-Mac paths and kit's fix hints, so editing it never touches the shared facts.
  - Each file fails with its own name.
- In kit-config both live in `macbook/home/.config/press/`. Phase 1 (1.3.4) declares signing for the MacBook only, and the Studio is made from the MacBook's declarations.
- **Call:** every file press reads carries `schema = 2`. A `.press.toml` without `schema` is schema 1. `account.toml` and `machine.toml` must say `schema = 2`.
  - Reason: one number names one generation of press's files, so nobody has to remember which file is on which count.
- Go press never reads the old `~/.config/press/config.toml`. Finding it without `account.toml`, press fails with exit 3: "~/.config/press has config.toml, the Python press's config, and no account.toml: press 2 reads account.toml and machine.toml (docs/phase-2-plan.md §2.2, §2.3)."

### 2.2 account.toml

```toml
# press's account config: the Apple and GitHub accounts press releases for.
# The same on every Mac. machine.toml says what is this Mac's.
schema = 2

[apple]
# Every signature is checked to be of this team, and Xcode archives for it.
team = "ABCDE12345"
# The kind of identity Mac software shipped outside the App Store is signed
# with: the signing keychain holds one valid identity of it.
developer_id = "Developer ID Application"
# The kind Xcode archives App Store builds with, from the same keychain.
development = "Apple Development"

[app_store_connect]
# The team key, "press", with Admin access. Mac projects notarise with it,
# Xcode signs and uploads App Store builds with it, and press asks Apple's
# API with it. Admin, because with App Manager, Xcode's cloud signing can't
# make the distribution certificate.
key_id = "KEY1234567"
issuer = "00000000-0000-0000-0000-000000000000"
# Where the .p8 is: Apple's own path unless given.
# key = "~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8"

[tap]
# The Homebrew tap the tap block pushes a formula or cask to, from press's
# own clone of it (§9.6). The files' paths take their defaults.
url = "git@github.com:example/homebrew-tap.git"
```

| Key | Type | Default | Rule |
|---|---|---|---|
| `schema` | integer | required | `2` |
| `apple.team` | string | required | `^[A-Z0-9]{10}$` |
| `apple.developer_id` | string | `"Developer ID Application"` | not empty |
| `apple.development` | string | `"Apple Development"` | not empty |
| `app_store_connect.key_id` | string | required | `^[A-Z0-9]{10}$`. This refuses phase 1's placeholder `NEWKEYID`, as phase 1 intends. |
| `app_store_connect.issuer` | string | required | lower-case UUID |
| `app_store_connect.key` | path | `~/.appstoreconnect/private_keys/AuthKey_<key_id>.p8` | absolute or from `~/` |
| `tap.url` | string | required if `[tap]` is there | a URL git clones (§9.2) |
| `tap.formula` | string | `"Formula/{token}.rb"` | a path in the tap, `{token}` exactly once |
| `tap.cask` | string | `"Casks/{token}.rb"` | as `tap.formula` |

- `[tap]` is redefined by §9.2: `url` and the files' paths replace `repo`, `workflow` and `event`, as no workflow is dispatched.
- `[tap]` is optional. A project whose process holds `tap` fails `check` and the block without it, saying what to add.
- Unknown keys are refused, naming the file and the key.
- In kit-config, slice R writes the real file. It copies `team` and `issuer` from kit-config's current `macbook/home/.config/press/config.toml`, and takes `key_id` from phase 1's hands-on session (the value that replaces `NEWKEYID`).

### 2.3 machine.toml

```toml
# press's machine config: what is this Mac's. Every key has a default.
schema = 2

[signing]
# kit's apple-signing step makes the keychain, holding the Developer ID and
# Apple Development identities, never locking, first on the search list.
# press unlocks it with the password in this variable, else the one the
# file sets, which kit secret sync writes.
keychain = "~/Library/Keychains/signing.keychain-db"
password_variable = "APPLE_SIGNING_PASSWORD"
password_file = "~/.secrets.zsh"

[folders]
# Kept releases, a folder a project, pruned at 30 days; and the logs.
cache = "~/Library/Caches/press"
logs = "~/Library/Logs/press"

[fixes]
# Said after what's wrong, so each failure names how this Mac puts it right.
signing = "kit status apple-signing says what's wrong, and kit apply puts it right."
app_store_connect = "kit secret sync writes it from 1Password."
```

| Key | Default | Rule |
|---|---|---|
| `signing.keychain` | `~/Library/Keychains/signing.keychain-db` | absolute or from `~/` |
| `signing.password_variable` | `APPLE_SIGNING_PASSWORD` | `^[A-Za-z_][A-Za-z0-9_]*$` |
| `signing.password_file` | none | absolute or from `~/` |
| `folders.cache` | `~/Library/Caches/press` | absolute or from `~/` |
| `folders.logs` | `~/Library/Logs/press` | absolute or from `~/` |
| `fixes.signing` | none | Said after any failure about the keychain or either identity. |
| `fixes.app_store_connect` | none | Said after any failure reading or signing in with the key. |

### 2.4 .press.toml, schema 2

A project is a set of outputs, built by declared builds, in one worktree model. **§9.2 redefines schema 2 in place:** it adds `process`, `[workflows]`, `tag` and `bookkeeping`, and drops the outputs' `repo`.

**Top-level keys:**

| Key | Type | Default | Rule |
|---|---|---|---|
| `schema` | integer | required | `2` |
| `name` | string | required | `^[A-Za-z0-9][A-Za-z0-9._-]*$`. Names the cache folder and the logs. |
| `worktree_include` | list of paths | `[]` | Untracked files the build needs, copied from the checkout into the worktree before it builds. See the rules below. |

**Builds:**

| Table | Key | Type | Default | Rule |
|---|---|---|---|---|
| `[[app]]` | `path` | string | required | ends `.app`, no `/` |
| | `identifier` | string | required | the bundle's `CFBundleIdentifier` |
| | `entitlements` | path in repo | none | |
| | `build` | list of commands | required | `sh -c` in the worktree; templates `{version} {out} {dir} {temp} {team}`, each shell-quoted |
| | `embed` | path in repo | none | Signed as built, then zipped into the tree at this path before the binaries build (switchboard). |
| `[[app.inside]]` | `path`, `identifier`, `entitlements` | | | Signed before their app, in order. The path is inside the app. |
| `[binary]` | `kind` | `"go"` or `"other"` | required | `go`: built with Go's settings cleared and its build info checked. `other`: the command alone, with its Mach-O architecture checked by `lipo -archs`. |
| | `identifier` | string | required | codesign's identifier for a bare binary |
| | `targets` | list | required | distinct, among `darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64` |
| | `build` | command | required | templates as `[[app]]`, plus `{os} {arch}` |
| | `version` | string | required | what `<binary> <version_flags>` prints; template `{version}` |
| | `version_flags` | string | `"--version"` | split as a shell would |
| | `tags` | list | `[]` | go only: exactly the build tags the build info must show |
| | `cgo` | bool | `false` | go only: `CGO_ENABLED=1` where true |
| `[xcode]` | `project` | path | required | an `.xcodeproj` in the repo |
| | `scheme` | string | required | |
| | `platform` | string | `"iOS"` | only `"iOS"` for now |
| `[package]` | `name` | string | required with apps or a binary | ends `.tar.gz` or `.zip`. Templates `{version}`, and `{os}` with `{arch}` together for one archive per target. |
| | `checksums` | string | none | one sums file, `{version}`. Without it, each archive gets a `.sha256`, kept but never uploaded. |

**Outputs:**

| Table | Key | Default | Rule |
|---|---|---|---|
| `[output.formula]` | `token` | `name` | `^[a-z0-9][a-z0-9-]*$`. The tap file is `account.tap.formula` filled, `Formula/<token>.rb` by default. |
| | `template` | `packaging/homebrew/<token>.rb` | the formula, with placeholders (§2.6), read from the commit built |
| `[output.cask]` | same two | | The tap file is `account.tap.cask` filled, `Casks/<token>.rb` by default. |
| `[output.testflight]` | `internal_only` | `false` | ExportOptions' `testFlightInternalTestingOnly` |
| `[output.mac_app_store]` | | | Reserved, refused for now: "press doesn't ship to the Mac App Store yet: [output.mac_app_store] is planned (DESIGN.md decision 6)." Exit 3. |

**Rules,** each refused with exit 3 and its file and key named:
- **Something to build:** a project builds something. Either apps or a binary with a `[package]`, which puts its archives on the GitHub release even with no tap output, or `[xcode]` with `[output.testflight]`.
- **One route per project.** Developer ID builds and outputs (`[[app]]`, `[binary]`, `[package]`, formula, cask) don't mix with App Store ones (`[xcode]`, testflight).
  - **Call:** no project needs both. A step run alone would be ambiguous between two builds. The Mac App Store output, when it comes, decides how they combine.
- **A formula** needs a binary with both `darwin/arm64` and `darwin/amd64`, and a per-target package name.
- **A cask** needs one archive (no `{os}`/`{arch}`) holding at least one shipped app.
- **`[xcode]` and testflight** need each other.
- **`worktree_include` paths:**
  - **When config loads:** each path is relative, inside the repo, free of `..` and globs, and listed once.
  - **At check and build:** each exists in the checkout, isn't tracked (`git ls-files --error-unmatch` fails) and is ignored by git (`git check-ignore -q`).
  - **Why ignored:** Go stamps `vcs.modified=true` for any untracked file git doesn't ignore, and press refuses a binary so stamped (§4.3).
- **Templates:**
  - A `{name}` a template doesn't allow is refused, naming the ones it does.
  - One archive can't hold a binary for each of several targets.
  - `{os}` and `{arch}` come together.

### 2.5 How schema 1 files are read, so old tags rebuild

`config.LoadProject` first decodes `schema` alone:
- no `schema` key: schema 1;
- `schema = 2`: schema 2;
- any other value: exit 3, "<file>: schema 3 is newer than this press reads (1 and 2): brew upgrade leeovery/tools/press".

Schema 1 is decoded strictly against today's keys, with today's checks and messages. It is then translated into the same `config.Project` that schema 2 gives:

| Schema 1 | Becomes |
|---|---|
| `name` | `Name` |
| `[[app]]` with `path`, `identifier`, `entitlements`, `build`, `embed`, `[[app.inside]]` | `Apps`, unchanged |
| `[binary]` with `identifier`, `targets`, `build`, `tags`, `version`, `version_flags` | `Binary{Kind: go, …}`, unchanged |
| `[package]` with `name`, `checksums` | `Package`, unchanged |
| `[tap] kind = "formula"`, `repo` | `Outputs.Formula{Token: name, Template: "", Repo: repo}`. An empty template means **patch mode**: press reads the tap's current `Formula/<name>.rb`, changes its version and two sha256 lines, and sends the whole file (§4.6). |
| `[tap] kind = "cask"`, `repo` | `Outputs.Cask{Token: name, Template: "", Repo: repo}`, patch mode likewise |
| `[appstore]` with `project`, `scheme`, `internal_only` | `Xcode{Project, Scheme, Platform: iOS}`, `Outputs.TestFlight{InternalOnly}` and `BuildInCheckout: true`, which archives in the checkout and refuses a ref, exactly as today |
| (nothing) | `WorktreeInclude: nil` |

- Every project's schema 1 file keeps working for new releases too, until its own migration PR (slice M). So this path is in daily use for weeks, not only for old tags. **§9 changes this:** schema 1 has no process, so `press run` refuses it, and the Python press releases a schema 1 project until it moves. The Go press still reads schema 1 for `press check`, each block run alone, and a rebuild of an old tag.
- `press check` on a schema 1 file adds one line, `config  schema 1: its blocks run alone, as before; press run needs schema 2 (docs/phase-2-plan.md §9.2)`, and doesn't fail.

### 2.6 Tap templates

A formula or cask output's template is the tap file as it should read, kept in the project's repo and read from the commit built. A rebuild of an old tag therefore renders that tag's template.

Placeholders use double braces, so Ruby's `#{version}` passes through untouched:

| Placeholder | Filled with |
|---|---|
| `{{version}}` | the version, required |
| `{{sha256}}` | the sha256 of the one archive (casks) |
| `{{sha256_<os>_<arch>}}` | the sha256 of that target's archive, as `{{sha256_darwin_arm64}}` |

Rules:
- An unknown placeholder, or one the package can't fill, is refused at `check`.
- The rendered file must contain `version "<version>"` on a line of its own.
- The rendered file must be at most 48 KB, because GitHub caps a dispatch's `client_payload` at 65,535 characters and base64 adds a third. §9.6 drops this cap with the dispatch.

Example, `packaging/homebrew/kit.rb`: today's `Formula/kit.rb` with three placeholders.

```ruby
class Kit < Formula
  desc "Set up a Mac from a config repository, and keep it that way"
  homepage "https://github.com/leeovery/kit"
  version "{{version}}"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/leeovery/kit/releases/download/v#{version}/kit_#{version}_darwin_arm64.tar.gz"
    sha256 "{{sha256_darwin_arm64}}"
  end
  on_intel do
    url "https://github.com/leeovery/kit/releases/download/v#{version}/kit_#{version}_darwin_amd64.tar.gz"
    sha256 "{{sha256_darwin_amd64}}"
  end

  def install
    bin.install "kit"
    libexec.install "kit.app"
  end

  test do
    assert_match "kit version", shell_output("#{bin}/kit --version")
  end
end
```

- **Call:** press sends the whole rendered file, not the values. Under §9.6, press writes it whole into its own clone of the tap and pushes it.
  - The workflow then holds no knowledge of any one tool.
  - A formula's description, caveats or download strategy changes in the project's repo and ships with the release that needs it.
  - A first release needs no placeholder file committed to the tap.

### 2.7 Schema 2 files for every project

Each is a translation of today's file, with §9.2's keys: the process it picks from the user's `processes.toml` (`go-tool`, `mac-app` or `ios-app`, as §9.2's example names them), and the bookkeeping mint commits between its build and its tag: `CHANGELOG.md` and `.mint.toml` whole, and the file its `.mint.toml` names as `version_file`, where it names one, with its `version_pattern` as the entry's `line`, so only that line may change (§9.5). The tag takes its default, `v{version}`. Slice M commits them, one PR per repo, with each template copied from the tap's current file.

**kit**
```toml
# How press builds, signs and ships kit: mint's hooks run press check, then
# press run prepare before the tag and press run publish after it, each
# given the version (.mint.toml).
schema = 2
name = "kit"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]

# kit.app posts kit's notifications and holds its Full Disk Access: laid out
# by cmd/kitapp, its executable built for both chips and joined. It ships in
# each archive beside kit, for the formula to put in libexec.
[[app]]
path = "kit.app"
identifier = "com.leeovery.kit"
build = [
  "go run ./cmd/kitapp {out} {version} {team}",
  "swiftc -O -target arm64-apple-macos12 -o {temp}/kit-arm64 internal/macapp/kit.swift",
  "swiftc -O -target x86_64-apple-macos12 -o {temp}/kit-x86_64 internal/macapp/kit.swift",
  "lipo -create -output {out}/Contents/MacOS/kit {temp}/kit-arm64 {temp}/kit-x86_64",
]

[binary]
kind = "go"
identifier = "com.leeovery.kit.cli"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/kit'
version = "kit version {version}"

[package]
name = "kit_{version}_{os}_{arch}.tar.gz"
checksums = "kit_{version}_checksums.txt"

# Formula/kit.rb in the tap, written whole from packaging/homebrew/kit.rb on
# each release that is the latest and no pre-release.
[output.formula]
```

**mint**
```toml
schema = 2
name = "mint"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]

# darwin and linux, each archived; the darwin binaries are signed and
# notarised, and the formula installs them.
[binary]
kind = "go"
identifier = "io.github.leeovery.mint"
targets = ["darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X mint/internal/buildinfo.Version={version}" -o {out} ./cmd/mint'
version = "{version}"
version_flags = "--version --plain"

[package]
name = "mint_{version}_{os}_{arch}.tar.gz"
checksums = "mint_{version}_checksums.txt"

[output.formula]
```

**sitrep**
```toml
schema = 2
name = "sitrep"
process = "mac-app"
# The plugin's manifest carries the version mint writes, on that line alone.
bookkeeping = [
  "CHANGELOG.md",
  ".mint.toml",
  { path = ".claude-plugin/plugin.json", line = '"version": "{version}"' },
]

# SitRep.app, laid out unsigned by app/bundle, then signed inside out,
# notarised and stapled. It may send Apple Events (Ghostty).
[[app]]
path = "SitRep.app"
identifier = "com.leeovery.sitrep"
entitlements = "app/SitRep.entitlements"
build = ["app/bundle {dir} {version}"]

# The CLI, compiled by Bun, maps memory for its JIT.
[[app.inside]]
path = "Contents/Resources/Plugin/bin/sitrep"
identifier = "com.leeovery.sitrep.cli"
entitlements = "app/CLI.entitlements"

[[app.inside]]
path = "Contents/Helpers/SitRepNotices.app"
identifier = "com.leeovery.sitrep.notices"

# The zip the cask downloads; its .sha256 stays in the kept folder.
[package]
name = "SitRep-{version}.zip"

[output.cask]
```

**spaceman**
```toml
schema = 2
name = "spaceman"
process = "mac-app"
# mint writes the version into the Xcode project's MARKETING_VERSION: that
# line alone may change, as the rest of the file is the build's settings.
bookkeeping = [
  "CHANGELOG.md",
  ".mint.toml",
  { path = "Spaceman.xcodeproj/project.pbxproj", line = "MARKETING_VERSION = {version};" },
]

[[app]]
path = "Spaceman.app"
identifier = "com.leeovery.Spaceman"
entitlements = "Spaceman/Spaceman.entitlements"
build = ["scripts/bundle {dir} {version} {temp}"]

[package]
name = "Spaceman-{version}.zip"

[output.cask]
```

**stitch**
```toml
schema = 2
name = "stitch"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]

# The production build, no build tag, so no demo world is linked.
[binary]
kind = "go"
identifier = "io.github.leeovery.stitch"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X github.com/leeovery/stitch/internal/buildinfo.Stamp={version}" -o {out} ./cmd/stitch'
version = "{version}"

[package]
name = "stitch_{version}_{os}_{arch}.tar.gz"
checksums = "stitch_{version}_checksums.txt"

# packaging/homebrew/stitch.rb carries the private-release download
# strategy and version_scheme 1, as the tap's file does today.
[output.formula]
```

**switchboard**
```toml
schema = 2
name = "switchboard"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]

# The notifications' app, signed as it's built, then zipped into the tree
# before the binaries build; Apple notarises it beside them.
[[app]]
path = "Switchboard.app"
identifier = "io.github.leeovery.switchboard.notify"
build = ["scripts/notify-app {dir} {version} --release"]
embed = "internal/notify/app/Switchboard.app.zip"

[binary]
kind = "go"
identifier = "io.github.leeovery.switchboard"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -tags notifyapp -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/switchboard'
tags = ["notifyapp"]
version = "switchboard version {version}"

[package]
name = "switchboard_{version}_{os}_{arch}.tar.gz"
checksums = "switchboard_{version}_checksums.txt"

[output.formula]
```

**ferry**
```toml
# How press ships Ferry: archived with Xcode's cloud signing in a worktree
# of the commit, and uploaded to TestFlight for internal testing.
schema = 2
name = "Ferry"
process = "ios-app"
# mint writes the version into the xcconfig's MARKETING_VERSION, on that
# line alone.
bookkeeping = [
  "CHANGELOG.md",
  ".mint.toml",
  { path = "Config/Ferry.xcconfig", line = "MARKETING_VERSION = {version}" },
]

# The team and bundle prefix, gitignored: copied into the worktree.
worktree_include = ["Config/Local.xcconfig"]

[xcode]
project = "Ferry.xcodeproj"
scheme = "Ferry"
platform = "iOS"

[output.testflight]
internal_only = true
```

**press itself, from 0.2.0** (slice L)
```toml
schema = 2
name = "press"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]

[binary]
kind = "go"
identifier = "io.github.leeovery.press"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X github.com/leeovery/press/internal/buildinfo.Version={version}" -o {out} ./cmd/press'
version = "press version {version}"

[package]
name = "press_{version}_{os}_{arch}.tar.gz"
checksums = "press_{version}_checksums.txt"

# packaging/homebrew/press.rb: a plain download, the repo public (slice P).
[output.formula]
```

**press for its bootstrap release, 0.1.0** (slice R): schema 1, because the Python press reads it.
```toml
name = "press"

[binary]
identifier = "io.github.leeovery.press"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X github.com/leeovery/press/internal/buildinfo.Version={version}" -o {out} ./cmd/press'
version = "press version {version}"

[package]
name = "press_{version}_{os}_{arch}.tar.gz"
checksums = "press_{version}_checksums.txt"

[tap]
kind = "formula"
```

**tick and portal** (slice N):
```toml
# tick
schema = 2
name = "tick"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]
[binary]
kind = "go"
identifier = "io.github.leeovery.tick"
targets = ["darwin/arm64", "darwin/amd64", "linux/arm64", "linux/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X github.com/leeovery/tick/internal/cli.Version={version}" -o {out} ./cmd/tick'
version = "tick version {version}"
[package]
name = "tick_{version}_{os}_{arch}.tar.gz"
checksums = "tick_{version}_checksums.txt"
[output.formula]

# portal: main at the module's root; `portal version` prints its version.
schema = 2
name = "portal"
process = "go-tool"
bookkeeping = ["CHANGELOG.md", ".mint.toml"]
[binary]
kind = "go"
identifier = "io.github.leeovery.portal"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X github.com/leeovery/portal/cmd.version={version}" -o {out} .'
version = "portal version {version}"
version_flags = "version"
[package]
name = "portal_{version}_{os}_{arch}.tar.gz"
checksums = "portal_{version}_checksums.txt"
[output.formula]
```

## 3. The Go package layout

§9 adds `internal/process` (the blocks and their order rules) and `internal/taprepo` (the tap's clone and push), and deletes `internal/mintcfg` (§9.8).

```
cmd/press/main.go          reads the process once; builds the real runner; cli.Run; exits
internal/buildinfo         Version, stamped by -ldflags; "dev" otherwise
internal/failure           typed errors and the one exit-code table
internal/logs              the run's transcript: stderr and the log file; pruning
internal/runner            the one place a process starts: Command, Result, Runner, Exec, WithLog
internal/runner/runnertest scripted fake runner for unit tests
internal/fakemac           a stateful simulated Mac for pipeline tests (tests only)
internal/testguard         TestMain guard and the source guards
internal/cli               cobra commands, flags, wiring; renders failures
internal/config            .press.toml (schemas 1 and 2), account.toml, machine.toml
internal/version           versions, tags, plain and marketing versions, build numbers
internal/mintcfg           .mint.toml's version_file and version_pattern; Unversioned
internal/gitrepo           git: show, commits, cleanliness, tags, worktrees, ignore, diffs
internal/work              the work folder, its lock and state; keeping and pruning
internal/keychain          the signing keychain: unlock, search list, identities, trial signing
internal/bundle            app bundles: Info.plist values, identifier and version checks
internal/job               Job: everything a step is handed
internal/pipeline          the step tables, check items, prepare, a step alone, upload
internal/gobuild           Go build env, GOFLAGS check, build info, version runs
internal/codesign          signing a part; what differs from the signature .press.toml says
internal/notary            notarytool with the App Store Connect key
internal/gatekeeper        stapler, quarantined-copy Gatekeeper verdict
internal/archive           tar and zip as they ship, unpacking, sums files
internal/devid             the Developer ID steps
internal/github            gh: releases, assets, latest, dispatches, runs, repo contents
internal/tap               rendering templates, patching schema 1 tap files, the payload
internal/release           Developer ID upload: fits, rebuild, upload, telling the tap
internal/xcode             xcodebuild: settings, schemes, archive, export, Xcode's PATH
internal/asc               App Store Connect API: ES256 token, apps, uploads, builds
internal/asc/asctest       httptest App Store Connect for tests
internal/appstore          the App Store steps and upload
internal/smoke             the real-tools smoke test (build tag smoke)
```

### 3.1 Main types

| Package | Types and functions |
|---|---|
| `runner` | `Command{Name string; Args []string; Dir string; Env []string; CleanEnv bool; Input string; Timeout time.Duration; Secret bool; Stream bool}`, `Result{Code int; Stdout, Stderr string}` with `Both()` and `OK()`, `interface Runner{ Run(ctx, Command) Result }`, `interface Finder{ Find(name, path string) (string, bool) }`, `Exec{Env []string}` (implements both), `WithLog(Runner, *logs.Log) Runner`, `Must(ctx, Runner, Command, why string) (Result, error)`, `CodeNotFound = 127`, `CodeTimedOut = 124` |
| `logs` | `Log`: `New(stderr io.Writer, local *time.Location)`, `Open(path string, announce bool, args []string) error`, `Say(line string)`, `Sayf(format string, args ...any)`, `Write(line string)`, `Command(c runner.Command)`, `Output(c, r)`, `Close() error`; `Prune(dir, name, keep string, now time.Time) error` |
| `failure` | `Kind` (`Failed`, `Usage`, `Config`, `Waiting`, `Interrupted`), `Error{Kind; What, Fix string; Err error}`, `Fail(what, fix string)`, `Failf`, `Usagef`, `Configf(file, format, …)`, `Waitingf`, `ExitCode(error) int` |
| `config` | `Project{Schema int; Source, Name string; WorktreeInclude []string; Apps []App; Binary *Binary; Xcode *Xcode; Package *Package; Outputs Outputs; BuildInCheckout bool}`, `App{Part; Build []string; Embed string; Inside []Part}`, `Part{Path, Identifier, Entitlements string}`, `Binary{Kind BinaryKind; Identifier string; Targets []Target; Build string; Tags []string; CGO bool; Version string; VersionFlags []string}`, `Target{OS, Arch string}` (`String()` gives `darwin/arm64`, `Dir()` gives `darwin_arm64`), `Xcode{Project, Scheme string; Platform Platform}`, `Package{Name, Checksums string}`, `Outputs{Formula, Cask *TapOutput; TestFlight *TestFlight}`, `TapOutput{Kind TapKind; Token, Template, Repo string}`, `TestFlight{InternalOnly bool}`, `Archive{Name string; Target *Target; Binary *Target; Apps []App}`; `LoadProject(source string, text []byte) (Project, error)`, with methods `Archives(version)`, `ChecksumsName(version)`, `Shipped()`, `Embedded()`, `DarwinTargets()`, `NeedsNotarising()`, `Route()` (`DeveloperID` or `AppStore`), `Describe()`; `Account{Path, Team, DeveloperID, Development string; ASC ASCKey; Tap *Tap}`, `ASCKey{KeyID, Issuer, Path string}`, `Tap{Repo, Workflow, Event string}`, `Machine{Path, Keychain, PasswordVariable, PasswordFile, Cache, Logs string; Fixes Fixes}`, `Fixes{Signing, AppStoreConnect string}`; `LoadAccount(dir, home string)`, `LoadMachine(dir, home string)`; `Fill(template string, values map[string]string, quote bool) string` |
| `version` | `Check(v) error`, `Plain(v) string`, `Prerelease(v) bool`, `Resolve(given string, getenv) (version, tag string)`, `Release`, `Marketing` (regexps), `BuildNumber(t time.Time) string` (`yyMMddHHmm`, in UTC) |
| `mintcfg` | `VersionFile(text string) (file, pattern string, err error)`, `Unversioned(text, pattern string) string` |
| `gitrepo` | `Repo{Root string}`: `Find(ctx, r, dir)`, `Show(ctx, ref, path) (text string, found bool, err error)`, `Commit(ctx, ref)`, `Head(ctx)`, `Clean(ctx)`, `Tagged(ctx, tag)`, `IsAncestor(ctx, a, b)`, `ChangedBeyond(ctx, a, b string, exclude []string)`, `WorktreeAdd(ctx, dir, commit)`, `WorktreeRemove(ctx, dir)`, `Tracked(ctx, path)`, `Ignored(ctx, path)`; `BookkeepingOnly(ctx, repo, commit, tag) (why string, err error)` |
| `work` | `Folder{Home, Root, Tree, Out, Apps, Embedded, Dist, Temp, Derived, Packages, StateFile, Lock string}`: `New(cache, name)`, `Binary(t, name)`, `Take(pid int, alive func(int) bool) (release func(), err error)`, `Load() (State, error)`, `Save(State) error`, `Clear(ctx, repo)`, `DropBuilt(ctx, repo)`, `Kept(version)`; `State{Version, Commit, Ref string; Head bool; Notarised, BuildNumber string; Included map[string]string}`; `PruneKept(home, keep string, now time.Time, say func(string))` |
| `keychain` | `Keychain{Path, PasswordVariable, PasswordFile, Fix string}` with `New(r, getenv, …)`, `Unlock(ctx) error`, `Identities(ctx, kind) ([]Identity, error)`, `One(ctx, kind, team string) (Identity, error)`, `TrySigning(ctx, id, scratch string) error`, `CertificateTeam(ctx, id) (string, error)`; `Identity{SHA1, Name, Keychain string}` |
| `bundle` | `IsBundle(path) bool`, `Value(ctx, r, plist, key) (string, error)`, `CheckIdentifier(ctx, r, app, want) error`, `CheckVersion(ctx, r, app, version) error` |
| `job` | `Job{Project config.Project; Account config.Account; Machine config.Machine; Repo *gitrepo.Repo; Work work.Folder; State *work.State; Runner runner.Runner; Finder runner.Finder; Log *logs.Log; Keychain *keychain.Keychain; HTTP *http.Client; ASCBase string; Getenv func(string) string; Local *time.Location; Home, Temp string; PID int; Alive func(int) bool; Version, Tag, Ref string; Dev, DryRun, UnderMint bool}` |
| `pipeline` | `Verb` (constants for each verb), `Step{Verb Verb; Does string; NeedsPreflight func(config.Project) bool; Run func(context.Context, *job.Job) error}`, `CheckItem{Label string; Applies func(config.Project) bool; Run func(context.Context, *job.Job) (string, error)}`, `Plan(config.Project) []Step`, `Checks(config.Project) []CheckItem`, `Check(ctx, j, quiet bool) error`, `Prepare(ctx, j, rebuild bool) error`, `Alone(ctx, j, verb) error`, `Upload(ctx, j) error` |
| `gobuild` | `Env(t config.Target, cgo bool) []string`, `CheckGoflags(ctx, r) error`, `Info{GOOS, GOARCH string; Tags []string; Revision string; Modified bool; CGO string}`, `ReadInfo(ctx, r, path) (Info, error)`, `RunVersion(ctx, r, path, arch string, flags []string, scratchHome string) (string, error)` |
| `codesign` | `Sign(ctx, r, id keychain.Identity, path string, part config.Part, entitlements string, dev bool) error`, `Problems(ctx, r, id, team string, path string, part config.Part, entitlements string, timestamp bool) ([]string, error)`, `Check(…) error`, `ExtractLeafSHA1(ctx, r, path, scratch string) (string, error)` |
| `notary` | `Tool{Key config.ASCKey; Fix string}`: `Args() []string` (`--key`, `--key-id`, `--issuer`), `History(ctx, r) error`, `Submit(ctx, r, zip) (id string, err error)`, `Wait(ctx, r, id) (status string, elapsed time.Duration, err error)`, `Log(ctx, r, id) string` |
| `gatekeeper` | `Staple(ctx, r, app) error`, `Validate(ctx, r, app) error`, `Judge(ctx, r, app, scratch string, now time.Time) error` |
| `archive` | `Tar(ctx, r, into, stage string, names []string) error`, `Zip(ctx, r, into, stage string, names []string) error`, `Unpack(ctx, r, archive, into string) error`, `SumsText(dir string, names []string) (string, error)`, `ReadSums(path string) (map[string]string, error)`, `SHA256(path string) (string, error)` |
| `github` | `Client{R runner.Runner}`: `ReleaseExists(ctx, tag)`, `Upload(ctx, tag, files)`, `Assets(ctx, tag) (map[string]int64, error)`, `Latest(ctx) (string, error)`, `Dispatch(ctx, repo, payloadFile string) error`, `Runs(ctx, repo, workflow string) ([]Run, error)`, `RunState(ctx, repo string, id int64) (status, conclusion string, err error)`, `Contents(ctx, repo, path string) (string, error)`; `Run{ID int64; Title string}` |
| `tap` | `Render(template string, values Values) (string, error)`, `Values{Version string; Sums map[string]string}`, `Patch(kind config.TapKind, current string, values Values) (string, error)`, `Payload{Tool, Kind, Version, Content, ContentSHA256, Dispatch string; DryRun bool}` with `JSON(event string) ([]byte, error)`, `RunTitle(p Payload) string`, `File(kind, token) string`, `MaxRendered = 48 << 10` |
| `release` | `Upload(ctx, j, tell TellFunc) error`, `Fits(ctx, j, tagged bool) (why string, err error)`, `Tell(ctx, j, kept string) error`, `type TellFunc func(context.Context, *job.Job, string) error` |
| `xcode` | `Env(path string) []string` (Apple's folders first), `Settings(ctx, r, dir, project, scheme) (map[string]string, error)`, `Schemes(ctx, r, dir, project)`, `Archive(ctx, r, Args) error`, `Export(ctx, r, archive, options, out string, auth []string) error`, `ExportOptions(team string, internalOnly bool, destination string) []byte`, `ArchiveInfo(path) (Info, error)` with `UploadedAt(number)` |
| `asc` | `Client{Key config.ASCKey; HTTP *http.Client; Base string; Fix string}`: `Token(now time.Time) (string, error)`, `App(ctx, bundle) (string, error)`, `Upload(ctx, app, short, number) (*UploadState, error)`, `Build(ctx, app, short, number) (string, error)`; `UploadState{State string; Errors, Warnings []Issue}`, `Issue{Code, Description string}`, `UnansweredError` |
| `appstore` | `Check(ctx, j) (string, error)`, `Build(ctx, j) error`, `Keep(ctx, j) error`, `Upload(ctx, j) error`, `Fits(ctx, j) (string, error)`, `ReleaseVersion(ctx, j, given string) (version, tag string, err error)` |

### 3.2 The runner seam

- **Only `internal/runner` imports `os/exec`.** A source guard in testguard pins this, as stitch's seams test does.
- **Everything is logged through `runner.WithLog`.** It writes `$ <argv>` and the output to the log. A secret command is written as `$ <name> … (secret)` with nothing else. `Input` is never written.
- **What's secret:**
  - `security unlock-keychain <keychain>`, its password on stdin (§8, the release review);
  - `zsh -fc 'source <file> && print -rn -- "${VAR-}"'`, which reads the password file.

  Both are `Secret: true`, as today.
- **How `Exec` runs a command:**
  - in its own process group;
  - with standard input from `Input`, or `/dev/null`;
  - its output captured;
  - its environment `Exec.Env` plus `Command.Env`, or `Command.Env` alone with `CleanEnv`.
- **How `Exec` ends a command:**
  - On a timeout it kills the group and returns code 124, "<name> didn't finish within N seconds".
  - On cancel it kills the group, and callers turn `ctx.Err()` into `Interrupted`.
  - A missing program is code 127, "<name>: command not found".
- **`Stream` writes each line to the log file as it arrives,** for `xcodebuild` and `go build`, so `tail -f` on the log shows a long build.
- **HTTP is in-process** (`internal/asc` only), through the `*http.Client` main builds from `http.DefaultTransport`. The token lives in a request header and never in a log, error or command.

### 3.3 How tests are isolated, as switchboard does it

- **`internal/testguard`:** adapt switchboard's (`testguard.go`, `env.go`, `stubs.go`, `dial.go`, `resolve.go`, `home.go`, `source_test.go`). It imports nothing of press's. Every package with tests has `func TestMain(m *testing.M) { os.Exit(testguard.Main(m)) }`. Before the tests, it:
  - makes a throwaway home and XDG folders;
  - clears `PRESS_*`, `MINT_*`, `APPLE_*`, `GH_*`, `GITHUB_*`, `GIT_*`, `HOMEBREW_*`, `TMUX*` and `*_PROXY`;
  - sets `PATH` to a folder of stubs: `codesign`, `security`, `xcrun`, `xcodebuild`, `spctl`, `xattr`, `ditto`, `tar`, `plutil`, `lipo`, `arch`, `sysctl`, `git`, `gh`, `go`, `sh`, `zsh`, `curl`, `openssl`, `ruby`;
  - lets transports dial loopback only.
- **It fails a run, even with every test passed,** when:
  - a stub ran;
  - a dial was blocked;
  - the real `~/.config/press/account.toml` or `machine.toml` changed;
  - anything in `~/.appstoreconnect/private_keys` changed;
  - the real signing keychain file's size or modification time changed.
- **It doesn't watch the cache and log folders,** because a real release running alongside writes there. The sandbox denies the tests any write there.
- **Source guards** (`internal/testguard/source_test.go`):
  - `TestSource_EveryPackageWithTestsHasTheGuard`: `internal/smoke` is exempt, and only in files built under the `smoke` tag;
  - `TestSource_OnlyRunnerImportsOsExec`;
  - `TestSource_OnlyMainReadsTheProcess` (`os.Getenv`, `os.Environ`, `os.UserHomeDir`, `os.Args`, `os.Std*` outside `cmd/press` and `testguard`);
  - `TestSource_FakemacOnlyInTests`;
  - `TestSource_TransportsCloneTheDefault`;
  - `TestSource_NoOsUser`.
- **`scripts/test-isolated`:** adapt kit's or switchboard's. It runs every test with `-race` inside `sandbox-exec -f scripts/isolation.sb`. First it:
  - unsets the same variables;
  - runs `go mod download` outside the sandbox;
  - proves the sandbox holds (`--self-check` does only that).

  Without `sandbox-exec` on macOS, the tests don't run.
- **`scripts/isolation.sb`:**
  - **Network:** `(deny network-outbound)` except `localhost:*` and unix sockets under `TMPDIR`.
  - **Files:** `(deny file-write*)` in `HOME` except `GOCACHE` and `GOMODCACHE`, and also denied in the real config folder, cache folder, log folder, `~/Library/Keychains`, `~/.appstoreconnect` and the folders on `PATH`.
  - **Programs:** `(deny process-exec)` of `/usr/bin/codesign`, `/usr/bin/security`, `/usr/bin/xcrun`, `/usr/bin/xcodebuild`, `/usr/bin/spctl`, `/usr/bin/xattr`, `/usr/bin/ditto`, `/usr/bin/plutil`, `/usr/bin/lipo`, `/opt/homebrew/bin/gh`, `/usr/local/bin/gh`, `#"/Cellar/gh/"`, `/usr/bin/git` and `/opt/homebrew/bin/git`.
  - If `go test` itself needs git in the sandbox, the implementer proves it and says so in a comment there.
- **`internal/fakemac` is a simulated Mac for pipeline tests,** in the spirit of `press_test.py`'s `Fake`. It implements `runner.Runner` and `runner.Finder`:
  - a dispatcher on `Command.Name`;
  - one method per program;
  - overrides by predicate (`On(match, answer)`);
  - a record of every call (`Argvs(name)`).
- **What it simulates:**
  - A built binary is a JSON file: `{"go": {...build settings...}, "archs": [...], "version": "..."}`.
  - A signature lives in the file, or in `Contents/_CodeSignature/fake.json` for a bundle, so a copy carries it.
  - `Info.plist` files are JSON, which the fake `plutil` reads.
  - `ditto` and `tar` pack into a side store and unpack from it.
- **Each program's method is in its own file, owned by one slice** (§5), and an unscripted call fails the test.
- **Made-up values only:** team `ABCDE12345`, `Developer ID Application: Example Ltd (ABCDE12345)`, `Apple Development: Someone (FGHIJ67890)`, SHA-1s like `1111…`, bundle `com.example.ferry`.

### 3.4 Lint

- Copy go-quality's `references/golangci.yml` whole.
- Its depguard `domain` files are `**/internal/config/*.go`, `**/internal/version/*.go`, `**/internal/mintcfg/*.go` and `**/internal/tap/*.go`, excluding tests. §9 swaps `internal/mintcfg` for `internal/process`. These never import `os/exec`, `net/http`, cobra, `internal/runner` or `internal/logs`.
- forbidigo's exclusions are `cmd/press/main.go` and `internal/testguard/`.
- `exhaustive` covers press's own enums.

## 4. The pipelines

### 4.1 The step model

**§9.3 replaces the two fixed tables:** a project's process, from config, lists the blocks, and `press run` runs a workflow of it. The steps below are the blocks' code, kept.

A project's pipeline is data. `pipeline.Plan(p)` returns the steps of its route:

```go
func developerID() []Step {
    return []Step{
        {Verb: Build, Does: "build each app and binary in a worktree of the commit", NeedsPreflight: hasEmbedded, Run: devid.Build},
        {Verb: Sign, Does: "sign each app inside out, then each Mac binary", Run: devid.Sign},
        {Verb: Notarise, Does: "send what ships to Apple's notary service and wait for its verdict", Run: devid.Notarise},
        {Verb: Staple, Does: "staple Apple's ticket to each app that ships", Run: devid.Staple},
        {Verb: Verify, Does: "check signatures, versions, tickets and Gatekeeper", Run: devid.Verify},
        {Verb: Package, Does: "make the archives and check them unpacked", Run: devid.Package},
        {Verb: Sum, Does: "write the SHA-256 sums", Run: devid.Sum},
        {Verb: Keep, Does: "keep the release with its commit, pruning old ones", Run: devid.Keep},
    }
}

func appStore() []Step {
    return []Step{
        {Verb: Build, Does: "archive in a worktree of the commit, signed from the signing keychain, and export an .ipa", NeedsPreflight: always, Run: appstore.Build},
        {Verb: Keep, Does: "keep the archive and the .ipa with their commit", Run: appstore.Keep},
    }
}
```

- `Upload` dispatches on the route: `release.Upload(ctx, j, release.Tell)` or `appstore.Upload(ctx, j)`.
- **`Prepare`, in order:**
  1. resolve the version and tag;
  2. open the log;
  3. take the work folder's lock;
  4. run the check items quietly;
  5. build;
  6. run each later step in order;
  7. keep.

  If a failure lands after building began, it drops what this run built, which is the apps (each a signed copy macOS could launch by its bundle ID) and the worktree, and keeps the state and logs. It always releases the lock. These are today's rules.
- **`Alone`** loads the project from `<work>/tree/.press.toml` (or `<work>/state.json` with the checkout's config for App Store), takes the lock, and runs one step. A verb missing from the plan fails with today's message.
- **The contract between slices.** F2 writes the tables above, the check table, and a stub file for every function they name. Each stub returns `failure.Failf("press: %s isn't built yet", name)`. Each later slice replaces only the stub files it owns. A call from one slice's code into another's goes through a function parameter at the step boundary, as in `buildApps(ctx, j, embed EmbedFunc)` and `packageArchives(ctx, j, verify VerifyFunc)`. That way each slice's unit tests stand alone, and slice H tests the wiring.

### 4.2 Check items

**§9.3:** the items apply by the blocks a project's process holds, not by its route alone.

`press check` prints today's two blocks, the Mac and the project. Its items are data, each applying to some projects:

| Item | Label | Applies | Owner |
|---|---|---|---|
| tools on PATH | (fails only) | always. Developer ID needs `codesign xcrun ditto tar plutil spctl xattr security git gh`, plus `go` for go binaries and `lipo` for other binaries. App Store needs `xcodebuild xcrun security codesign git`. | F2 |
| keychain | `signing keychain  opens, first on the search list` | always | F2 |
| Developer ID | `Developer ID      Example Ltd (ABCDE12345)` | Developer ID route, or no project | F2 |
| trial signing | `codesign          signs with it, asking nothing` | as above | F2 |
| notary sign-in | `notarytool        signs in with App Store Connect key KEY1234567` | as above | B |
| GOFLAGS | (fails only) | go binary | A |
| config | `config            schema 2 from HEAD, abc1234: kit.app; kit for darwin/arm64, darwin/amd64; formula` | in a project | F2 |
| checkout | `checkout          clean at abc1234; v1.2.3 is free` | in a project | F2 |
| worktree files | `worktree files    Config/Local.xcconfig, untracked and ignored` | `worktree_include` given | F2 |
| tap | `tap               leeovery/homebrew-tools, packaging/homebrew/kit.rb fills` (schema 1: `…, patches Formula/kit.rb`) | formula or cask output | D |
| App Store | today's lines: `Xcode`, `Apple's tools`, `App Store key`, `signing keychain`, `signing`, `app`, `version` | App Store route | E |

### 4.3 Developer ID: what each step does

Today's rules carry over, renumbered here as steps:

| Step | Does, exactly |
|---|---|
| preflight | Every check item, quiet. |
| build | **Setup:** refuses a checkout with changes or a tag already made (HEAD builds only); resolves the commit; clears the work folder; `git worktree add --detach <work>/tree <commit>`; copies each `worktree_include` file or folder from the checkout into the tree, preserving modes and symlinks, and records its sha256 in the state; saves the state (`version`, `commit`, `ref`, `head`, `notarised: ""`). **Apps:** runs each app's commands with `sh -c`, in the tree, with `GOFLAGS=`, `GOWORK=off` and shell-quoted templates. It checks the bundle exists, its `CFBundleShortVersionString` is the version without its pre-release suffix, and its `CFBundleIdentifier` is the config's. An embedded app is then signed inside out and zipped into the tree with `ditto -c -k --norsrc --noextattr --noqtn --noacl --keepParent`. **Binaries:** builds each target. `go` builds run with `CGO_ENABLED=0` (or 1), `GOFLAGS=`, `GOWORK=off`, `GOOS`, `GOARCH`, and `GOEXPERIMENT=`, `GOAMD64=`, `GOARM64=` emptied. It checks the file exists. For `go`, it reads `go version -m`: GOOS and GOARCH are the target's, the `-tags` are exactly `tags`, `vcs.revision` is the commit and `vcs.modified=false`. For `other`, `lipo -archs` names the target's arch. For darwin targets, it runs `arch -arm64` or `arch -x86_64` with the binary and `version_flags`, with `CleanEnv` and `HOME=<scratch>`, `PATH=/usr/bin:/bin`, and the output must equal `version`. The Rosetta and Intel messages are today's. **Finally:** HEAD is still the commit and the checkout unchanged, or mint would tag what wasn't built. |
| sign | Each shipped app inside out: each `inside` part, then the app, skipping parts already signed as the config says, but re-signing the app if any part was signed. Then each darwin binary. `codesign --force --options runtime --timestamp --keychain <k> --sign <sha1>`, adding `--identifier` for a bare binary and `--entitlements` where given. A bundle's own identifier is checked first. Signing empties `notarised` in the state. `--dev` uses `--timestamp=none`. |
| notarise | Copies the shipped apps, the embedded apps (as zipped in) and the darwin binaries into `<work>/submit`. Zips it. Runs `xcrun notarytool submit <zip> --key <p8> --key-id <id> --issuer <uuid> --no-wait --output-format json`, then `notarytool wait <id> … --timeout 900 --output-format json`, up to 4 rounds. A wait with no answer well inside its time is a failure. Still `In Progress` after the rounds exits 4, saying the `notarytool wait` to run. A status other than `Accepted` prints `notarytool log` and fails. Records `notarised: <id>`. |
| staple | `xcrun stapler staple` on each shipped app. An embedded app is notarised, not stapled. |
| verify | Each part's signature, timestamp unless `--dev`. Each app's version. Unless `--dev`: `stapler validate`, then Gatekeeper. Gatekeeper takes a `ditto` copy, adds `xattr -w com.apple.quarantine 0081;<hex now>;Safari;`, runs `spctl -a -vvv -t exec`, and needs a line ending `: accepted` and the line `source=Notarized Developer ID`. Binaries get signature and version checks, and linux binaries the version check from build info alone. |
| package | Makes each archive of `[package]`, one per target or one in all, from a stage holding the binary (named as the project) and every shipped app. tar: `tar --create --gzip --format ustar --no-mac-metadata --no-xattrs --no-acls --no-fflags --uid 0 --gid 0 --uname root --gname wheel` with `COPYFILE_DISABLE=1`. zip: ditto's clean flags, `--keepParent` for one name. Each archive is unpacked into `<work>/unpacked`; its root names must be exactly the expected names, and every part is verified again. |
| sum | The checksums file as `shasum -a 256` writes it, sorted by name as bytes, or a `.sha256` for each archive. |
| keep | A HEAD build checks HEAD again. Needs `notarised` where anything is notarised. Writes `commit`, `notarised`, `included` (the sha256 of each worktree file) and `built-by` (`press version X`) into `dist`. Moves the release kept before aside to `<version>.replaced`, `dist` to `<cache>/<name>/<version>`, then removes the one aside. Prunes kept releases over 30 days old (only folders named as a version that hold a commit) and `<version>.served` folders alike, puts back a `<version>.replaced` where nothing else of its version is kept and removes it where something is, and clears the work folder and worktree. |

### 4.4 Developer ID upload (post_release)

**§9 splits this:** steps 1 to 6 are the `github-release` block (§9.7), with step 4's bookkeeping the project's own list (§9.5); step 7 is the `tap` block, which pushes the file itself (§9.6), with no dispatch, no run to watch and no latest-release ask.

1. Resolve the version and tag. Read the tag's `.press.toml` (`git show <tag>:.press.toml`, schema 1 or 2), else the checkout's.
2. **No tag yet** (`--dry-run` of a check build): say what would go up and the rendered tap payload, as today.
3. Refuse a missing tag, or a missing GitHub release, with today's `gh release create <tag> --verify-tag` fix.
4. **Does what's kept fit?** Check, as today:
   - `commit` and the sums are there, and each archive matches its sum;
   - `notarised` is there where needed;
   - the commit is an ancestor of the tag;
   - the tag changes nothing beyond mint's bookkeeping: `CHANGELOG.md`, `.mint.toml`, and the version file's version line alone.
5. Where it doesn't fit, and the release lists none of what press would upload, build the tag again in a worktree (`Prepare` with the ref set to the tag), or say what would happen under `--dry-run`. One that lists any of it is refused before building (§8, the release review).
6. Upload what the release doesn't list with `gh release upload <tag> <checksums> <archives>`, never `--clobber`, then check GitHub lists each asset uploaded, at its size. A published build is never replaced, judged by its bytes (§8, the release review): read what the release lists, and download it, first.
7. **The tap**, for a formula or cask output on a version that isn't a pre-release, and only when the tag is the latest release (asked 5 times, 3 seconds apart, under mint, unless the latest is newer, which is said at once and leaves the tap):
   - render the template from the tag (schema 1: patch the tap's current file);
   - write the payload JSON to `<kept>/tap.json`, or, with nothing kept for a release that lists every asset, `<cache>/<name>/<version>.served/tap.json`, which prune removes at 30 days;
   - note the newest run ID of the workflow (`gh run list -R <repo> --workflow <workflow> --event repository_dispatch --limit 20 --json databaseId,displayTitle`);
   - dispatch with `gh api repos/<repo>/dispatches --method POST --input <kept>/tap.json`;
   - find the run newer than that ID whose title is `tap.RunTitle(payload)`, within 60 seconds, checking every 2;
   - watch it with `gh run view`, every 10 seconds, for up to 15 minutes in all.

   Every failure here says the release is uploaded and how to send it again: `gh api repos/<repo>/dispatches --method POST --input <kept>/tap.json`. A run still going exits 4.

### 4.5 App Store: what each step does

| Step | Does, exactly |
|---|---|
| preflight (check) | Xcode is there, not only the Command Line Tools (`xcodebuild -version`, with Apple's folders first on PATH). The rsync xcodebuild finds is Apple's. The key is readable. In the checkout, where `worktree_include` files live: the project exists, `xcodebuild -list -json` names the scheme, and `-showBuildSettings -json -configuration Release` gives one application whose `DEVELOPMENT_TEAM` is the account's team. The keychain unlocks. There is exactly one valid `Apple Development` identity in the signing keychain, of the team, read from its certificate subject's OU. A trial signing of a scratch copy of `/usr/bin/true` with it completes within 30 seconds; a timeout means a dialog, and `errSecInternalComponent` means the partition list. The app exists in App Store Connect by its bundle ID. |
| build | Version: given, mint's, or the project's own `MARKETING_VERSION` for a test build with no tag. Build number: the time in UTC, `yyMMddHHmm`, so it never repeats or goes down as the Mac's zone goes back an hour or west. Schema 2: a worktree of the commit (a ref allowed), with the includes copied. Schema 1 (`BuildInCheckout`): the checkout, a ref refused, as today. Runs `xcodebuild archive -project <p> -scheme <s> -configuration Release -destination generic/platform=iOS -archivePath <work>/dist/<name>.xcarchive -derivedDataPath <work>/derived -clonedSourcePackagesDirPath <cache>/<name>/packages MARKETING_VERSION=<plain> CURRENT_PROJECT_VERSION=<number> "OTHER_CODE_SIGN_FLAGS=$(inherited) --keychain <keychain>" -allowProvisioningUpdates -authenticationKeyPath <p8> -authenticationKeyID <id> -authenticationKeyIssuerID <issuer> -quiet`, with `Stream`. Checks the archive's `ApplicationProperties`: bundle ID, plain version, build number, team. **The archive signs as the check does:** `codesign -d --extract-certificates=<scratch>/cert <archive>/Products/Applications/<app>` writes the leaf certificate, and its SHA-1 must equal the identity the check tried, or press fails saying the archive took another key. Exports an .ipa (`-exportArchive`, destination `export`, with today's ExportOptions: `method app-store-connect`, team, automatic signing, `testFlightInternalTestingOnly`, `uploadSymbols`, `manageAppVersionAndBuildNumber false`). The cloud-signing Admin hint is today's. Checks HEAD again. |
| keep | Writes `commit` and `built-by`, moves `dist` to `<cache>/<name>/<version>`, and prunes as for Developer ID. |
| upload | Fits: the archive is there, its version is right, and for a tagged release the commit is under the tag with bookkeeping only since. Schema 2 builds the tag again in a worktree where nothing fits; schema 1 says to check out the tag, as today. If the archive's `Distributions` record an upload of this build number, it waits without uploading again. Otherwise it exports with destination `upload`. Then it waits up to 30 minutes, asking every 30 seconds: `apps/<id>/buildUploads?…` until `COMPLETE`, then `builds?…` until `VALID`. `FAILED` or `INVALID` prints each `ITMS-<code>: <description>` and fails. An unanswered question is asked again, and only the end of the wait gives up, exiting 4. |

The App Store Connect token is built in Go:
- the header is `{"alg":"ES256","kid":<key_id>,"typ":"JWT"}`;
- the claims are `{"iss":<issuer>,"iat":now,"exp":now+1200,"aud":"appstoreconnect-v1"}`;
- it is signed with `crypto/ecdsa` over SHA-256, using the PKCS#8 key from the `.p8`;
- the signature is r‖s, 32 bytes each;
- it is reused until half its life is gone.

**Call:** Go's crypto replaces openssl and curl. The standard library does it, one process fewer runs, and the token never touches an argv or a pipe. The smoke test proves Apple accepts it.

### 4.6 The tap: press's side and the workflow

**Superseded by §9.6:** the tap block pushes the whole file from press's own clone of the tap, so the payload, the dispatch and `write-formula.yml` go (slice O). What follows is the record of what was built.

**Payload** (`tap.Payload.JSON`), six keys under GitHub's limit of ten:
```json
{"event_type": "write-formula",
 "client_payload": {"tool": "kit", "kind": "formula", "version": "1.2.3",
   "content": "<base64 of the rendered file>", "content_sha256": "<hex>",
   "dispatch": "<8 hex, random>", "dry_run": false}}
```

`tap.RunTitle` gives `Write formula kit v1.2.3 (<dispatch>)`. The random part means a resend or a neighbouring run can never be mistaken for this one.

**Schema 1 patch mode** (`tap.Patch`). `gh api repos/<repo>/contents/<file> --jq .content` gives the current file, which press decodes and changes:
- **Formula:**
  - exactly one line `^  version "[^"]*"$` takes the version;
  - for each of `darwin_arm64` and `darwin_amd64`, exactly one url line contains `_<os>_<arch>`, and the first line after it matching `^\s+sha256 "[0-9a-f]*"$` takes that sum.
- **Cask:** exactly one `^  version "…"$` and one `^  sha256 "…"$`.
- **Any other shape** fails, naming the file and saying to move the project to schema 2.

**The workflow, in homebrew-tools** (slice T). This is a new file. `update-formula.yml` stays as it is until slice O.

`.github/workflows/write-formula.yml`:
```yaml
name: Write Formula
# press (leeovery/press) sends a formula or cask whole, rendered from the
# project's own template; this checks it and writes it, knowing no tool.
run-name: Write ${{ github.event.client_payload.kind }} ${{ github.event.client_payload.tool }} v${{ github.event.client_payload.version }} (${{ github.event.client_payload.dispatch }})

on:
  repository_dispatch:
    types: [write-formula]

# The same group as update-formula.yml, so the old and new workflows never
# race each other's push; a queued run waits, never cancelled.
concurrency:
  group: update-formula
  cancel-in-progress: false

jobs:
  write:
    runs-on: ubuntu-latest
    timeout-minutes: 5
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v4
      - name: Check and write
        # The payload through the environment, never spliced into the script.
        env:
          TOOL: ${{ github.event.client_payload.tool }}
          KIND: ${{ github.event.client_payload.kind }}
          VERSION: ${{ github.event.client_payload.version }}
          CONTENT: ${{ github.event.client_payload.content }}
          CONTENT_SHA256: ${{ github.event.client_payload.content_sha256 }}
          DRY_RUN: ${{ github.event.client_payload.dry_run }}
        run: scripts/write-formula
```

`scripts/write-formula` (bash, `set -euo pipefail`) runs these steps in order, and each failure says what was wrong with the payload:
1. `TOOL` matches `^[a-z0-9][a-z0-9-]*$`, `KIND` is `formula` or `cask`, and `VERSION` matches `^[0-9]+\.[0-9]+\.[0-9]+$`.
2. The file is `Formula/$TOOL.rb` or `Casks/$TOOL.rb`, derived and never taken from the payload.
3. `CONTENT` decodes with `base64 -d`, and its `sha256sum` equals `CONTENT_SHA256`.
4. The content has a line `^  version "$VERSION"$`. A formula's has `^class [A-Z][A-Za-z0-9]* < Formula$`; a cask's has `^cask "$TOOL" do$`.
5. `ruby -c` passes.
6. `DRY_RUN=true`: prints `diff -u` against the current file and writes nothing.
7. Otherwise it writes the file, sets git's name and email to the Action's, commits `Update $TOOL formula to v$VERSION` (or `cask`), and exits 0 when nothing changed. It pushes, and on a rejected push runs `git pull --rebase` and pushes once more.

`scripts/write-formula-test` (bash) runs the script against a temporary clone with a bare remote. It covers:
- a formula write;
- a cask write;
- an unchanged write;
- a dry run;
- refusals: an unknown kind, a bad tool name (including `../x`), a pre-release version, bad base64, a sum mismatch, a version line for another version, a Ruby syntax error, and a cask whose token isn't the tool's.

`.github/workflows/test.yml` runs it on pull requests that touch `scripts/` or `.github/`.

### 4.7 The work folder

As today, under `<cache>/<name>/`:
- `lock`;
- `work/` holding `tree/`, `out/` (with `apps/` and `<os>_<arch>/<name>`), `embedded/`, `dist/`, `temp/`, `submit/`, `stage/`, `unpacked/`, `derived/` and `state.json`;
- `packages/`, the Swift package cache, which survives runs;
- `<version>/`, each kept release.

## 5. The slices

| ID | Slice | Repo | Depends on | When |
|---|---|---|---|---|
| F1 | Skeleton, seams and guards | press | none | first, alone |
| F2 | Config, git, work folder, keychain, pipeline frame | press | F1 | second, alone |
| A | Developer ID build | press | F2 | wave 2, in parallel |
| B | Signing, notarising, stapling, verifying | press | F2 | wave 2 |
| C | Package, sum, keep, upload to the release | press | F2 | wave 2 |
| D | The tap, press's side | press | F2 | wave 2 |
| E | App Store | press | F2 | wave 2 |
| T | The tap's generic workflow | homebrew-tools | this plan's payload (§4.6) | wave 2; may start at once |
| R | press's own release files | press, homebrew-tools, kit-config | F1. The kit-config part waits for phase 1's Apple commit. | wave 2 |
| S | Real-tools smoke test | press | F2 to start; passes only after H | written in wave 2, run after H |
| H | Wiring and end-to-end | press | A, B, C, D, E | wave 3 |
| BB1 to BB6 | Building blocks (§9.8) | press, kit-config | H, S | after wave 3: BB1, then BB2, BB3 and BB4 in parallel, then BB5; BB6 with BB3 |
| Z | README | press | BB5, BB6 | after building blocks |
| P | Clean up, then public | press | S, Z; Lee's word to go public | after Z, before J |
| J | Bootstrap release 0.1.0 | press, done by hand | H, S passing, R merged, BB1 to BB6, Z, P done, phase 1 landed | after P |
| M | Each project to schema 2 | kit, mint, sitrep, spaceman, stitch, switchboard, ferry (one PR each) | J | written and proven after J, all in parallel; merged at K |
| K | kit-config moves to the formula | kit-config | J, M's PRs and L's config ready | after J; M's and L's PRs merge with it |
| L | press 0.2.0 releases itself on schema 2 | press | K | after K |
| N | tick and portal onto press | tick, portal | L | after L |
| O | Retire the old routes | homebrew-tools, mint, switchboard, tick | M, N released through press | last; the write-formula part any time after BB3 |

Within wave 2, the press slices touch disjoint files by construction. F2 creates every shared file and stub, and each slice owns the files listed for it. A slice that finds it needs to change a file it doesn't own says so in its PR, and the orchestrator decides.

### F1: Skeleton, seams and guards

- **Scope:**
  - `go.mod` (`module github.com/leeovery/press`, `go 1.27`, cobra, BurntSushi/toml), `cmd/press/main.go`, `internal/buildinfo`, `internal/failure`, `internal/logs`, `internal/runner`, `internal/runner/runnertest`, `internal/testguard`.
  - `internal/cli` with every verb, flag and argument of §1, each RunE calling an interface `cli.Verbs` that F1 implements with "isn't built yet" stubs.
  - `scripts/test-isolated`, `scripts/isolation.sb`, `scripts/gate`, `scripts/gated` (inert paths: `README.md`, `CLAUDE.md`, `DESIGN.md`, `CHANGELOG.md`, `.mint.toml`, `.press.toml`, `release`, `docs/*`, `packaging/*`), and `scripts/personal-data-scan`, copied from kit with its self-check and patterns from `PERSONAL_PATTERNS` or kit-config's `personal-patterns`.
  - `.golangci.yml`, `.gitignore` (`/press`, `*.test`, `*.out`, `.claude/settings.local.json`, `.claude/worktrees/`).
  - `CLAUDE.md` covering: what press is, layout, seams (§3.2), test isolation (§3.3), gates, the error style, schema 1 frozen, nothing personal, releasing (§6).
  - `.claude/skills/go-*` and `.agntc/manifest.json`, copied from stitch at the same ref (v0.2.8).
- **`main.go`:**
  - builds `cli.Process{Args, Env, Getenv, Home, Temp, Stdout, Stderr, Local, Runner: runner.Exec{Env}, HTTP: &http.Client{Transport: http.DefaultTransport.(*http.Transport).Clone()}, ASCBase: "https://api.appstoreconnect.apple.com/v1/", Alive, PID}`;
  - cancels the context on SIGINT and SIGTERM;
  - exits with `cli.Run`'s code.
- **Files:** only those listed.
- **Depends on:** nothing.
- **Tests:**
  - `TestExec_RunsWithTheEnvironmentGivenAndInputOnStdin`, `TestExec_CleanEnvGivesOnlyTheCommandsEnv`, `TestExec_AMissingProgramIsCode127`, `TestExec_ATimeoutIsCode124AndEndsTheGroup`, `TestExec_CancellingEndsTheGroup`;
  - `TestWithLog_LogsArgvAndOutput`, `TestWithLog_ASecretCommandNeverReachesTheLog`, `TestWithLog_InputNeverReachesTheLog`;
  - `TestMust_FailsWithWhyAndTheCommandsWords`;
  - `TestFake_FailsTheTestOnAnUnscriptedCommand`, `TestFake_AnswersInSequence`;
  - `TestLog_OpensPrivatelyAndAnnounces`, `TestLog_SaysToStderrAndTheFile`, `TestLog_OpeningTheSamePathAgainIsQuiet`, `TestPrune_RemovesOnlyThisProjectsOldLogs`;
  - `TestExitCode_MapsEachKind` (including a wrapped `context.Canceled` mapping to 130);
  - `TestRun_HelpGoesToStdoutAndExits0`, `TestRun_AnUnknownVerbIsUsageExit2WithHelpOnStderr`, `TestRun_ARefComesAfterAVersion`, `TestRun_VersionPrintsTheStamp`, `TestRun_EveryVerbsHelpFits80Columns`;
  - testguard's tests as switchboard has them, plus the source guards of §3.3.
- **Decisions:** §1, §3.2, §3.3, §3.4. The log header and line formats are as §1.5.

### F2: Config, git, work folder, keychain, pipeline frame

- **Scope:**
  - `internal/config`: schema 1, schema 2 and the translation; account and machine.
  - `internal/version`, `internal/mintcfg`, `internal/gitrepo`, `internal/work`, `internal/keychain`, `internal/bundle`, `internal/job`.
  - `internal/pipeline`: the step tables (§4.1), the check table (§4.2), `Check`, `Prepare`, `Alone`, `Upload`, and the worktree build and include copying (`pipeline/tree.go`).
  - `internal/cli` wired to `pipeline` in place of F1's stubs.
  - **Stub files** for every function the tables name, in the files the later slices own:
    - `devid/{build.go, checkgo.go, embed.go, sign.go, notarise.go, staple.go, verify.go, check.go, folder.go, package.go, sum.go, keep.go}`;
    - `appstore/{check.go, build.go, keep.go, upload.go}`;
    - `release/{upload.go, tell.go}`;
    - `tap/{render.go, patch.go, payload.go}`;
    - `github/{github.go, release.go, dispatch.go, runs.go, contents.go}`.
  - **`internal/fakemac` core:** `fakemac.go` (the `Mac`, `New(t, home)`, the dispatcher, `On`, `Argvs`, `Finder`), and these files owned by F2: `git.go`, `security.go`, `plutil.go`, `zsh.go`, `ditto.go`, `tar.go`, `xcrun.go` (dispatching on the tool), `codesign.go` (dispatching on the mode), `gh.go` (dispatching on the subcommand). Stub method files for the other slices: `shell.go`, `gotool.go`, `arch.go` (A); `codesign_sign.go`, `notarytool.go`, `stapler.go`, `spctl.go`, `xattr.go` (B); `gh_release.go` (C); `gh_tap.go` (D); `xcodebuild.go`, `codesign_certs.go` (E).
  - `internal/config/testdata/v1/{kit,mint,sitrep,spaceman,stitch,switchboard,ferry}.toml` (today's files with `com.example` identifiers) and `testdata/v2/` (§2.7 with the same identifiers).
- **Files:** those listed, plus `internal/cli/*`.
- **Depends on:** F1.
- **Tests:**
  - `TestLoadProject_ReadsEachV1File` and `TestLoadProject_ReadsEachV2File` (tables over testdata);
  - `TestLoadProject_V1AndV2OfOneProjectAgree` (each pair loads to the same Project, but for `Schema`, `Source` and the template);
  - `TestLoadProject_RefusesV1`, a table from `press_test.py`'s `ProjectConfigTest.test_refusals` and `StoreConfigTest.test_refusals`, each message pinned;
  - `TestLoadProject_RefusesV2` (unknown key, schema 3, both routes, formula without both darwin targets, cask with a per-target package, testflight without `[xcode]`, an absolute or `..` include, an unknown template name, `mac_app_store`, a binary with no kind, tags on an `other` binary);
  - `TestProject_ArchivesAndChecksumsByName`, `TestProject_AnArchiveHoldsItsBinaryAndEveryShippedApp`, `TestProject_Describes`;
  - `TestFill_ShellQuotes`;
  - `TestLoadAccount_ReadsEveryKey`, `TestLoadAccount_NoneSaysWhatToWrite`, `TestLoadAccount_ConfigTomlAloneSaysItIsThePythonPresss`, `TestLoadAccount_TheKeyDefaultsToApplesPath`, `TestLoadAccount_Refusals` (team, key ID including `NEWKEYID`, issuer, repo);
  - `TestLoadMachine_DefaultsWithoutAFile`, `TestLoadMachine_Refusals`;
  - `TestCheck_Versions`, `TestResolve_TheVersionAndTagFromMint`, `TestBuildNumber_IsUTCToTheMinute`, `TestBuildNumber_RisesThroughTheHourTheClocksGoBack`, `TestPlain_DropsThePrereleaseSuffix`;
  - `TestUnversioned_BlanksAVersionEndingItsLine`, `TestVersionFile_ReadsTheReleaseKeys`;
  - `TestBookkeepingOnly_LeavesMintsBookkeepingOut`, `TestBookkeepingOnly_TheVersionFileOnItsVersionLineAlone`, and `TestRepo_*` pinning each git argv;
  - `TestTake_ALiveLockHoldsTheFolder`, `TestTake_ADeadHoldersLockIsTakenOver`, `TestPruneKept_OnlyOldReleasesThatNameACommit`, `TestState_RoundTrips`;
  - `TestUnlock_TheEnvironmentsPasswordFirst`, `TestUnlock_ThenTheFilesWhereItDiffers`, `TestUnlock_TheFileOnceWhereItIsTheSame`, `TestUnlock_TheFileIsReadOnlyWhereTheEnvironmentsPasswordFails`, `TestUnlock_ThePasswordNeverReachesTheLog`, `TestUnlock_Refusals` (no keychain, neither password, wrong password, not first on the search list, each with the fix);
  - `TestOne_SignsByTheOneIdentitysHash`, `TestOne_Refusals` (none, two, wrong team), `TestOne_AppleDevelopmentsTeamIsItsCertificates`;
  - `TestTrySigning_ATimeoutMeansADialog`, `TestTrySigning_ALockedKeyMeansThePartitionList`;
  - `TestTree_CopiesTheDeclaredUntrackedFiles`, `TestTree_RefusesATrackedInclude`, `TestTree_RefusesAnIncludeGitDoesntIgnore`, `TestTree_RefusesAMissingInclude`;
  - `TestPlan_DeveloperIDSteps`, `TestPlan_AppStoreSteps`, `TestAlone_AVerbThatDoesntApplySaysWhy`;
  - `TestPrepare_RunsEachStepInOrder` (with fake steps), `TestPrepare_AFailureAfterBuildingDropsWhatItBuilt`, `TestPrepare_AFailureBeforeBuildingLeavesAnEarlierBuild`;
  - `TestCheck_ChangesNothing`, `TestCheck_OutsideAProjectChecksTheMacAlone`.
- **Decisions:** §2 whole; §4.1, §4.2, §4.7; the fakemac format of §3.3.

### A: Developer ID build

- **Scope:**
  - `internal/gobuild`;
  - the build step's apps and binaries (`devid/build.go`, `devid/apps.go`, `devid/binary.go`);
  - the GOFLAGS check item (`devid/checkgo.go`);
  - fakemac `shell.go` (simulating `sh -c` builds: `go build -o` writes a fake binary with the env's settings and the version from `-ldflags`; tests register app builders), `gotool.go` (`go version -m`, `go env GOFLAGS`) and `arch.go` (`arch`, `sysctl`, `lipo`).
- **Files:** those listed, with their tests.
- **Depends on:** F2.
- **Tests:**
  - `TestBuild_EachTargetInACleanWorktreeWithGosSettings`, `TestBuild_ChecksEachBinarysVersionByItsChip`, `TestBuild_ARefBuildsThatCommitWithItsConfig`, `TestBuild_Refusals` (changes in the checkout, a tag made already);
  - `TestBuild_HeadMovingDuringTheBuildFails`, `TestBuild_TheCheckoutChangingDuringTheBuildFails`;
  - `TestBuild_BuildInfoMustHoldExactlyTheTagsAskedFor`, `TestBuild_BuildInfoMustNameTheCommitUnmodified`, `TestBuild_AWrongVersionFails`, `TestBuild_TheVersionRunsWithAScratchHomeAndAPlainPath`;
  - `TestBuild_AnAppsVersionHasNoPrereleaseSuffix`, `TestBuild_ABundlesIdentifierMustBeTheConfigs`, `TestBuild_AnOtherBinaryIsCheckedByItsArchitectures`, `TestBuild_HandsAnEmbeddedAppToEmbed` (a fake `EmbedFunc`);
  - `TestCheckGoflags_RefusesGoEnvW`;
  - `TestCantRun_SaysRosettaOrIntel`.
- **Decisions:** §4.3's build row. The commit and modified checks are new and apply to `go` binaries only.

### B: Signing, notarising, stapling, verifying

- **Scope:**
  - `internal/codesign`, `internal/notary`, `internal/gatekeeper`;
  - `devid/{embed.go, sign.go, notarise.go, staple.go, verify.go, check.go, folder.go}`, where `folder.go` holds `sign --dev` and `verify` of a folder (parts found as `.press.toml` lists them, at `<folder>/<app>`, `<folder>/<os>_<arch>/<name>` or `<folder>/<name>`, with each run logged apart);
  - the notary check item;
  - fakemac `codesign_sign.go`, `notarytool.go`, `stapler.go`, `spctl.go`, `xattr.go`.
- **Files:** those listed, with their tests.
- **Depends on:** F2.
- **Tests:**
  - `TestSignFolder_InsideOutForEverydayUse`, `TestSignFolder_LogsEachRunApart`, `TestVerifyDev_ChecksAFoldersSignaturesWithoutATicket`, `TestVerifyFolder_JudgesACopyOfItsOwn`;
  - `TestSign_SkipsPartsSignedAsTheConfigSays`, `TestSign_ADevSignatureIsSignedAgainForARelease`, `TestSign_AnInsidePartSignedAgainSignsItsAppAgain`, `TestSign_ABundlesIdentifierMustBeTheConfigs`;
  - `TestProblems_EachProblemASignatureCheckFinds`, `TestProblems_AuthorityTeamAndRuntimeAreRead`;
  - `TestEmbed_ASignedAppIsZippedIntoTheTree`;
  - `TestNotarise_OneSubmissionSentThenWaitedOn`, `TestNotarise_SignsInWithTheAppStoreConnectKey` (argv pinned), `TestNotarise_WaitsInRoundsOf15MinutesFourAtMost` (synctest, exit 4 after), `TestNotarise_AWaitFailingEarlyStops`, `TestNotarise_ARefusalShowsApplesLog`, `TestNotarise_NoSubmissionID`, `TestNotarise_SigningAgainForgetsTheNotarisation`, `TestNotarise_AnEmbeddedAppIsNotarisedUnstapled`, `TestNotarise_LinuxBinariesAreNeverSignedOrSent`;
  - `TestStaple_OnlyAppsThatShip`;
  - `TestGatekeeper_JudgesAQuarantinedCopy`, `TestGatekeeper_RefusingFails`;
  - `TestCheckNotary_HistorySignsIn`, `TestCheckNotary_AnUnreadableKeySaysHowToFixIt`.
- **Decisions:** §4.3's sign, notarise, staple and verify rows. The key arguments are phase 1's. Nothing unlocks the keychain to notarise.

### C: Package, sum, keep, upload to the release

- **Scope:**
  - `internal/archive`;
  - `devid/{package.go, sum.go, keep.go}`;
  - `release/{upload.go, fits.go}`;
  - `github/release.go`;
  - fakemac `gh_release.go`.
- **Files:** those listed, with their tests.
- **Depends on:** F2.
- **Tests:**
  - `TestPackage_TarWithReproducibleFlagsHoldingTheBinaryAndTheApp`, `TestPackage_TheUnpackedArchiveIsChecked` (a fake `VerifyFunc`), `TestPackage_AnArchiveHoldingTheWrongNamesFails`, `TestPackage_AZipWithCleanFlags`;
  - `TestSum_AsShasumWritesThemSortedByName`, `TestSum_ADotSha256EachWithoutAChecksumsName`;
  - `TestKeep_KeepsOthersPruningOnlyOldReleases`, `TestKeep_NeedsTheBuildNotarised`, `TestKeep_RefusesACheckoutChangedSinceTheBuild`, `TestKeep_RecordsTheIncludedFilesAndWhoBuiltIt`;
  - `TestUpload_UploadsTheKeptReleaseAndChecksEachIsListed`, `TestUpload_ASizeGitHubListsOtherwiseFails`, `TestUpload_DryRunSendsAndUploadsNothing`, `TestUpload_DryRunOfACheckBuildWithNoTag`, `TestUpload_AKeptReleaseThatDoesntFitIsBuiltAgainFromTheTag`, `TestUpload_RebuildsAV1TagWithItsV1Config`, `TestUpload_ATagWithNoConfigCantBeBuiltAgain`, `TestUpload_ADryRunThatWouldBuildAgainSaysOnlyTheNames`, `TestUpload_NoReleaseSaysHowToMakeIt`, `TestUpload_RefusesATapTheAccountCantTellBeforeUploading`, `TestUpload_HandsTheKeptFolderToTell` (a fake `TellFunc`);
  - `TestFits_WhatDoesntFit`.
- **Decisions:** §4.3's package, sum and keep rows; §4.4 steps 1 to 6.

### D: The tap, press's side

- **Scope:**
  - `internal/tap` (render, patch, payload, run title, file path);
  - `release/tell.go` (§4.4 step 7);
  - `github/{dispatch.go, runs.go, contents.go}`;
  - the tap check item;
  - fakemac `gh_tap.go`.
- **Files:** those listed, with their tests, plus `internal/tap/testdata/` holding schema 1 shapes of today's formula and cask files with made-up sums.
- **Depends on:** F2.
- **Tests:**
  - `TestRender_FillsTheVersionAndSums`, `TestRender_LeavesRubysInterpolationAlone`, `TestRender_RefusesAnUnknownPlaceholder`, `TestRender_RefusesATemplateWithoutTheVersionLine`, `TestRender_RefusesOverTheSizeLimit`;
  - `TestPatch_AFormulasVersionAndBothSums`, `TestPatch_ACasksVersionAndSum`, `TestPatch_RefusesAFileOfAnotherShape`;
  - `TestPayload_IsWhatTheWorkflowReads` (golden JSON), `TestRunTitle_NamesTheDispatch`;
  - `TestTell_SendsTheFormulaAndWatchesItsRun`, `TestTell_FindsItsRunByTitleAmongOthers`, `TestTell_AFailedRunSaysHowToSendItAgain`, `TestTell_ARunGhCantReadSaysSo`, `TestTell_StillGoingAfter15MinutesIsWaiting`, `TestTell_OnlyTheLatestReleaseThatIsntAPrereleaseMovesTheTap`, `TestTell_UnderMintTheLatestIsAskedAgainThenFails`, `TestTell_ACaskTakesOneSum`, `TestTell_DryRunSendsNothing`, `TestTell_WritesThePayloadBesideTheKeptRelease`, `TestTell_PatchesAV1ProjectsFormula`.
- **Decisions:** §2.6, §4.4 step 7, §4.6 (press's side).

### T: The tap's generic workflow (homebrew-tools)

- **Scope:** `.github/workflows/write-formula.yml`, `scripts/write-formula`, `scripts/write-formula-test`, `.github/workflows/test.yml`, and the tap's `CLAUDE.md` and `README.md` sections describing the new workflow beside the old.
- **Files:** those listed. It doesn't touch `update-formula.yml` or any formula.
- **Depends on:** nothing but §4.6.
- **Tests:** `scripts/write-formula-test`'s cases (§4.6), run in CI and locally.
- **Decisions:** §4.6. The concurrency group is shared with `update-formula.yml`. The file path is derived, never sent. Bash and `ruby -c`, on ubuntu-latest.

### E: App Store

- **Scope:**
  - `internal/xcode`, `internal/asc`, `internal/asc/asctest`;
  - `appstore/{check.go, build.go, keep.go, upload.go, fits.go, version.go}`;
  - the App Store check items;
  - fakemac `xcodebuild.go` and `codesign_certs.go`.
- **Files:** those listed, with their tests.
- **Depends on:** F2.
- **Tests:**
  - `TestToken_IsAnES256JWTTheKeySigns` (a key generated in the test, verified with its public key), `TestToken_LivesTwentyMinutesAndIsReusedForTen`, `TestToken_NeverReachesTheLog`;
  - `TestClient_FindsTheAppByItsBundleID`, `TestClient_NoAppSaysWhereToAddIt`, `TestClient_UnansweredSaysNoNetworkFailsTheSame`;
  - `TestCheck_SaysHowXcodeTheKeyAndTheProjectStand`, `TestCheck_OfARelease`, `TestCheck_SignsOnlyAScratchFileWithTheDevelopmentIdentity`, `TestCheck_UnlocksTheSigningKeychainFirst`, `TestCheck_AnIdentityOnlyInTheLoginKeychainPointsToTheKitStep`, `TestCheck_AKeyCodesignCantUseFailsPointingToTheKitStep`, `TestCheck_ReadsTheCheckoutWithItsWorktreeFiles`, `TestCheck_Refusals` (Command Line Tools only, Homebrew's rsync, unreadable key, no project, no scheme, wrong team, none or two identities);
  - `TestReleaseVersion_GivenElseMintsElseTheProjectsOwnWithNoTag`, `TestReleaseVersion_Refusals`;
  - `TestBuild_ArchivesInAWorktreeWithTheDeclaredFiles`, `TestBuild_TheArchiveSignsFromTheSigningKeychain` (the `OTHER_CODE_SIGN_FLAGS` argv), `TestBuild_TheArchivesSignerIsTheIdentityTheCheckTried`, `TestBuild_ASignerOtherThanTheChecksFails`, `TestBuild_TheArchiveCarriesThePlainVersionAndTheBuildNumber`, `TestBuild_ATestBuildHasTheProjectsVersionANewNumberAndNoTag`, `TestBuild_AnArchiveUnlikeWhatPressAskedForFailsAndGoes`, `TestBuild_CloudSigningWithoutAdminAccessSaysSo`, `TestBuild_AV1ProjectArchivesTheCheckoutAndRefusesARef`, `TestBuild_ACheckoutChangedDuringTheArchiveFails`;
  - `TestExport_Options`, `TestExport_ApplesToolsComeFirstOnXcodebuildsPath`, `TestExport_ArchiveAndExportSignWithTheKeyAndMayUpdateProfiles`;
  - `TestKeep_IsPrunedAt30DaysAsAReleaseIs`;
  - `TestUpload_UploadsTheKeptArchiveThenWaitsUntilAppleHasProcessedIt`, `TestUpload_ApplesProcessingErrorsAreSaid`, `TestUpload_AnInvalidBuildWithNoReasonSaysWhereAppleGivesIt`, `TestUpload_AWaitThatRunsOutIsWaitingAndSaysHowToWaitAgain`, `TestUpload_AnAnswerThatDoesntComeIsAskedForAgain`, `TestUpload_AnUploadMadeAlreadyIsWaitedOnNotSentAgain`, `TestUpload_AFailedUploadSaysHowToFinishIt`, `TestUpload_DryRunUploadsAndWaitsOnNothing`, `TestUpload_AV2TagThatDoesntFitIsBuiltAgainInAWorktree`;
  - `TestFits_WhatDoesntFit`, `TestFits_ATaggedReleaseWithOnlyMintingSinceFits`.
- **Decisions:** §4.5. The archive's signer is checked by certificate SHA-1. The Swift package cache lives at `<cache>/<name>/packages`.

### R: press's own release files

- **press repo:**
  - `.press.toml` in schema 1 form (§2.7, the bootstrap file).
  - `release` and `.mint.toml`, made by `mint init`, never written by hand. Then follow `mint setup`'s guide. Read it with `mint setup`, then set only what differs from mint's defaults. `.mint.toml` gets exactly these keys under the header `mint init` writes:

```toml
diff_exclude = ['go.sum']

[release]
diff_exclude = [
    '.claude/**',
    '.agntc/**',
    'CLAUDE.md',
    'DESIGN.md',
    'docs/**',
    'scripts/**',
    'packaging/**',
    '**/*_test.go',
    '**/testdata/**',
    'internal/testguard/**',
    'internal/fakemac/**',
    'internal/smoke/**',
    'internal/runner/runnertest/**',
    'internal/asc/asctest/**',
    '.golangci.yml',
    '.press.toml',
    '.gitignore',
    'release',
]

[release.hooks]
# No CI builds a release: it happens on this Mac, before the irreversible
# tag and push. press check (preflight) fails in seconds where the signing
# keychain won't open or the App Store Connect key won't sign in. Before the
# tag: every gate (scripts/gated); the checkout's own press checks press's
# release (go run ./cmd/press check), so a press that can't handle its own
# release fails before it ships; the real-tools smoke test signs, notarises
# and packages a fixture with this checkout's press; then press prepare
# builds, signs, notarises and keeps press itself.
preflight = ['press check']
pre_tag = [
    'scripts/gated',
    'go run ./cmd/press check',
    'scripts/smoke',
    'press prepare',
]
# Uploads the kept archives and moves the formula on. mint only warns when
# it fails, so press upload <version>, run by hand, finishes the release.
post_release = ['press upload']
```

  - `packaging/homebrew/press.rb`, the schema 2 template used from 0.2.0: a plain download from the release (it began with stitch's `GitHubPrivateReleaseDownloadStrategy`, which slice P dropped), `desc "Builds, signs, notarises and ships a project's release on a Mac"`, `homepage "https://github.com/leeovery/press"`, `version "{{version}}"`, `license "MIT"`, `depends_on :macos`, `on_arm` and `on_intel` with `{{sha256_darwin_arm64}}` and `{{sha256_darwin_amd64}}`, `bin.install "press"`, and `test do assert_match "press version", shell_output("#{bin}/press --version") end`.
  - `CLAUDE.md`'s Releasing section (§6).
- **homebrew-tools:**
  - `Formula/press.rb`: the rendered template with `version "0.0.0"` and two sums of 64 zeros, as `Casks/spaceman.rb` was committed.
  - A `press` branch in `update-formula.yml`, a copy of stitch's: a version and two sums, checked, then the lines after each url. Also add press to its `git add` list and its unsupported-tool message.
  - The tap's `CLAUDE.md` entry for press.
- **kit-config, after phase 1's Apple commit lands:**
  - `macbook/home/.config/press/account.toml` (§2.2 with the real team, issuer and key ID) and `machine.toml` (§2.3 as written), beside `config.toml`, which the Python press still reads.
- **Depends on:** F1 for the press files. The kit-config part waits for phase 1's 4.1.4.
- **Tests:**
  - `go run ./cmd/press check` passes on press's checkout once H is in;
  - `mint release --dry-run` reads `.mint.toml`, so mint accepts the keys;
  - `scripts/write-formula-test` still passes, since T's tests and this branch don't interact.
- **Decisions:**
  - The bootstrap file is schema 1.
  - The `press` branch in `update-formula.yml` exists only until slice O.
  - Hooks run plain `press`, as every tool's do (decision 10).

### S: Real-tools smoke test

- **Scope:** `internal/smoke/smoke_test.go` and its fixtures (`//go:build smoke`, package `smoke_test`, no testguard), `internal/smoke/testdata/fixture/`, `scripts/smoke`, and the testguard source-guard exemption (one edit in `internal/testguard/source_test.go`).
- **The harness:**
  - It builds press into a temp folder with `go build -o $work/press ./cmd/press`.
  - It writes a config folder: the real `account.toml` copied, and a `machine.toml` with the real `[signing]` and `[fixes]` but `[folders]` in the temp folder.
  - It makes a fixture repo with `git init`, holding:
    - a Go module whose `cmd/smoke` prints `smoke version X`;
    - `scripts/app {dir} {version}`, which builds a tiny Go executable into `Smoke.app/Contents/MacOS/Smoke`, writes its `Info.plist` with `plutil`, and adds a helper `Contents/Helpers/smoke-helper` with an entitlements file;
    - a schema 2 `.press.toml` with the app and its inside helper, a go binary for both darwin chips, per-target tar.gz archives with checksums, and `[output.formula]` with a template.

    Its bundle IDs are `io.github.leeovery.press.smoke` and `.helper`.
  - Each test runs the built press as a process in the fixture, or calls press's packages with `runner.Exec` where noted.
- **`scripts/smoke`:** `go test -tags smoke -count=1 -timeout 60m -v ./internal/smoke/ "$@"`, outside any sandbox. It fails at once, saying why, off a Mac or without `~/.config/press/account.toml`.
- **Tests, run by default:**
  - `TestSmoke_CheckPasses`;
  - `TestSmoke_PrepareSignsNotarisesStaplesAndKeeps`;
  - `TestSmoke_TheKeptAppPassesGatekeeperQuarantined` (real `spctl`, judged without press's parser);
  - `TestSmoke_SignatureProblemsReadRealCodesign` (press's `codesign.Problems` on the signed binary finds none; on an ad-hoc signed copy it names the authority, team and timestamp);
  - `TestSmoke_BuildInfoReadsARealBinary` (GOOS, GOARCH, the fixture's commit, unmodified);
  - `TestSmoke_RosettaRunsTheAmd64Binary`;
  - `TestSmoke_TarIsReproducible` (the same stage tarred twice by `archive.Tar` gives the same sha256);
  - `TestSmoke_DevSigningWorksOffline` (`sign --dev` then `verify --dev` on a folder);
  - `TestSmoke_UploadDryRunRendersTheTap`.
- **Tests, opt-in:**
  - `TestSmoke_ARefusalShowsApplesLog`, with `SMOKE_REFUSAL=1`: it sends an unsigned copy to Apple;
  - `TestSmoke_TapDispatchRoundTrip`, with `SMOKE_TAP=1`: a real `write-formula` dispatch with `dry_run: true`, found by its title and watched to success, with nothing committed;
  - `TestSmoke_AppStoreCheckAndBuild`, with `SMOKE_APPSTORE=<repo>`, such as `~/Code/ferry`: `press check` and `press build` there, archive and export in a worktree with its declared files, the signer checked, nothing uploaded;
  - `TestSmoke_V1Sweep`, with `SMOKE_SWEEP=1`: `press build <v> v<v>` of each Developer ID project's latest tag (`SMOKE_PROJECTS`, by default `~/Code/{kit,mint,sitrep,spaceman,stitch,switchboard}`), from its schema 1 file, then the work folder cleared.
- **Depends on:** F2 to begin. It passes only once H is in.
- **Decisions:**
  - Smoke uses its own cache and log folders, never the real ones.
  - It never uploads to GitHub or App Store Connect.
  - Its notarisations are real and take minutes.

### H: Wiring and end-to-end

- **Scope:** the composition, tested through `cli.Run` on fakemac and asctest:
  - `TestPrepare_EachProjectEndToEnd`, a table over the eight schema 2 examples and the seven schema 1 files, checking exit 0, the kept files, and every command's argv in order;
  - `TestPrepare_AnEmbeddedAppEndToEnd`;
  - `TestUpload_EndToEndToTheTap` (schema 2 render and schema 1 patch);
  - `TestUpload_AppStoreEndToEnd`;
  - `TestStepsAlone_MakeWhatPrepareDoes`;
  - `TestRawErrors_EveryOutsideFailureIsSaidInPresssWords`: each tool failing in turn, the message always opening with what press was doing, as stitch's rawerrors test does;
  - `TestCLI_EveryVerbThroughTheRealDispatch`;
  - `TestHelp_PinnedText`.
- **Files:** test files in `internal/pipeline` and `internal/cli`, plus fixes anywhere, each named in the PR.
- **Depends on:** A, B, C, D, E.
- **Decisions:** none new. A fix that changes a decision in this plan comes back to the orchestrator first.

### J: Bootstrap release 0.1.0

This one is done by hand. The steps are in §6.

- **Depends on:**
  - H and S merged;
  - `scripts/gate` passing;
  - `scripts/smoke` passing at the MacBook and once over SSH, with `SMOKE_APPSTORE=~/Code/ferry`, `SMOKE_TAP=1` and `SMOKE_SWEEP=1` once;
  - R merged in all three repos;
  - building blocks (§9.8, BB1 to BB6) merged, and the real `account.toml`'s `[tap]` moved to `url` (BB6);
  - the README (Z) merged;
  - P done: the repository is public;
  - phase 1's Apple commit landed with the real key ID.

### K: kit-config moves to the formula

- **When (§9.9):** every project's schema 2 PR (M) and press's own (L) are written and proven, as no press releases a project once the Python press is gone but on schema 2. They merge straight after this commit's `kit apply`.
- **Scope, one kit-config commit:**
  - Declare `leeovery/tools/press` among the plain `[homebrew formulae]` in `macbook/declarations`: press's repo is public by then (slice P), so it needs no token.
  - Remove `macbook/home/bin/press`, `macbook/home/bin/__pycache__/press*`, `macbook/home/.local/share/press/press_test.py` (and its folder) and `macbook/home/.config/press/config.toml`.
  - Update every declaration comment that names the Python press's config.
  - Then run `kit apply`.
- **Check:**
  - `~/bin/press` is gone;
  - `command -v press` is `/opt/homebrew/bin/press`;
  - `press version` prints `press version 0.1.0`;
  - once M's and L's PRs are merged, `press check <version>` passes in every project;
  - `kit status` is clean;
  - the Mac mini is unaffected.
- **Depends on:** J, and M's and L's PRs ready.

### L: press 0.2.0 releases itself

- **Scope:**
  - press's `.press.toml` moves to schema 2 (§2.7), using `packaging/homebrew/press.rb`, picking `go-tool` and listing its bookkeeping.
  - `.mint.toml`'s hooks pass the version, as §9.4: `press check "$MINT_NEW_VERSION"` in preflight; in pre_tag `scripts/gated`, `go run ./cmd/press check "$MINT_NEW_VERSION"`, `scripts/smoke`, then `press run prepare "$MINT_NEW_VERSION"`; `press run publish "$MINT_NEW_VERSION"` in post_release.
  - This PR merges at K, with M's.
  - Release 0.2.0 with `./release`. The installed 0.1.0 releases it, and its tap block pushes the formula whole.
- **Check:**
  - the tap's commit "Update press formula to 0.2.0" is press's own push, made as this Mac's git user;
  - `brew upgrade press` installs 0.2.0;
  - its `press check` passes.
- **Depends on:** K.

### M: Each project to schema 2

- **Scope:** one PR per repo (kit, mint, sitrep, spaceman, stitch, switchboard, ferry):
  - `.press.toml` as §2.7, with its `process` and `bookkeeping`;
  - `.mint.toml`'s hooks as §9.4, each given the version;
  - `packaging/homebrew/<token>.rb`, copied from the tap's current file with the version and sums replaced by placeholders;
  - the comments in `.mint.toml` and `CLAUDE.md` that name the notary profile or the Python press's config.
- **The proof, in the PR:**
  - Each with the installed formula by its path, `/opt/homebrew/bin/press`, as `~/bin/press` shadows it until K (§9.9).
  - The template rendered with the tap file's own version and sums equals the tap file byte for byte: `press check` prints the tap line, and a one-off render compared with `diff`.
  - `press check <version>` passes, saying the process.
  - For a Developer ID project, `press build 0.0.0-check` passes.
  - For Ferry, `press archive` passes in a worktree with `Config/Local.xcconfig` copied in.
- **Depends on:** J. The repos run in parallel. Merged at K, as §9.9 says.

### N: tick and portal onto press

- **tick:** `.press.toml` (§2.7), `packaging/homebrew/tick.rb` from the tap's file, `.mint.toml` hooks as §9.4: `preflight = ['press check "$MINT_NEW_VERSION"']`, `pre_tag` keeping its gates and adding `'press run prepare "$MINT_NEW_VERSION"'`, `post_release = ['press run publish "$MINT_NEW_VERSION"']`. Remove `.github/workflows/release.yml` and `.goreleaser.yaml`. Delete the repo's `CICD_PAT` secret with `gh secret delete CICD_PAT -R leeovery/tick`.
- **portal:** `.press.toml` (§2.7), `packaging/homebrew/portal.rb`, `.mint.toml` hooks as above in place of `scripts/release-build` and `scripts/release-upload`. Remove `scripts/release-build`, `scripts/release-common` and `scripts/release-upload`, and their entries in `.mint.toml`'s `diff_exclude`.
- **Both:** the first release under press is signed and notarised, which they never were before.
- **Depends on:** L.

### O: Retire the old routes

- **Scope:**
  - In homebrew-tools, remove `write-formula.yml`, `scripts/write-formula`, `scripts/write-formula-test` and the test workflow that runs it: press pushes the tap's files itself (§9.6), and nothing sends to them once BB3 merges.
  - In `update-formula.yml`, remove the branches for kit, mint, switchboard, stitch, sitrep, spaceman, tick, portal and press. Keep bash-toolkit and stitch-bash, which press doesn't release.
  - Update the tap's `CLAUDE.md` and `README.md`.
  - Delete `CICD_PAT` from mint and switchboard with `gh secret delete CICD_PAT -R leeovery/<repo>` (decision 7).
- **Depends on:** the write-formula part on BB3 alone; the rest on M and N, once each tool has released through press.

### P: Clean up, then public

Lee, 26 Nov: press is public by its first release, so this comes before J. Lee, 30 Nov: press goes public only once its README is done, so after Z (§9.9). Its cleanup is done; what's left is going public.

- **Scope (Lee, 28 Nov, replacing the first scope):**
  - A new public repo takes `leeovery/press`, which the module path, the formula and the tap need. Its history starts at F1's commit, the Go press's first, and what came before is left out.
  - The old private repo is deleted, so the code, the notes and the history live in this one place: never a separate repo for notes (Lee).
  - The notes stay in press, cleaned, and nothing moves to kit-config: `docs/design/design.md`, `docs/design/phase-1*.md`, `docs/design/secrets-rename.md` and `tools/`. Every real value in them is replaced with a placeholder, in the files at HEAD and in every revision since F1's commit, by `git filter-repo --replace-text` and `--replace-message`. The mapping holds the real values, so it's kept outside the repo.
  - `scripts/personal-data-scan` then skips nothing but itself.
  - Add `LICENSE` (MIT).
  - `packaging/homebrew/press.rb` drops `GitHubPrivateReleaseDownloadStrategy` for a plain download. Check that the tap's bootstrap branch for press, in `update-formula`, needs no token either.
- **Going public is Lee's act,** on his word, once the scan passes on the rewritten history and the README is merged.
- **Depends on:** S merged, and Z.

### Z: README

- Write the README and docs following the readme-and-docs skill and the layout of Lee's other projects (decision 9). It describes press as building blocks (decision 11): the blocks, processes, `press run`, and the four files.
- **Repoint the messages that cite this plan** at the docs pages, once they're written: press shows these to its users, and the plan is no user's document.
  - `internal/pipeline/run.go`: `processOf`'s schema 1 and no-process refusals (§9.2);
  - `internal/pipeline/checks.go`: `checkConfig`'s schema 1 line (§9.2);
  - `internal/process/process.go`: `pick`'s missing `processes.toml` (§9.2);
  - `internal/release/tell.go`: `byHand`'s fix (§2.4, §2.6);
  - `internal/release/tapfile.go`: a template the commit lacks (§2.6);
  - `internal/tap/check.go`: a schema 1 token (§2.4); `internal/tap/patch.go`: a file that doesn't patch;
  - `internal/config/account.go`: the Python press's `config.toml`, and no `account.toml` (§2.2, §2.3).
- **Depends on:** building blocks (BB5 and BB6). It comes before P and J (§9.9), no longer last.

## 6. The bootstrap

Today's Python press can build, sign, notarise and tap a Go binary. So it releases the first Go press, and from then on the installed Go press releases the next version.

1. **Before:**
   - Phase 1's Apple commit (4.1.4) is on the MacBook with the real key ID, and the Python press notarises with the App Store Connect key.
   - R has put `account.toml` and `machine.toml` in `~/.config/press/` (kit apply), `Formula/press.rb` (0.0.0) and the `press` branch in the tap.
   - H and S are merged, and the gates and smoke pass.
   - Building blocks (§9) are merged, with BB6's `processes.toml` and `[tap]` in kit-config; the README is merged, and the repository is public.
2. **Release 0.1.0:** in `~/Code/press`, on a clean main, run `./release --set-version 0.1.0` (plain `./release` would bump the untagged repo to 0.0.1). The Python press is on `PATH`.
   - **preflight:** the Python `press check` reads the schema 1 `.press.toml`.
   - **pre_tag:**
     1. `scripts/gated`.
     2. `go run ./cmd/press check "$MINT_NEW_VERSION"`: Go press checks its own schema 1 config by its route, the Mac and the key, and that v0.1.0 is free. It reads no mint variable, so the hook passes the version (BB4).
     3. `scripts/smoke`.
     4. The Python `press prepare`, which builds press 0.1.0 for both chips in a worktree, signs it, notarises it and keeps it.
   - **then:** tag, push, and the GitHub release.
   - **post_release:** the Python `press upload` uploads the archives and checksums and dispatches `update-formula` with `tool=press`, which writes `Formula/press.rb` 0.1.0.
3. **Switch the Mac over:** slice K installs the formula and removes the Python press, and every project's schema 2 PR merges with it, press's own among them (§9.9).
4. **The first self-release:** slice L releases 0.2.0 with the installed Go press, on schema 2, through `press run prepare` and `press run publish`, its tap block pushing the formula.

**Recovery:**
- For one block or workflow, from a checkout at the fix: `go run ./cmd/press <command> [<args>]`, for example `go run ./cmd/press run publish 0.2.1`, or `go run ./cmd/press tap 0.2.1` for the tap alone.
- For a whole release with the checkout's press:

  ```
  go build -o "$TMPDIR/press-fix/press" ./cmd/press && PATH="$TMPDIR/press-fix:$PATH" ./release
  ```

  Mint's hooks inherit `PATH`, so every hook's `press` is the fix, and `.mint.toml` doesn't change.
- Before K, the Python press is still there as a fallback.

## 7. Risks, and what the smoke test must prove before any project moves

**Risks:**

| Risk | Answer |
|---|---|
| Notarising and the App Store API now depend on the new key and on Go's ES256 token. | Phase 1 lands first. The smoke test notarises for real and asks App Store Connect for an app with the Go-signed token. |
| Two presses read schema 1 for weeks. | Schema 1 is frozen in both: the Python press changes only for phase 1. Go press's tests read a copy of every real schema 1 file, and the smoke sweep builds each project's latest tag. |
| A template renders differently from the tap file, so the first release rewrites the formula. | Slice M's proof is a byte-for-byte render, and the workflow's dry run shows the diff. |
| The old and new workflows race to push. | One concurrency group; the push is rebased once. §9.6: press pushes itself, and a rejected push is redone from the fresh tip, up to 5 tries, never merging. |
| The dispatch payload is too large. | Rendered files are capped at 48 KB (stitch's is about 4 KB). §9.6: no dispatch, no cap. |
| The tap block pushes as this Mac's git user, so a missing name, a signing setting that asks, or a key that needs a passphrase stops it. | `press check`'s tap item reaches the tap first; `Exec` gives git no terminal, so a credential that would ask fails at once, saying so; every failure says `press tap <version>` finishes the release. |
| Between the switch (K) and a project's schema 2 merge, nothing releases it. | Every PR is written and proven before K, and merged in the same sitting (§9.9). |
| A version file listed whole would let a change to its other lines through. | A version file is listed with its line pattern (§9.5), so only that line may change, and only to the release's version. |
| `vcs.modified` is true where a build writes an untracked file git doesn't ignore. | Includes must be ignored (checked at check and build). A build writing other untracked files into the tree is a bug the check exposes. The sweep finds any on real projects. |
| A version check with a scratch home and plain PATH breaks a tool's output. | The sweep runs every real project's version check. |
| The App Store archive in a fresh worktree resolves Swift packages again, and must find the team. | `-clonedSourcePackagesDirPath` keeps a cache. `Config/Local.xcconfig` is declared. The smoke builds Ferry in a worktree. |
| A key-access dialog hangs a run over SSH. | The trial signing with a 30-second timeout is kept. The smoke runs once over SSH. |
| The formula downloads from GitHub. | The repo is public before J (slice P), so the formula needs no token. |
| `~/bin/press` shadows Homebrew's press. | Slice K checks the link is gone and `command -v press`. |
| testguard fails a passing run when the real config changes mid-run. | That's a known false failure, written in CLAUDE.md as switchboard's are. |

**What the smoke test must prove,** passing at the Mac and once over SSH, before slice J and before any project leaves the Python press:
1. The signing keychain unlocks from `APPLE_SIGNING_PASSWORD` and from the password file, and is first on the search list. Exactly one Developer ID identity of the team signs a trial copy with no dialog.
2. Press's parsing of real `codesign -dvv`, entitlements, `go version -m`, `lipo -archs`, `notarytool` JSON, `spctl` and `stapler` output matches what the tools print today.
3. A real submission with the App Store Connect key comes back Accepted. The app staples, and a quarantined copy passes Gatekeeper as "Notarized Developer ID".
4. tar archives are reproducible, and each kept archive unpacks to exactly the expected names with every part verifying.
5. The Rosetta version check of the amd64 binary passes.
6. `sign --dev` and `verify --dev` work offline, as sitrep's and spaceman's build scripts need.
7. A rendered formula passes `ruby -c`, and a real `write-formula` dispatch in dry-run mode is found by its title and ends in success. §9.6 replaces it: the tap block pushes a formula to a bare repository with the real git, and, with `SMOKE_TAP=1`, fetches the real tap and shows its diff, pushing nothing.
8. Against Ferry, `press check` asks App Store Connect with the Go-signed token. `press build` archives in a worktree with `Config/Local.xcconfig`, and the archive's signing certificate is the identity the check tried.
9. The schema 1 sweep builds the latest tag of kit, mint, sitrep, spaceman, stitch and switchboard from their schema 1 files, every version check passing.

## 8. Amendments made during the build

- **§4.6, the tap workflow (26 Nov, after two rounds of review of slice T):**
  - `write-formula.yml` has **no concurrency group**. GitHub keeps one pending run per group, and a third dispatch cancels the waiting one, so a release could silently not reach the tap.
  - Checkout takes `ref: main`, and the script fetches and resets to main's tip before every check and write.
  - A rejected push (non-fast-forward only) is redone from the fresh tip, up to 5 tries with a jittered backoff.
  - It refuses a version older than the tap's file holds (`sort -V`), so runs finishing out of order can't go back a version.
  - It refuses when the tool's file already exists in the other folder (formula against cask).
- **Slice D must handle these:** a refusal "holds X, newer than Y" means the release was **superseded**. press reports it as that, not as a broken release.
- **Accepted, with the reason:**
  - **Two sends of the same version with different content can race,** and the last push wins. It needs a resend overlapping a still-queued original. The worst case is a checksum failure at install time, fixed by sending again.
  - **`update-formula.yml` has no downgrade guard.** A tool sent through both workflows could go back a version. Slice M moves each project in one step, so no tool goes through both.
- **§1.5 and §0, the error's last line (26 Nov, F1, after review):** press prints `press: <what's wrong>`, then `fix: <how to put it right>` on a line of its own when the error has a fix, as go-errors' errors-as-output prescribes. So the last line is `fix: …` when there's a fix, and `press: …` otherwise.
- **F1's calls where the house Go skills overrode this plan** are in F1's commit messages and `CLAUDE.md`: `testguard.Main(m)` with no `os.Exit`, enum names carrying their type, `Finder` in `runner`, `WithLog` returning a concrete type, `Process.Zone` (not `Local`), and the runner withholding named variables from children.
- **Slice R (26 Nov, after review):**
  - `machine.toml`'s `fixes.app_store_connect` carries the live wording (which 1Password item and field hold the key, and how to make a new one), not §2.3's shorter line.
  - The formula's test asserts `press version #{version}`.
  - `tools/**` joins `[release].diff_exclude`.
  - `scripts/smoke` (slice S) must leave nothing in the tree that git doesn't ignore, because `press prepare` runs straight after it.
- **Before J, the repository is public** (slice P), so `brew install leeovery/tools/press` needs no token.
- **Slice P adds a LICENSE (MIT).** The formula already says MIT.
- **Slice P's scope (28 Nov, Lee's call):** press goes public as a new repo, `leeovery/press`, whose history starts at F1's commit, the Go press's first; the old private repo is deleted, so the code, the notes and the history live in one place. The notes stay in the public repo, cleaned: every real value is a placeholder in every revision since then. The first scope's move of the notes to kit-config, and its scrub of the Python press's history in this repo, no longer apply.
- **Outside this work, parked:** `update-formula.yml`'s bash-toolkit branch splices `client_payload` values straight into its script, not through `env:`.
- **Slice F2 (26 Nov), corrections the build found:**
  - §4.1's stub text would read "press: press: …". The stubs say `"devid.Build isn't built yet"`.
  - §4.2: keychain, Developer ID, trial signing and notary apply to Developer ID projects, or to no project. E's `CheckMac` says the keychain lines for the App Store.
  - §3.1's `work.Folder` gains Submit, Stage and Unpacked, which §4.7 and `DropBuilt` need.
  - Slice A's refusal tests, and its HEAD-moving and checkout-changing tests, test F2's `tree.go`. F2 pins them as `TestTree_*`.
  - F2 writes the stub `appstore/version.go`, which E owns and pipeline calls.
  - V1 and V2 also differ in `WorktreeInclude` and `BuildInCheckout` for an App Store project.
  - D adds tap's `RunTitle`, `File` and `MaxRendered`; F2 has no stubs for them.
  - Where the skills overrule the plan:
    - `IsRelease` and `IsMarketing` are functions;
    - `Fill` and `FillShell`;
    - enum constants carry their type's name;
    - `Check` and `Prepare` take no bool, and rebuild is a `job.StepFunc`;
    - `Job` has no `State`;
    - `CheckItem.Run` returns `[]job.Finding`;
    - JSON uses `encoding/json/v2`.
- **For slice B:** fakemac's `codesign -d --entitlements` must print the plist laid out differently from the source file, as the real tool does, so only a comparison through `plutil -convert xml1` on both sides passes.
- **fakemac's codesign is bounded (26 Nov, after four rounds of review):**
  - It never accepts what the real tool refuses on the shapes press ships, and it says "fakemac doesn't model …" for anything else.
  - **Slice S's fixture must hold every shape press ships:**
    - an app with a nested helper app in `Contents/Helpers`, as sitrep has;
    - a helper CLI under `Contents/Resources`;
    - a framework;
    - a relative link to code.
  - S signs that fixture with the checkout's press, then checks it with the real `codesign --verify --strict --deep`, `spctl` and notarisation. Any divergence the fake leaves is caught there before a release.
- **Wave 2's reviews (26 Nov), what changes the plan:**
  - **A:** an empty `GOAMD64=` (or `GOARM64`, `GOEXPERIMENT`, `GOFIPS140`) doesn't clear what `go env -w` set, so §4.3's "emptied" doesn't hold. `CheckGoflags` asks for all five and refuses any that's set; `checkSettings` refuses a `GOEXPERIMENT` or `GOFIPS140` line and a level other than `GOAMD64=v1` or `GOARM64=v8.0`. `GOTOOLCHAIN` stays accepted: a project's go.mod may name a newer toolchain.
  - **C:** the tar flags gain `--options gzip:!timestamp`, so the same stage makes the same archive. The root-name check reads the archive's listing (`tar -tzf`, `zipinfo -1`), because unpacking folds `._` files back into xattrs.
  - **D:** `MaxRendered` is 48,000, not `48 << 10`: 48 KiB base64'd is 65,536 characters, past GitHub's 65,535. The version line must read exactly `  version "<v>"`, as the workflow's `grep -qxF` checks it.
  - **A dry run writes no `tap.json`** (§1.2). It prints the rendered file; the smoke test reads it from there.
  - **`scripts/gate` vets and lints the smoke tag** (`go vet -tags smoke`, `golangci-lint run --build-tags smoke`), so a change can't break the smoke files unseen.
- **Slice S's fix round runs once A to D have merged**, so it can use their packages:
  - The ad-hoc refusal test matches only press's own lines: its temp folder's name holds "authority" and "team".
  - Read the dry run's rendered file from its output. The tap round trip builds the payload with `tap.Payload`, refuses any event but `write-formula`, and asserts the run's title is `tap.RunTitle`'s.
  - The real tools prove the bare darwin binaries notarised (`codesign --verify --check-notarization -R=notarized`). The dev-signing test checks every part, not just the app.
  - The fixture gains a zip of the app and an embedded app. A part with no entitlements is checked to have none. The formula's sums are tied to their chips, and the expected names are literals.
  - The App Store signer is checked with `codesign -d --extract-certificates` against `security find-identity`.
  - Worktrees in real repos are cleared with press's own clear. `scripts/smoke` traps INT and TERM, and the sweep gets its own run, so a timeout can't strand them.
  - The password paths fail rather than skip, unless told to skip. The harness's own commands don't get the password. `GH_REPO` and `GH_HOST` are dropped. The sweep's tag sort skips pre-releases.
  - The three package tests (`codesign.Problems`, `gobuild.ReadInfo`, `archive.Tar` reproducible) are added.
- **Slice D, what the build settled (26 Nov):**
  - `press check` on a schema 1 project reads the tap's file through gh and patches it, to catch an unpatchable shape before the tag. So that check needs GitHub, and a schema 1 project whose tap holds no file for it fails check rather than the tap step after the upload. terrace is one today.
  - A dry run never asks GitHub for the latest release: it says "Would send … if <tag> is the latest release". A schema 1 dry run may read the tap's file, a read that sends nothing. A kept archive missing in a dry run is `<sha256>`.
  - Before the tag, press refuses what the workflow refuses after the upload: the version line, the class or cask line, the token rule (a token's class must start with a letter), an unused Mac sum, and the size cap. A linux sum may go unused, as tick's formula covers darwin alone. No `ruby -c`.
  - Every failure and every interrupt after the upload says the release is uploaded and how to finish. Upload must pass Tell's error through unwrapped, or `Execute` loses the interrupt's words.
- **Slice B, what the build settled (26 Nov):**
  - §1.4's "running the same command again picks it up" doesn't hold for notarising: exit 4 names `xcrun notarytool wait <id>`, and running press again sends a new submission, as the Python press did.
  - `press verify` of a folder holding none of the parts `.press.toml` lists fails, where the Python press passed: a verify of nothing isn't a pass.
  - A part that wasn't built (no regular file, or an app folder with no `Contents/Info.plist`) is refused before anything is signed. The key-dialog fix is given only for codesign's errSecInternalComponent, which also means the keychain locked again.
  - "Already signed" judges the identity by its certificate's name, as the Python press does. Notarising catches a revoked certificate. The App Store's leaf-SHA-1 reader moves into `codesign` once both are on main, for this to use.
  - `security unlock-keychain` accepts a wrong password on a keychain that's already unlocked (measured on the Mac mini). So `press check` can't prove `APPLE_SIGNING_PASSWORD` while the signing keychain is unlocked, and a wrong one shows only once it locks again. fakemac models this. kit's apple-signing step has the same gap, parked.
- **Slice S, what the build settled (26 Nov):**
  - The cleanup is bounded. Every run records `(repo, smoke folder)` in `<git common dir>/press/smoke-worktrees` before it runs press in a repo. Each run's start, and `scripts/smoke --clean`, clears what's recorded. So whatever an interrupted run's traps miss, the next run removes.
  - The traps (EXIT, HUP, INT, TERM) do the following, in order:
    1. stop the press runs built in the smoke folder (TERM, then KILL after 15 s);
    2. remove the run's own worktrees, by path;
    3. forget one whose folder has gone, by its own admin folder alone.

    They never run a bare `git worktree prune` in another repo. Press's own `WorktreeRemove` still does: parked.
  - The password tests lock the signing keychain first, refusing the login keychain, and say that they locked it. So no release should run beside the smoke test.
  - The App Store test reads `work/dist/<name>.xcarchive` and the `.ipa` there, so it can pass only once the App Store slice is on main.
- **Slice E, what the build settled (26 Nov):**
  - **The upload decision is bounded:** exact on the four states Apple documents an upload in, and failing safe on any other. Before sending, press reads the uploads listed for the version, build number and platform:
    - COMPLETE or PROCESSING: press waits on that upload and sends nothing;
    - any other state: press refuses and sends nothing;
    - FAILED alone: press refuses with the command for a new build number;
    - anything else: press sends.
  - **The wait follows one named set on each path:**
    - after a send: uploads new since the listing, or whose state has changed;
    - where Apple had it: that upload, by ID;
    - where Xcode recorded the upload: the same decision first, then as after a send. If nothing is ever found, the fix adds the new-build-number command.
  - **"Already has this number" is read in four wordings:** ITMS-4238 and 90189, 90062, and the 409 from Xcode 15 on.
  - **Build numbers are stamped in UTC,** so they never repeat or fall as the clocks go back.
  - **The platform comes from the archived app's `DTPlatformName`,** since a kept archive has no build settings at upload. `xcode.Archive` still archives for iOS alone.
  - **A test build under a released version replaces that version's kept archive.** No lock is held while uploading.
  - **The leaf-SHA-1 reader** moves from the App Store code into `codesign`, for "already signed", in a later change.
- **Slice H, what the build settled (26 Nov):**
  - **git runs with `LC_ALL=C`,** and git alone. Homebrew's git speaks the user's language otherwise, which defeats every answer press reads in its words.
  - **`Show` reads no words:**
    1. it resolves the ref to a commit with the quiet verify;
    2. it tests `<sha>:<path>` with `rev-parse -q --verify`, whose exit 1 means not held;
    3. it shows the file.

    A warning first, such as an ambiguous refname, can't break it. `ChangedBeyond` reads `diff -z`.
  - **An outside failure is an answer only where named:**
    - `codesign --verify` before signing;
    - `gh run list` and `gh run view` after the dispatch;
    - `git worktree remove`;
    - `gh release view` (`ReleaseExists`, as the Python press did; a gh that isn't signed in reads as no release);
    - the secret `unlock-keychain`.

    Every other failure carries press's words, then the tool's own. The raw-errors test pins it, call by call.
  - **"Already signed as asked" compares the leaf certificate's SHA-1 with the identity's.** A part signed by a renewed certificate is said apart, with both SHA-1s.
  - **`WorktreeRemove` never runs `git worktree prune`.** It removes by path. Where git can't, it forgets only the note whose `gitdir`, relative or not and with links resolved, names its folder.
- **The release review, before 0.1.0 (26 Nov):**
  - **Upload never replaces a published build, judged by its bytes.** It reads what the release lists, each asset's size and state, before anything else, then downloads and sums every listed asset press would upload, archives and checksums alike. Size alone judged nothing: a build made again is often the same size with other bytes. Then:
    - **an asset listed in a state but `uploaded`:** an upload never finished. Refused before anything, naming it, with the fix `gh release delete-asset <tag> <name>`, then `press upload <v>`;
    - **every asset listed:** nothing is built or uploaded. Each archive's sha256 must be its line in the checksums asset, where the project ships one, or press refuses, naming the archive, so an archive cut short by an earlier upload is caught on the rerun. Where something is kept and differs, press says so. The tap is told the sha256 of the archives as downloaded, never the checksums file's lines on trust. With nothing kept, the dispatch is kept in `<version>.served`, never a folder named as a kept release;
    - **nothing kept fits, and anything listed:** refused before building, naming what's listed, with the delete commands, then `press upload <v>`. A build made again is signed, timestamped and notarised anew, so it can't be the bytes published;
    - **some listed, what's kept fits:** each listed asset's sha256 must be the kept file's, or press refuses, naming it. Only the missing ones go up, then the listing is read again: every asset `uploaded`, at the size kept;
    - **none listed:** as before, built again where nothing kept fits.

    No upload passes `--clobber`, and a dry run says what the real run would do in each case. A project with no checksums file has nothing of the release's own to judge a fully listed archive by: it's judged against what's kept, where something is, and only said.
  - **A download names its asset as itself.** `gh release download --pattern` takes a glob, matched with Go's `filepath.Match` (gh's `matchAny`), so the name goes with `*`, `?`, `[` and `\` escaped.
  - **mint's notes file is no change.** mint leaves `--notes-file` out of its clean gate and its pre_tag commit (`:(top,literal,exclude)<path>`) and gives it to hooks as `MINT_NOTES_FILE`. Where that names a path in the checkout, press leaves it out of the checkout check and the unmoved check the same way.
  - **A newer latest release leaves the tap, with no wait.** Under mint, a latest release older than the tag is asked again, then fails with "once GitHub names <tag> the latest, send it". One newer never becomes older, so press says so at once, as by hand, and the tap stays on it.
  - **`press check` reads the project from HEAD,** the config and the template alike, as a release builds HEAD, and its config line names the commit. It read the config from the working tree and the template from HEAD, so a config being edited was checked against a template it would never ship with. A working tree that differs fails the checkout item all the same.
  - **The keychain's password goes on stdin, not the command line.** `security unlock-keychain <keychain>`, with no `-p` and no terminal, as `Exec`'s session gives none, reads it from stdin: right exits 0, wrong or empty exits 51, a trailing newline or none alike (measured on a throwaway keychain on the Mac mini, macOS 26.5.1; `create-keychain` left the search list alone). So it rides in `Input`, never logged, and the command stays secret.
- **Intel binaries aren't run (28 Nov, Lee's call):** the Mac Studio has no Rosetta, which has no uninstaller and loses Apple's full support after macOS 27, so press stops needing it. It still builds darwin/amd64, but runs only the Mac binary built for this Mac's chip for its version. That run proves the version stamp of that binary alone: go records no `-ldflags` under `-trimpath` (go.dev/issue/52372), so a `binary.build` stamping another version for `{arch}=amd64` or linux alone isn't caught. Every other binary, Intel's and linux's alike, isn't run:
  - a Mac binary's chip is checked by `lipo -archs`. An `other` binary has no build info, so one not built for this Mac's chip is checked by its chip alone;
  - a go binary's build info names its own target, `binary.tags` and `binary.cgo`, and at the build the release's commit, unmodified, as every go binary's must;
  - and at the build every go binary must match the run binary's, or the first built's where none is for this Mac's chip: its main package, its Go toolchain, and `-buildmode`, `-compiler`, `-gcflags`, `-asmflags`, `-pgo`, `-race`, `-msan`, `-asan`, `-tags`, `-trimpath` and `DefaultGODEBUG`. GOOS, GOARCH, a chip's level, `-ldflags`, and CC, CXX and the `CGO_` flags may differ by target, so aren't compared.

  The Rosetta and Intel-Mac refusals go, with the `arch -x86_64 /usr/bin/true` probe. A project with no Mac target for this Mac's chip runs nothing, as a linux-only one did. The smoke test's Rosetta run becomes a check that a real `press prepare` ran no Intel binary, read its chip and build info itself, and that it passes lipo and matches the native binary's build info.

## 9. Building blocks (decision 11)

Lee, 30 Nov: press is building blocks, config-driven even in its process, and knows no release tool (`docs/design/design.md` decision 11). This section builds that on the press of §1 to §8. Where it differs from them, it wins, and they're marked where they change. It comes before the README, going public and 0.1.0 (§9.9).

### 9.1 What goes, and what stays

**Goes:**
- **The verbs `prepare` and `upload`,** and with them `pipeline.Plan`'s two fixed tables, `pipeline.Prepare` and `pipeline.Upload`. `press run <workflow> <version>` and the blocks take their place (§9.4).
- **Every read of a `MINT_*` variable.** None is schema 1's own: each is on every path, and schema 1 projects take them today as schema 2 ones do.
  - `version.Resolve` reads `MINT_NEW_VERSION` for the version and `MINT_VERSION_TAG` for the tag, for `check`, `prepare` and `upload`, and through `appstore.ReleaseVersion`.
  - `cli`'s job sets `UnderMint` from `MINT_NEW_VERSION`, by which the tap asks GitHub for the latest release 5 times rather than once.
  - `cli`'s job has the repository leave `MINT_NOTES_FILE` out of the clean check and the unmoved check (`gitrepo.Repo.LeaveOut`).
  - The help, `version.Check`'s fix and `appstore`'s no-version fix name `MINT_NEW_VERSION`.
- **mint's files:** `internal/mintcfg` (`.mint.toml`'s `version_file` and `version_pattern`, `Unversioned`) and `gitrepo.BookkeepingOnly`, which read the tag's `.mint.toml` and allowed `CHANGELOG.md`, `.mint.toml` and the version file's version line between the build and the tag. The project's own list replaces them (§9.5).
- **The tap's dispatch,** whole:
  - `github`'s `Dispatch`, `Runs`, `RunState`, `FailedLog`, `Contents`, `Readable` and `Latest`;
  - `tap`'s `Payload`, `NewDispatch`, `RunTitle`, `MaxRendered` and its 48,000-byte cap, which only a dispatch needed;
  - `release`'s teller: finding the run, watching it, and reading a superseded release from its log;
  - fakemac's `gh_tap.go`;
  - `account.toml`'s `tap.repo`, `tap.workflow` and `tap.event`, and `[output.formula]` and `[output.cask]`'s `repo`;
  - exit 4 for the tap's run. Exit 4 stays for Apple's notarising and processing.
- **The tap's workflows,** once nothing sends to them (slice O): `write-formula.yml` with `scripts/write-formula` and its test, and `update-formula.yml`'s branches for the tools press releases.

**Stays:**
- Every block's own code: `devid`, `appstore`, `archive`, `codesign`, `notary`, `gatekeeper`, `keychain`, `work`, the worktree build, and `release`'s fits, rebuild and never-replace rules.
- `tap.Render`, its checks of a rendered file, and `tap.Patch` for a schema 1 tag's file.
- testguard still clears `MINT_*` before the tests: it keeps them from a mint shell's environment, and reads nothing.
- **Schema 1,** read and translated as §2.5 says, frozen. It has no process, so `press run` refuses it (§9.4), but every block run alone takes it, as `press sign --dev <folder>` in sitrep's and spaceman's build scripts and the smoke test's sweep need, and a rebuild of an old tag reads it. `press check` checks it by its route, as today, but for the tap, which the Python press tells.

### 9.2 The config

#### processes.toml

`~/.config/press/processes.toml`, or `$PRESS_CONFIG_DIR/processes.toml`, beside `account.toml`. The same on every Mac, and kit-config holds it.

```toml
# press's processes: named sets of workflows, each an ordered list of
# blocks. A project picks one by name in its .press.toml.
schema = 2

# A command-line tool: built, signed, notarised and kept before the tag;
# put on the GitHub release and the tap's formula after it.
[go-tool]
prepare = ["build", "sign", "notarise", "staple", "verify", "package", "sum", "keep"]
publish = ["github-release", "tap"]

# A Mac app shipped as a cask: the same blocks today, apart so either can
# change alone.
[mac-app]
prepare = ["build", "sign", "notarise", "staple", "verify", "package", "sum", "keep"]
publish = ["github-release", "tap"]

# An iOS app: archived and kept before the tag, sent to TestFlight after it.
[ios-app]
prepare = ["archive", "keep"]
publish = ["testflight"]
```

| Key | Type | Rule |
|---|---|---|
| `schema` | integer | required, `2` |
| `[<process>]` | table | the process's name, `^[a-z0-9][a-z0-9-]*$` |
| `<process>.<workflow>` | list of strings | the workflow's name, `^[a-z0-9][a-z0-9-]*$`; at least one block; each a block press has (§9.3), once |

- The file is optional. A project that names a process fails without it, exit 3: "<project>'s .press.toml names process go-tool, and ~/.config/press has no processes.toml".
- A process the project names that the file lacks fails, exit 3: "~/.config/press/processes.toml has no process go-tool, which <project>'s .press.toml names", with the fix naming the processes it has.
- Unknown keys are refused, as in every file press reads. Order rules (§9.3) are checked once a project picks the process, since some depend on what it builds.
- **Call:** a process holds blocks alone. Nothing in it says what's built, so one process serves every project of its kind.

#### .press.toml, schema 2, redefined

Schema 2 changes in place: no project uses it yet. Its keys from §2.4 stay, but `[output.formula]` and `[output.cask]` lose `repo` (the account's `[tap]` says where the tap is). These are added:

| Key | Type | Default | Rule |
|---|---|---|---|
| `process` | string | none | names a process in `processes.toml`; not with `[workflows]` |
| `[workflows]` | table of lists | none | `<workflow> = [<block>, …]`, as in `processes.toml`; not with `process` |
| `tag` | string | `"v{version}"` | the release's tag: `{version}` exactly once, every other character among `A-Za-z0-9._/-` |
| `bookkeeping` | list of entries | `[]` | the files a release may change between the build and the tag (§9.5). Each entry is a path, which may change whole, or `{ path = "…", line = "…" }`, whose file may change only on the lines `line` matches. Each path relative, inside the repo, free of `..` and globs, listed once, and never `.press.toml`; a `line` holds `{version}` exactly once, on one line, with text beside it, and names a file, not a folder. |

```toml
# How press builds and ships the project. Its process is the user's
# go-tool (processes.toml); the version comes on the command line, as
# press run prepare 1.2.3.
schema = 2
name = "example"
process = "go-tool"

# The release's tag: v1.2.3.
tag = "v{version}"

# What the release tool commits between the build and the tag. A tag that
# changes nothing else publishes the kept build; anything else is built
# again from the tag. The version file may change on its version line alone.
bookkeeping = [
  "CHANGELOG.md",
  ".mint.toml",
  { path = "internal/buildinfo/version.go", line = 'const Version = "{version}"' },
]

[binary]
kind = "go"
identifier = "com.example.tool"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -trimpath -ldflags "-s -w -X main.version={version}" -o {out} ./cmd/example'
version = "example version {version}"

[package]
name = "example_{version}_{os}_{arch}.tar.gz"
checksums = "example_{version}_checksums.txt"

[output.formula]
```

A project writing its own lists, in place of `process`:

```toml
[workflows]
prepare = ["build", "sign", "notarise", "staple", "verify", "package", "sum", "keep"]
publish = ["github-release"]
```

Rules, each refused with exit 3 and its file and key named:
- **`process` or `[workflows]`, never both.**
  - **Call:** a project takes a process whole or writes its own. One that overrides a single workflow of a named process would read as two files at once, and `press check` couldn't say simply where it came from.
- **Neither is allowed.** Such a project has no process: every block runs alone, and `press check` says `process  none: press run has nothing to run`.
- **A formula or cask output** needs a workflow holding `tap`, and `tap` needs one of them. An output nothing ships is a mistake, not a choice.
- **The name `taps`** is refused: `<cache>/taps` holds the taps' clones (§9.6).

#### account.toml's [tap]

```toml
[tap]
# The Homebrew tap the tap block pushes a formula or cask to. press keeps
# its own clone of it in the cache, and pushes as this Mac's git does.
url = "git@github.com:example/homebrew-tap.git"
# Where each file lives in the tap. {token} is the output's token.
# formula = "Formula/{token}.rb"
# cask = "Casks/{token}.rb"
```

| Key | Type | Default | Rule |
|---|---|---|---|
| `tap.url` | string | required if `[tap]` is there | a URL git clones: `git@<host>:<path>`, `ssh://`, `https://`, or an absolute path, as the smoke test's bare repo is |
| `tap.formula` | string | `"Formula/{token}.rb"` | a path in the tap, relative, free of `..`, with `{token}` exactly once |
| `tap.cask` | string | `"Casks/{token}.rb"` | as `tap.formula` |

- `[tap]` is optional. A project whose process holds `tap` fails `check` and the block without it, saying what to add.
- The tap's clone is `<cache>/taps/<tap>`, `<tap>` being the URL's last part without `.git`, as `homebrew-tap`.

#### Where a run reads each

- **The process, the tag pattern and the bookkeeping the clean check leaves out** come from the config of the commit the run starts from: HEAD's, or the ref's for a build of a ref, as `press check` and a build read it today.
- **What a release built and ships, and the bookkeeping its tag may change,** come from the tag's config where the tag holds one, else HEAD's, as today's upload reads them. A schema 1 tag lists no bookkeeping, so a kept build of it fits only a tag that changes nothing since.
- **A rebuild of a tag** runs the blocks of HEAD's process (§9.3, the build workflow) on the tag's config. The process says how this Mac releases now; the tag says what the release is.

### 9.3 The blocks

| Block | Route | Takes | Makes | Today's code |
|---|---|---|---|---|
| `build` | Developer ID | the version, the commit (HEAD or the ref) and its config, `worktree_include` | the worktree; the apps and binaries in `work/out`, checked; `state.json` | `pipeline/tree.go` and `devid.Build` with `devid.Embed`: today's build step on the Developer ID route |
| `sign` | Developer ID | what's built, or a folder | each part signed; `notarised` emptied | `devid.Sign`, `devid.SignFolder` |
| `notarise` | Developer ID | the signed parts | Apple's acceptance; `notarised` set | `devid.Notarise` |
| `staple` | Developer ID | the notarised apps | each shipped app stapled | `devid.Staple` |
| `verify` | Developer ID | what's built, or a folder | nothing: it fails on what's wrong | `devid.Verify`, `devid.VerifyFolder` |
| `package` | Developer ID | the signed parts | the archives in `dist`, checked unpacked | `devid.Package` |
| `sum` | Developer ID | the archives | the checksums file, or a `.sha256` each | `devid.Sum` |
| `keep` | both | `dist` | `<cache>/<name>/<version>`, with `commit`, `notarised`, `included` and `built-by`; old releases pruned | `devid.Keep` and `appstore.Keep`, by route |
| `archive` | App Store | the version (or the project's own, for a test build), the commit, `worktree_include` | the `.xcarchive` and `.ipa` in `dist`, the signer checked | `appstore.Build`: today's build step on the App Store route |
| `github-release` | Developer ID | the version, the tag, what's kept (§9.5) | the archives and sums on the tag's GitHub release; the sums as published, for `tap` | `release.Upload`, without telling the tap |
| `tap` | Developer ID | the version, the sums `github-release` published or, alone, those of what the tag's GitHub release serves, the template from the release's commit | the tap's file, pushed (§9.6) | `release.Tell`, rewritten; `tap.Render`, `tap.Patch` |
| `testflight` | App Store | the version, the tag, the kept archive (§9.5) | the build uploaded, and processed by Apple | `appstore.Upload` |

**Where a block splits or merges what's there:**
- Today's `build` splits by route: `build` is Developer ID's, `archive` the App Store's. `press build` on an App Store project fails, pointing to `press archive`.
- `upload` splits three ways: `github-release` and `tap` on the Developer ID route, `testflight` on the App Store's. `release.Upload` no longer calls the tap.
- `keep` merges the two routes' keeps into one block. **Call:** Lee's list puts `keep` with Developer ID, but an App Store release is kept between its archive and its upload just the same, so the block serves both, dispatching on the route as the code does today.
- `prepare` becomes a workflow of the user's, and `check`'s items follow the blocks a process holds (below).

**Order rules,** checked when a project's process is resolved, each refused with exit 3, naming the file, the workflow and the block:
1. **Each block once in a workflow,** and each of the project's route: `archive` and `testflight` only on an App Store project; `build`, `sign`, `notarise`, `staple`, `verify`, `package`, `sum`, `github-release` and `tap` only on a Developer ID one; `keep` on either.
2. **Blocks keep their chain's order,** any of them left out:
   - Developer ID: `build`, `sign`, `notarise`, `staple`, `verify`, `package`, `sum`, `keep`, `github-release`, `tap`;
   - App Store: `archive`, `keep`, `testflight`.

   So no notarise before sign, no publishing before keep, no tap before the release it points at.
3. **A workflow that builds** (it holds `build` or `archive`) **publishes nothing, and holds everything its blocks need,** each before it. It runs before the tag, and a publishing block after it, as the release tool tags between them, so `github-release`, `tap` and `testflight` go in a workflow of their own, run after the tag. What it needs:

   | Block | Needs |
   |---|---|
   | `sign` | `build` |
   | `notarise` | `sign` |
   | `staple` | `notarise` |
   | `verify` | `sign`; `staple` where an app ships |
   | `package` | `sign`; `staple` where an app ships |
   | `sum` | `package` |
   | `keep` | `sum` and, where anything is notarised (`Project.NeedsNotarising`), `notarise`; on the App Store route, `archive` |

   A workflow that doesn't build works on what's built or kept, as each block run alone does, and only rules 1 and 2 apply to it.
4. **A process that publishes** (any workflow holds `github-release`, `tap` or `testflight`) **has exactly one workflow that builds and keeps:** the **build workflow**, which press runs again from a tag whose kept build doesn't fit (§9.5). Before it does, rule 3 is checked again against the tag's config, which may ask more of it than HEAD's (an app to staple where HEAD ships none); where it fails, press builds nothing, and says to build the tag with its blocks alone.
5. **Outputs and blocks agree:** `tap` needs a formula or cask output, and a formula or cask output needs `tap` (§9.2).

**Check items follow the blocks.** `press check` runs the items of every block of the process, once each. `press run` runs items quietly before its first block: for the build workflow (rule 4), those of every block of the process, as it's the last command before the tag, so a missing `[tap]`, a template that won't fill or an origin off GitHub stops the release before it's tagged; for any other workflow, those of its own blocks. `build` and `archive` alone run their own; the other blocks alone, on what's built or kept or in a folder, and the publishing blocks alone, run none. A rebuild runs those of the build workflow:

| Item | Applies |
|---|---|
| tools on PATH | `git` in a project; then each block's own: `build` `go` (a go binary) or `lipo` (an other); `sign` `codesign` and `security`; `notarise` and `staple` `xcrun`; `verify` `codesign`, `xcrun`, `spctl`, `xattr` and `ditto`; `package` `tar`, `ditto` and `plutil`; `github-release` and `tap` `gh`; `archive` `xcodebuild`, `xcrun`, `security`, `codesign` and `plutil`; `testflight` `xcodebuild` and `plutil` |
| keychain, Developer ID, trial signing | `sign`, and `build` where an app is embedded, as the build signs it |
| notary sign-in | `notarise` |
| App Store Mac | `archive` |
| GOFLAGS | `build`, with a go binary |
| config | in a project, with the process lines below |
| App Store app | `archive`, `testflight` |
| checkout | a process that builds: clean but for the bookkeeping, and the tag free |
| worktree files | `build` or `archive`, with `worktree_include` given |
| github | `github-release`, and `tap`, which reads what the release serves, but not of a pre-release: `origin` names a GitHub repository (§9.7) |
| tap | `tap`: the tap answers, and the template fills (§9.6); a pre-release, which the tap isn't told of, asks nothing of it |

- Outside a project, `press check` checks the Mac as today: the tools, the keychain, the Developer ID identity, the trial signing and the notary sign-in.
- A schema 1 project, with no process, is checked by its route as today, but for the tap item.
- A schema 2 project with no process gets `git`, and the config, checkout and worktree items alone.

### 9.4 The commands

| Command | Arguments | Does |
|---|---|---|
| `press check` | `[<version>]` | Checks the Mac and, in a project, its config, its process and its checkout, with the items of every block its process holds. It changes nothing. |
| `press run` | `<workflow> <version> [<ref>] [--dry-run]` | Runs a workflow of the project's process, its blocks in order. |
| `press build` | `<version> [<ref>]` | The `build` block alone. |
| `press sign`, `press verify` | `[--dev] [<folder>]` | As today. |
| `press notarise`, `press staple`, `press package`, `press sum`, `press keep` | | As today, on what's built. |
| `press archive` | `[<version> [<ref>]]` | The `archive` block alone. With no version, a test build of the project's own `MARKETING_VERSION`, with no tag, as today's `press build` of an App Store project. |
| `press github-release` | `<version> [--dry-run]` | The `github-release` block alone. |
| `press tap` | `<version> [--dry-run]` | The `tap` block alone. |
| `press testflight` | `<version> [--dry-run]` | The `testflight` block alone. |
| `press version`, `press help` | | As today. |

**`press run`:**
1. It needs a project whose config, at HEAD or the ref, is schema 2 with a process. Schema 1 fails, exit 3: "<file> is schema 1, which has no process: press run needs schema 2 (docs/phase-2-plan.md §9.2)". A schema 2 project with no process fails the same way, naming `process` and `[workflows]`.
2. A workflow the process lacks is a usage error, exit 2, naming the ones it has.
3. The version is required, checked as today, and its tag is the project's `tag` filled. A ref is allowed only for a workflow that builds; for any other it's a usage error.
4. The release's log opens, as today's verbs share it.
5. **A workflow that builds** holds the work folder, runs its check items quietly, then each block in order: the build workflow's are those of every workflow of the process, as it's the last command before the tag; another's, one that keeps nothing, as `check = ["build", "sign", "verify"]`, its own. A failure once the build began drops what this run built, as `prepare` did.
6. **A workflow that doesn't build** runs its own blocks' check items quietly, then each block: those on what's built holding the work folder across them, so no other press takes it between one and the next; then the publishing ones, holding none, on the tag's config, which must take the workflow by the order rules as HEAD's did (a tag that ships no formula or cask refuses a workflow holding `tap`, before anything is uploaded, saying to run the publishing blocks its outputs use alone). A publishing block that must build the tag again runs the build workflow, holding the work folder for it, as today's upload did.
7. **`--dry-run`** is the publishing blocks': a workflow holding any other block refuses it, as a usage error. Each publishing block says what it would do, and sends, pushes and uploads nothing.
8. Blocks hand each other what they made through the job: the version, the tag, the commit, and the sums `github-release` published, which `tap` fills the formula with.

`processes.toml` is read by `press check`, `press run` and the publishing blocks alone, which resolve the process; any other block alone leaves it unread, so a broken one fails no `press sign --dev` in an Xcode build.

**`press check`** adds the process to the project's block:

```
example
  config            schema 2 from HEAD, abc1234: example for darwin/arm64, darwin/amd64; formula
  process           go-tool, from ~/.config/press/processes.toml
    prepare         build, sign, notarise, staple, verify, package, sum, keep
    publish         github-release, tap
  tag               v1.2.3
  bookkeeping       CHANGELOG.md, .mint.toml, internal/buildinfo/version.go
  checkout          clean at abc1234, but for the bookkeeping; v1.2.3 is free
  github            example/example, from origin
  tap               example/homebrew-tap, Formula/example.rb from packaging/homebrew/example.rb
```

A project's own lists say `process           its own, from .press.toml`.

**A mint hook** passes the version, as mint runs each hook with `sh -c`:

```toml
[release.hooks]
preflight = ['press check "$MINT_NEW_VERSION"']
pre_tag = ['press run prepare "$MINT_NEW_VERSION"']
post_release = ['press run publish "$MINT_NEW_VERSION"']
```

**Exit codes** stay as §1.4 has them, but 4 no longer covers the tap's run: the tap block's push ends within the run.

### 9.5 The reuse rule

- **A kept build fits the tag** when it's whole (its commit, its sums, each archive matching, `notarised` where needed), its commit is an ancestor of the tag, and `git diff` between them changes nothing beyond the tag's `bookkeeping`:
  - **a path** may change whole, and a listed folder covers what it holds;
  - **a path with a line pattern** fits if and only if the file at the build's commit has at least one line the pattern matches, and the tag's file is exactly the commit's with the version on each matching line set to the release's version, byte for byte. So a tag's file that changes another line, sets another version, adds, removes or empties a matching line, or fills a line whose version was empty, doesn't fit, nor does a file added or removed between them: at worst a rebuild, never a stale publish.
  - **How a line matches:** the pattern's text before `{version}`, then a version, then its text after. A version slot holds what press releases:
    - **closed,** with text after `{version}`: a release's version, `X.Y.Z` with a pre-release if there, as `1.2.3-rc.1`, and a build after it, as `+5`. The text after bounds it, so the whole run is the version, and every version a release takes fills it.
    - **open,** with nothing after `{version}`: `X.Y.Z` alone. What follows, as `-alpine3.19`, `-macos-arm64.zip` or `.5`, is the file's own text, compared as any other. So after a pre-release, such a file reads `V = 0.3.2-rc.1` as `0.3.2` and `-rc.1`, and the release after it builds its tag again, once: safe, and the cost of keeping a suffix from passing as a version.
    - **no match** is a slot that's empty or holds anything else, as Xcode's `1.0` in a test target, `YES` or `$(BASE)`: it stays as it is, the file's own text. So a project whose test targets keep `MARKETING_VERSION = 1.0;` beside the app's `X.Y.Z` fits where the release sets the app's alone.
    - **The pattern** needs text beside `{version}`: `{version}` alone would match every number in the file, and config refuses it. A file holding only the version is listed whole, as `bookkeeping = ["VERSION"]`. A file whose other lines read as the pattern does, as Cargo.toml's dependencies' `version = "…"` lines, can't take a line pattern either: list it whole, or not at all.

    It's `mintcfg.Unversioned`'s reading, made the project's own, its slot bounded.
- **Where it fits,** `github-release` and `testflight` publish it. **Where it doesn't,** they build the tag again with the build workflow (§9.3, rule 4) and check that build the same way before publishing, under today's rules: none if the release lists any of what press would upload, and a published file never replaced.
- **None by default:** with no `bookkeeping`, any change since the build builds the tag again.
- **The clean check and the unmoved check** leave the run's `bookkeeping` out, in place of `MINT_NOTES_FILE`: `git status` excludes each path as `:(top,literal,exclude)<path>`, and a path with a line pattern is then compared by itself, its working copy against HEAD's with each matching line's version blanked to a NUL, so it may differ on its version line alone, and a line whose version was emptied, which no longer matches, still differs. It reads every slot as closed, so a pre-release the release tool writes in an open slot, or a release it writes over one, is the version line alone: read open, as `Beyond` reads it, `V = 0.3.2-rc.1` over `V = 0.3.1` would refuse every pre-release's build, and the release after it. A suffix changed in an open slot passes this check, and `Beyond` builds the tag again. It reads the working copy's raw bytes against HEAD's blob, so a file git rewrites as it checks it out (`core.autocrlf`, `eol=crlf`, a filter, LFS) reads as changed: the check refuses a clean tree, which fails safe, and such settings are unusual on a Mac. One HEAD lacks that git ignores is no change: a tag holds it only added by force (`git add -f`), and then it shows as added there, and the upload builds the tag again. So the files a release tool writes before the tag don't fail a build of HEAD, and a release tool's notes file in the checkout is listed there or kept out of it.
- **Call (the orchestrator's, 30 Nov, within decision 11):** a `bookkeeping` entry may carry a line pattern. Lee settled that the project lists the files a release may change. Listed whole, a version file that is also build settings (spaceman's `project.pbxproj`, Ferry's `.xcconfig`) would let a settings change on a commit between an older kept build and the tag publish that older build. The pattern is the project's own words, as `version_pattern` was mint's, so press still knows no release tool. Every project whose `.mint.toml` names a `version_file` lists it in the pattern form (§2.7).

### 9.6 The tap block

1. **A pre-release** leaves the tap, said, as today.
2. **The clone,** `<cache>/taps/<tap>`, held with a lock as a work folder is, so two releases on one Mac never share it at once:
   - **None there:** `git clone <url> <clone>`.
   - **Damaged:** it isn't a repository whose top is the clone, or `origin` isn't `tap.url`, or a reset or clean below fails. It's deleted and cloned again, once.
   - **Each use:** `git fetch --prune origin`; the default branch from `git ls-remote --symref origin HEAD`; then `git checkout --force -B <branch> refs/remotes/origin/<branch>`, `git reset --hard refs/remotes/origin/<branch>` and `git clean -ffdx`. A fetch that fails fails the block, naming the tap: it's the network or the key, not a damaged clone.
3. **The tap never goes back a version.** Where the tap's file holds `version "<v>"` newer than the release's, the release was superseded: said, and the tap left. A file of the token in the other folder (a formula where a cask is written) is refused, as the workflow refused it.
4. **The file:** the template from the release's commit, filled with the sums (§9.4, step 8), or, for a schema 1 tag, the clone's file patched. Run alone, with no sums handed on, `tap` reads what the tag's GitHub release serves, as `github-release` reads it (§9.7): each file downloaded and summed, the archives checked against the release's checksums. A release that doesn't serve every file `github-release` uploads is refused before the tap is touched, saying to run the workflow that uploads: a missing archive as one the file would point at, the checksums alone as an upload unfinished. One listing an upload never finished is refused with the `gh release delete-asset` fix, as `github-release` refuses it. So the tap never names a file GitHub lacks, nor a sum other than the one served. A dry run of a release not yet made takes what's kept: where it's whole, before the tag; where it fits the tag, after it; else it says publishing builds the tag again, and shows the file with its sums unknown. Then `tap`'s checks: the version line, the class or cask line, the token, every Mac sum used. The size cap goes with the dispatch.
5. **Write, then compare:** the whole file is written and staged. `git diff --cached --quiet` passing means the tap holds it already: said, and done.
6. **A dry run** prints `git diff --cached`, then resets the clone, and pushes nothing.
7. **Commit and push:** `git commit -m "Update <token> <formula|cask> to <version>"`, then `git push --porcelain origin HEAD:refs/heads/<branch>`.
8. **A rejected push** (`[rejected]` for a non-fast-forward or fetch first) goes back to the fetch and reset, then 3 to 7 again: up to 5 tries in all, a second or two apart with jitter. Never a merge or a rebase. Any other push failure fails at once.
9. **Every failure** says the release is uploaded and `press tap <version>` finishes it: run alone, it reads the sums the release serves.

- **Call:** press commits and pushes as this Mac's git does: the user's name, email and signing settings, and the URL's credentials (an ssh key in the agent, or gh's credential helper). `Exec` gives git no terminal, so a credential that would ask fails at once, saying so.
- **Call:** `ruby -c` isn't run. It needs a Ruby press doesn't own. The template is proven byte for byte when a project moves (slice M), and `tap`'s checks catch the lines the tap needs.
- **`press check`'s tap item:** `git ls-remote --symref <url> HEAD`, which reads and changes nothing, then the template filled with stand-in sums, as today. For a pre-release it reads nothing.

### 9.7 github-release

- **The repository is the project's own,** read from `git remote get-url origin`: `git@github.com:<owner>/<name>`, `ssh://git@github.com/<owner>/<name>` or `https://github.com/<owner>/<name>`, a user before the host or not, with or without `.git` and a closing `/`. Any other is refused, naming the URL: "press publishes to GitHub; origin is <url>", with the fix to point it at the project's GitHub repository. One shaped as an ssh host alias, `git@<host>:` of a host but `github.com`, is said to be one press can't read, with the fix to give origin as `git@github.com:<owner>/<name>.git`. Every `gh release` call names it with `-R <owner>/<name>`, rather than leaving gh to guess among remotes, as does every `gh` command a fix prints; `gh api` asks for the release at `repos/<owner>/<name>/releases/tags/<tag>`, the tag escaped, as it may hold a `/`.
- Today's rules carry over whole (§4.4 steps 1 to 6 and §8, the release review): the release must exist, with the `gh release create <tag> --verify-tag -R <owner>/<name>` fix, as making a release, its title and notes is the release tool's; nothing is replaced, judged by bytes; a release that lists every asset is read, never built. A build made again is checked by the reuse rule before it goes up (§9.5); one that doesn't fit is refused, sending nothing, with the fix to check the tag didn't move as it was built, then publish again. It's left kept: the next run finds it doesn't fit and builds again.
- It hands `tap` the sums as published: the kept archives' where they went up, or the downloaded ones' where the release served them already.

### 9.8 The slices

| ID | Slice | Repo | Depends on | When |
|---|---|---|---|---|
| BB1 | Processes and the config | press | none | first, alone |
| BB2 | The reuse rule from the config | press | BB1 | in parallel with BB3 and BB4 |
| BB3 | The tap block pushes its own file | press | BB1 | in parallel with BB2 and BB4 |
| BB4 | The version from the command line, and the tag pattern | press | BB1 | in parallel with BB2 and BB3 |
| BB5 | The blocks as commands, and `press run` | press | BB2, BB3, BB4 | last, alone |
| BB6 | The real `processes.toml` and `account.toml`'s `[tap]` | kit-config | BB1, BB3 merged | with BB3's merge, at Lee's word; may run beside BB5 |

BB2, BB3 and BB4 touch disjoint files but for one line each in `internal/cli/verbs.go` (BB2 the notes file's leaving-out, BB3 `UnderMint`), and BB2 and BB4 each change one function of `internal/pipeline/run.go` and add to `internal/version` (BB2 a file of its own for `Line`, BB4 `version.go`). The second to merge resolves them.

#### BB1: Processes and the config

- **Scope:**
  - `internal/process`, new, in depguard's domain: the blocks (`Block`, typed, with each one's route and needs, as data), `Workflow{Name string; Blocks []Block}`, `Process{Name, Source string; Workflows []Workflow}`, `Resolve(p config.Project, ps config.Processes) (Process, error)` with the order rules of §9.3, and `Process.BuildWorkflow()`.
  - `internal/config`: `LoadProcesses(dir, home string) (Processes, error)`; `.press.toml` schema 2's `process`, `[workflows]`, `tag` and `bookkeeping`, and the name `taps` refused; `Project.Process`, `Project.Workflows`, `Project.Tag`, `Project.Bookkeeping []Bookkeeping` (`Bookkeeping{Path, Line string}`, `Line` "" for a whole path). Schema 1 leaves them zero.
  - `version.Tag(pattern, version string) string`.
  - `internal/config/testdata/v2/` gains each project's `process` and `bookkeeping` (§2.7); `testdata/processes.toml`.
  - testguard watches the real `processes.toml` as it does `account.toml`; `.golangci.yml`'s depguard domain gains `internal/process`.
- **Files:** those listed, with their tests. Nothing calls `Resolve` yet.
- **Depends on:** nothing.
- **Tests:**
  - `TestLoadProcesses_ReadsEachProcess`, `TestLoadProcesses_NoFileIsNoProcesses`, `TestLoadProcesses_Refusals` (no schema, a bad process or workflow name, a workflow not a list of strings, an empty workflow, an unknown block, a block twice);
  - `TestLoadProject_ReadsTheProcessKeys`, and `TestLoadProject_RefusesV2` gains rows: `process` with `[workflows]`, a tag without `{version}` or with it twice, a tag with a character outside the rule, a bookkeeping path absolute, with `..`, a glob, twice or `.press.toml`; a bookkeeping table with a key but `path` and `line`, a `line` without `{version}`, with it twice or holding a newline; the name `taps`;
  - `TestResolve_ANamedProcess`, `TestResolve_TheProjectsOwnWorkflows`, `TestResolve_SaysWhereItCameFrom`, `TestResolve_ANamedProcessTheFileLacks`, `TestResolve_NoProcessesFile`;
  - `TestResolve_OrderRules`, a table, each message pinned: a block of the other route; notarise before sign; tap before github-release; a building workflow without sum before keep; one without notarise where something's notarised; one without staple before package where an app ships; github-release after build without keep; a publishing process with no workflow that builds and keeps, and with two; tap without a formula or cask output; a formula output no workflow taps;
  - `TestResolve_AWorkflowThatDoesntBuildIsCheckedForOrderAlone`;
  - `TestBuildWorkflow_IsTheOneThatBuildsAndKeepsUpToKeep`;
  - `TestTag_FillsThePattern`.
- **Decisions:** §9.2, and §9.3's order rules.

#### BB2: The reuse rule from the config

- **Scope:**
  - `internal/version`: `Line`, a line pattern holding `{version}`, with `Count(text)`, how many versions the text holds where it matches; `WithVersion(text, version)`, the text with each such version set to that version; and `Blank(text)`, the text with each version blanked to a NUL, every slot read as closed. `mintcfg.Unversioned`'s reading, moved and made generic. Config refuses a line of `{version}` alone.
  - `internal/gitrepo`: `BookkeepingOnly` and `versionLineOnly` go; `Beyond(ctx, commit, tag, version string, bookkeeping []config.Bookkeeping) (why string, err error)` says what the tag changes beyond the list (§9.5): through `ChangedBeyond` for every path, then, for each path with a line pattern that changed, both sides read with `Show`, the commit's checked to match, and the tag's to be the commit's `WithVersion` the release's. `LeaveOut(bookkeeping []config.Bookkeeping)` takes the run's bookkeeping, relative to the repository's top, in place of one notes file; `Clean` excludes each path, then compares each path with a line pattern, working copy against HEAD's, blanked.
  - `internal/mintcfg` is deleted, and leaves `.golangci.yml`'s domain.
  - `release/fits.go` and `appstore/fits.go` call `Beyond` with the tag's config's `bookkeeping`.
  - The repository leaves the bookkeeping out once the run's config is read (`pipeline`'s `useProject`), and `cli`'s job no longer reads `MINT_NOTES_FILE`.
  - `CLAUDE.md`'s lines on `mintcfg`, `version` and `gitrepo`.
- **Files:** those listed, with their tests, `internal/version/line.go` the version package's alone; `internal/cli/notes_test.go` goes, its cases moving to the checkout's.
- **Depends on:** BB1.
- **Tests:**
  - `TestLine_WithVersionSetsEachVersionWhereItMatches` (a slot closed and one open, what follows an open one kept, `\r\n`, a pre-release and a build, a test target's `1.0`, a slot that's empty or holds other text), `TestLine_AClosedSlotHoldsEachReleasesVersion`, `TestLine_AVersionLineEmptiedDoesntBlankAsAVersion`, `TestLine_CountsEachVersionWhereItMatches`;
  - `TestBeyond_ATagChangingOnlyBookkeepingFits`, `TestBeyond_AnythingElseNamesWhatChanged`, `TestBeyond_NothingListedMeansAnyChange`, `TestBeyond_AListedFolderCoversWhatItHolds`, `TestBeyond_AWholePathMayChangeWhole`;
  - `TestBeyond_ALinePatternFitsItsVersionLinesSetToTheRelease`, `TestBeyond_ALinePatternRefusesAnythingButItsVersionLinesSet` (naming the file; a version line emptied, added or removed among them), `TestBeyond_ALinePatternMatchingNoLineAtTheCommitBuiltDoesntFit`, `TestBeyond_AFileAddedOrRemovedUnderALinePatternDoesntFit`;
  - `TestClean_LeavesTheBookkeepingOut` (argv pinned, each path literal), `TestClean_ALinePatternFileMayDifferOnItsVersionLineAlone`, `TestClean_ALinePatternFileDifferingElsewhereIsAChange`, `TestEnsureUnmoved_ABookkeepingChangeIsNone`;
  - `TestFits_ATagChangingOnlyBookkeepingFits` and `TestFits_ASchema1TagListsNone`, in `release` and `appstore`;
  - `TestUpload_ATagChangingOnlyBookkeepingPublishesWhatsKept`, `TestUpload_ATagChangingMoreBuildsItAgain`, end to end through `cli.Run`;
  - `TestCheck_TheCheckoutLeavesTheBookkeepingOut`, and that `MINT_NOTES_FILE` set leaves nothing out.
- **Decisions:** §9.5.

#### BB3: The tap block pushes its own file

- **Scope:**
  - `internal/taprepo`, new: the tap's clone (lock, clone, ready, damaged and cloned again), writing the file, the commit and the push with its bounded retry, and the dry run's diff (§9.6), all through the runner.
  - `internal/config`: `account.toml`'s `[tap]` as §9.2 (`url`, `formula`, `cask`), `Tap.File(kind, token)`; `TapFor` goes; `[output.formula]` and `[output.cask]` lose `repo`.
  - `internal/tap`: `payload.go` goes; `File` and `MaxRendered` go; `Render`, `Patch` and the file's checks stay.
  - `internal/release`: `tell.go` rewritten on `taprepo` (§9.6 steps 1 to 9), the tap's version read from its file in place of GitHub's latest release, `UnderMint` gone from `job` and `cli`; `tapfile.go`'s `CheckTap` with `ls-remote`, and a schema 1 tag's file read from the clone. `release.Upload` still calls `Tell`, so this slice stands without BB5.
  - `internal/github`: `dispatch.go`, `runs.go`, `contents.go` and `Latest` go.
  - `internal/fakemac`: `gh_tap.go` goes; `git_tap.go`, a tap remote the fake git clones, fetches, lists and pushes to, refusing a push behind its tip, dispatched from `git.go`.
  - The smoke test: the tap dry run diffs against a bare repository in the smoke folder, named by a `[tap] url` in its copied `account.toml`; `TestSmoke_TapDispatchRoundTrip` goes for `TestSmoke_TapPushesToABareRepo`, run by default with no network; `SMOKE_TAP=1` becomes a dry run against the real tap, fetched and diffed, nothing pushed. `scripts/smoke`'s notes.
  - `CLAUDE.md`'s lines on `tap`, `github`, `release`, the exit-4 seam and the new package.
- **Files:** those listed, with their tests, and `internal/config/{account.go, project.go, project2.go}`'s tap lines alone.
- **Depends on:** BB1, for `project2.go`.
- **Tests:**
  - `TestLoadAccount_ReadsTheTap`, `TestLoadAccount_TheTapsPathsDefault`, and `TestLoadAccount_Refusals` gains: no url, a path without `{token}`, an absolute or `..` path, the old `repo`, `workflow` and `event` (unknown keys);
  - `TestClone_ClonesWhereThereIsNone`, `TestClone_EachUseFetchesThenResetsAndCleansToTheDefaultBranch` (argv pinned), `TestClone_ADamagedCloneIsClonedAgain` (not a repository, another origin, a reset failing), `TestClone_AFetchThatFailsFailsAndKeepsTheClone`, `TestClone_IsHeldWhileInUse`;
  - `TestPush_WritesCommitsAndPushesTheWholeFile`, `TestPush_AFileThatMatchesCommitsNothing`, `TestPush_ARejectedPushIsRedoneFromTheFreshTip`, `TestPush_GivesUpAfterFiveTries` (synctest), `TestPush_NeverMergesOrRebases`, `TestPush_AnyOtherFailureFailsAtOnce`, `TestPush_DryRunShowsTheDiffAndPushesNothing`;
  - `TestTell_ANewerVersionInTheTapLeavesIt`, `TestTell_APrereleaseLeavesTheTap`, `TestTell_TheTokenInTheOtherFolderIsRefused`, `TestTell_PatchesASchema1TagsFileFromTheClone`, `TestTell_AFailureSaysTheReleaseIsUploadedAndHowToFinish`, `TestTell_ReadsNoMintVariable`;
  - `TestCheckTap_ReachesTheTapAndFillsTheTemplateWritingNothing`.
- **Decisions:** §9.6. homebrew-tools doesn't change here: `write-formula.yml` retires in O.

#### BB4: The version from the command line, and the tag pattern

- **Scope:**
  - `version.Resolve` goes. Every verb takes the version given and fills the project's `tag` (BB1's `version.Tag`); with none, `check` checks without one, a Developer ID build fails "no version", and an App Store build takes the project's own, with no tag (`appstore.ReleaseVersion`).
  - The fixes and the help name the command line, never `MINT_NEW_VERSION`: "no version" says "give it, as press prepare 1.2.3" (BB5 makes it `press run prepare 1.2.3`).
  - press's `.mint.toml`: pre_tag's `go run ./cmd/press check` becomes `go run ./cmd/press check "$MINT_NEW_VERSION"`. The Python press's `press check`, `press prepare` and `press upload` hooks stay as they are: it releases 0.1.0, and reads mint's variables itself.
  - The help's golden files, and `CLAUDE.md`'s lines on `version` and Releasing.
- **Files:** `internal/version`, `internal/appstore/version.go`, `internal/pipeline/run.go`'s version and tag resolving, `internal/cli/help.go` and its golden files, `.mint.toml`, with their tests.
- **Depends on:** BB1.
- **Tests:**
  - `TestTag_IsTheProjectsPatternFilled` (the default `v{version}` and another);
  - `TestCheck_TakesTheVersionGivenAlone` and `TestPrepare_ReadsNoMintVariable` (`MINT_NEW_VERSION` and `MINT_VERSION_TAG` set in the getenv, and ignored);
  - `TestReleaseVersion_GivenElseTheProjectsOwnWithNoTag`;
  - `TestHelp_PinnedText`'s golden files.
- **Decisions:** §9.4's version and tag. Check: `mint release --dry-run` reads the changed `.mint.toml`, and the hook, run by hand under `sh -c` with `MINT_NEW_VERSION=0.0.0-check`, passes.

#### BB5: The blocks as commands, and press run

- **Scope:**
  - `internal/cli`: `run`, `archive`, `github-release`, `tap` and `testflight`; `prepare` and `upload` go; `build` on an App Store project points to `archive`; `cli.Verbs` to match; every help by hand, at 80 columns, with its golden file.
  - `internal/pipeline`: the block table (each block's run, check items and whether it holds the work folder), `Run(ctx, j, workflow)`, `Alone(ctx, j, block)`, the check items by block (§9.3), `Check` saying the process, and the rebuild through the build workflow. `Plan`'s fixed tables, `Prepare` and `Upload` go.
  - `internal/release`: `Upload` becomes the `github-release` block alone, naming the repository from `origin` (§9.7) and handing the published sums on in the job; `Tell` becomes the `tap` block, taking those sums, else, alone, those of what the tag's GitHub release serves, read as `github-release` reads it, refusing a release that doesn't serve every file with the fix to run the workflow that uploads. `github.Client` gains `Repo`, passed as `-R`.
  - `internal/appstore`: `Upload` becomes the `testflight` block.
  - Every fix naming `press prepare` or `press upload` names the block or `press run`.
  - The smoke test: the fixture's `.press.toml` writes its own `[workflows]`; `press run` in place of `prepare`; `scripts/smoke`'s notes.
  - `CLAUDE.md`: what press is, the layout, the commands, Releasing.
- **Files:** those listed, with their tests, and fixes anywhere, each named in the PR.
- **Depends on:** BB2, BB3 and BB4.
- **Tests:**
  - `TestRun_EachProjectEndToEnd`, a table over the schema 2 testdata, running its prepare workflow then its publish workflow through `cli.Run` on fakemac and asctest, checking exit 0, what's kept, what's uploaded and pushed, and every command's argv in order;
  - `TestRun_ASchema1ProjectHasNoProcess`, `TestRun_AWorkflowTheProcessLacksIsUsage`, `TestRun_TheVersionIsRequired`, and `TestRun_Refusals`: no process, a ref for a workflow that doesn't build, `--dry-run` for one that doesn't only publish;
  - `TestRun_AFailureAfterTheBuildDropsWhatItBuilt`, `TestRun_ChecksWhatTheWorkflowsToRunNeed`;
  - `TestRebuild_RunsHEADsBuildWorkflowOnTheTagsConfig`, including a schema 1 tag;
  - `TestBlocksAlone_MakeWhatTheirWorkflowDoes`, `TestBuild_AnAppStoreProjectPointsToArchive`;
  - `TestCheck_SaysAProcessOfTheProjectsOwnAndItsBookkeeping`, `TestChecks_FollowTheBlocks`, `TestCheck_ASchema1ConfigIsCheckedByItsRouteButTheTap`;
  - `TestGitHubRelease_NamesTheRepositoryFromOrigin`, `TestGitHubRelease_RefusesARemoteNotOnGitHub`, `TestTap_TakesTheSumsGitHubReleasePublished`, `TestTap_AloneTellsTheTapWhatGitHubServes`, `TestTap_AloneRefusesAReleaseNotServingEveryFile`;
  - `TestRawErrors_EveryOutsideFailureIsSaidInPresssWords` and `TestCLI_EveryVerbThroughTheRealDispatch`, over the new commands;
  - `TestHelp_PinnedText`.
- **Decisions:** §9.3, §9.4, §9.7.

#### BB6: The real processes.toml and account.toml's [tap] (kit-config)

- **Scope:** `macbook/home/.config/press/processes.toml` with Lee's processes (§9.2's shape), and `account.toml`'s `[tap]` as `url`, its `repo`, `workflow` and `event` gone. Pushed at Lee's word, as every kit-config change is.
- **When:** with BB3's merge. From then the press on main refuses the old `[tap]` keys, so the real file moves before the next smoke run, or any `go run ./cmd/press` by hand.
- **Check:** `kit apply`; `go run ./cmd/press check` passes in press's checkout and in a schema 2 project's; `scripts/smoke` passes.
- **Depends on:** BB1 and BB3 merged.

### 9.9 The rollout

The order: this change (BB1 to BB6), then the README (Z), then public (P), then 0.1.0 (J). Then the Mac switches over with every project at once (K with M and L's config), press releases itself (L), and the old routes retire (O).

- **Why every project moves at once:** press runs no schema 1 project, which has no process, and the Python press runs no schema 2 one. So each project's schema 2 PR is written and proven while the Python press still releases, and merged in the hour the Mac switches (K). Between the switch and a project's merge, it doesn't release.
- **The proofs before the switch** use the installed formula by its path, `/opt/homebrew/bin/press`, which `~/bin/press` shadows until K: `brew install leeovery/tools/press` after J puts it there.

The later slices of §5, as they now read:

- **Z, README:** after BB5 and BB6, before P. It describes press as building blocks: the blocks, processes, the three files.
- **P, public:** what's left is Lee's act, once Z is merged and the scan passes.
- **J, 0.1.0:** after P, by the Python press, from the schema 1 `.press.toml`, as §6 says.
- **M, each project to schema 2:** one PR per repo, after J: `.press.toml` as §2.7 (with `process` and `bookkeeping`), its template, and `.mint.toml`'s hooks as §9.4. The proof as before, with `/opt/homebrew/bin/press`: `press check <version>`, the template rendered byte for byte, and `press build 0.0.0-check` (`press archive` for Ferry). Merged at K.
- **K, the switch:** kit-config declares the formula and removes the Python press, then M's PRs and L's config merge. The check as before, and `press check` passing in every project.
- **L, press 0.2.0:** press's `.press.toml` to schema 2 (§2.7) and its hooks as §9.4, its PR merged at K. Then `./release` makes 0.2.0: the first release through `press run`, and the tap's commit "Update press formula to 0.2.0" is press's own push, made as this Mac's git user. The other projects release after it.
- **N, tick and portal:** as before, with `process` and `bookkeeping`, and hooks as §9.4. After L.
- **O, retire the old routes:** in homebrew-tools, `write-formula.yml`, `scripts/write-formula`, `scripts/write-formula-test` and the test workflow that runs it go; nothing has sent to them since BB3, so this part may come any time after it. `update-formula.yml`'s branches for kit, mint, switchboard, stitch, sitrep, spaceman, tick, portal and press go once each has released through press, bash-toolkit's and stitch-bash's staying. `CICD_PAT` goes from mint and switchboard (decision 7).
