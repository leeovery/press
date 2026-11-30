# CLAUDE.md

Guidance for Claude Code working in this repository.

press builds, signs, notarises and ships a project's release on a Mac. A project says what it
builds and ships in `.press.toml`; `account.toml`, `machine.toml` and `processes.toml`, in
`~/.config/press` or the folder `PRESS_CONFIG_DIR` names, say which Apple team it releases for,
with its App Store Connect key and Homebrew tap, how this Mac signs, and the processes projects
take.

press is building blocks (`docs/design/design.md` decision 11, `docs/design/phase-2-plan.md` §9): each block a
command (`build`, `sign`, `notarise`, `staple`, `verify`, `package`, `sum`, `keep`, `archive`,
`github-release`, `tap`, `testflight`), a project's process its workflows, each an ordered list
of blocks in config (`processes.toml`, or the project's own `[workflows]`), run by `press run
<workflow> <version>`. Press holds no process of its own, knows no release tool and reads no
`MINT_*` variable; a release tool's hook passes the version, as `press run prepare
"$MINT_NEW_VERSION"`. A schema 1 `.press.toml` has no process: its blocks run alone.

- `docs/design/design.md` holds the decisions; `docs/design/phase-2-plan.md` is the build plan
  the Go press follows, slice by slice. Where this file and the plan differ, this file says why.
  The plan quotes messages citing itself and `DESIGN.md`: press's messages cite neither, as
  users have no records, but point at the user docs through `failure.Doc`.
- Go style is the go-* skills in `.claude/skills` (go-architecture, go-actions, go-errors,
  go-types, go-interfaces, go-concurrency, go-testing, go-quality), installed with agntc
  (`.agntc/manifest.json`). Follow them in every change. Where the plan disagrees with a skill,
  the skill wins, and the change says so.

## Layout

`cmd/press` holds `main`. Everything else lives under `internal/`, one package per job.

- `cmd/press/main.go` reads the process once, its arguments, environment, folders, streams,
  zone and pid, builds the real runner and HTTP client, and exits with `cli.Run`'s code. Nothing
  else reads the process. A first SIGINT, SIGTERM or SIGHUP ends the run, which stops its
  commands and says so. A second Ctrl-C ends press at once; a further SIGHUP or SIGTERM, as a
  closing terminal sends SIGHUP twice, stays caught, so press finishes stopping its commands.
  SIGPIPE is caught, not ignored, so a closed stderr fails a write rather than killing press, and
  children still get the default; the log is written before stderr.
- `internal/cli`: the cobra commands, their flags and arguments, each calling `cli.Verbs`; the
  one renderer of errors (`Show`); the help, written by hand to fit 80 columns.
- `internal/guide`: the guide `press agent` prints for an agent setting press up or changing a
  release, and its topics: text files built in, found by the start of their names, within 80
  columns, each TOML example a whole file press's own readers accept and each template one
  `internal/tap` fills (its tests prove both). The facts it opens with are `internal/cli`'s,
  read, never written, and worded and laid out as press check's findings (`job.Finding.Lines`,
  `pipeline.ConfigFindings`, `ProcessFindings`, `TagFindings`).
- `internal/failure`: typed errors (`failure.Error{Kind, What, Fix, Err}`) and `ExitCode`, the one
  table of exit codes: 0 done, 1 failed, 2 usage, 3 config, 4 waiting, 130 interrupted; `Doc`,
  the address of a user docs page a fix points at, each page it names checked to be in `docs/`.
- `internal/logs`: the run's transcript, every line said to stderr and the run's log; pruning.
- `internal/runner`: the one place a process starts (`Command`, `Result`, `Runner`, `Withholder`,
  `Exec`, `WithLog`, `Must`); `internal/runner/runnertest` is its scripted fake for unit tests.
- `internal/files`: what a path on disk is, for code that looks before it reads.
- `internal/format` words values (durations, times), and wraps text (`Wrap`); `internal/shell`
  quotes a command line as a shell reads it, and splits one as Python's `shlex` does. Each is the
  one owner of its words.
- `internal/buildinfo`: the version, stamped with `-ldflags "-X …/internal/buildinfo.Version=…"`.
- `internal/config`: `.press.toml` in schemas 1 and 2, `account.toml`, `machine.toml` and
  `processes.toml`, each read strictly: the first unknown key in the file, or a value of the
  wrong type, is refused. It owns the blocks' names (`Block`), so a file naming none press has
  is refused as it's read; what each block does and needs is `internal/process`'s.
- `internal/version`: versions, only ever the one given on the command line, and `Tag`, a
  project's tag pattern filled, `v<version>` for schema 1; `Line`, a `bookkeeping` line
  pattern, which sets or blanks the version on the lines it matches; plain and marketing
  versions; build numbers.
- `internal/gitrepo`: git: show, commits, cleanliness, tags, ancestry, worktrees, tracked and
  ignored paths, diffs, the remote `origin`; the project's `bookkeeping` (§9.5), which the clean check leaves out
  (`LeaveOut`) and a tag may change since a build it reuses (`Beyond`). Every git command runs
  with `LC_ALL=C`, so press reads git's words in English whatever the user's language; no
  other tool gets it. `Command` is git as press runs it, for another repository: the tap's
  clone.
- `internal/work`: a project's work folder, its lock and `state.json`, written byte for byte as
  the Python press wrote it; keeping and pruning.
- `internal/keychain`: the signing keychain: unlocking it, the search list, the one identity of a
  kind and its team, the trial signing.
- `internal/bundle`: app bundles: `Info.plist` values, identifier and version checks.
- `internal/job`: `Job`, everything a block is handed, among it the project's process, the
  command run, which a fix names (`Said`, `Builds`), and the release `github-release` published,
  which `tap` fills its file with (`Published`); `Memo`, which reads a folder's build settings
  once a run.
- `internal/pipeline`: the block table (`Steps`), each block's run and whether it holds the work
  folder; `Run` of a workflow, a block alone (`Alone`) and `Check`, whose items follow the blocks
  (`Checks` of a `Scope`); a rebuild of a tag, the process's build workflow on the tag's config;
  the worktree a build runs in, of the one commit whose config it read, and the files it's given.
- `internal/devid`: the Developer ID steps. Of a project's binaries, only the Mac's built for
  this Mac's chip is run for its version, which proves that binary's version stamp alone. Every
  other isn't run: a Mac binary is checked by its chip, and a go binary by its build info too,
  which must name the release's commit and its own target and be built as the run one was. An
  `other` binary has no build info, so one for another chip is checked by its chip alone.
- `internal/codesign`: codesign: signing a part, deciding whether a part is already signed as asked,
  and its problems as the real tool prints them.
- `internal/notary`: notarytool, signed in with the App Store Connect key alone: submit, wait, log,
  history.
- `internal/gatekeeper`: stapling, the ticket, and Gatekeeper's verdict on a quarantined copy.
- `internal/gobuild`: a Go build's environment, the `go env` settings a release refuses, reading a
  binary's build info, whether this Mac is Apple silicon, and running a binary built for this
  Mac's chip for its version: no Rosetta needed.
- `internal/archive`: making the tar.gz and zip archives, reproducibly, and unpacking them.
- `internal/release`: the `github-release` block (`Upload`): fits, rebuild, upload to the
  repository `origin` names, never replacing a published file, handing what it published on in
  the job; and the `tap` block (`Tap`): the sums `github-release` published, else, alone,
  those of what the tag's GitHub release serves, its formula or cask pushed through
  `internal/taprepo`, never dispatched; the version the tap's file holds, never GitHub's latest
  release, keeps it from going back.
- `internal/tap`: rendering templates, patching schema 1 tap files, the checks Homebrew needs of
  a tap's file, and the version one holds.
- `internal/github`: gh: the project's releases and their assets, on the repository `origin`
  names (`RepoOf`), which every call gives gh with `-R`.
- `internal/process`: each block's route, its chain's order and its needs, as data; `Resolve`,
  a project's process from `processes.toml` or its own `[workflows]`, checked by §9.3's order
  rules; the build workflow.
- `internal/taprepo`: press's own clone of a tap, `<cache>/taps/<name>` (`config.TapsFolder`),
  never the user's checkout: held with a lock; cloned where there's none, then fetched, reset
  and cleaned to the tap's default branch before each use, a damaged one deleted and cloned
  again, once; the file written whole, never through a symbolic link, committed and pushed as
  the user's own git commits and pushes, a push the tap rejects as behind redone from its fresh
  tip, 5 tries in all, never merged or forced; a dry run's diff. Its git acts on the clone alone:
  it names the clone's repository and work tree, and inherits no `GIT_*` variable but those
  that shape how git reaches a remote, its credentials, config and tracing, so none a git hook
  that runs press hands on of its own repository, as `GIT_DIR`, `GIT_REFERENCE_BACKEND` or a
  commit date, nor any git adds later. What git or ssh would have asked on a terminal, a
  credential or whether to trust a host, fails, saying so and how to answer it.
- `internal/appstore`: the App Store blocks: `archive`, its `keep`, and `testflight`.
- `internal/xcode`: xcodebuild: the build settings, archive and export, an archive's `Info.plist`
  and the platform its app is built for, and what xcodebuild's failures mean.
- `internal/asc`: App Store Connect's API, in-process: the token, apps, builds and uploads, Apple's
  upload states and the ranking a wait reads them by; `internal/asc/asctest` is its fake for tests.
- `internal/fakemac`: a stateful simulated Mac for the pipeline's tests, and for tests alone: a
  `runner.Withholder` and `runner.Finder` with a repository, a tap, a keychain and what codesign
  sealed, each program in a file of its own.
- `internal/smoke`: the real-tools smoke test, built under the tag `smoke` and run by `scripts/smoke`:
  it builds press, releases a fixture with the real tools, and checks what it made with Apple's
  own. Its helpers are unit tested without the tag. `scripts/smoke --clean` clears what an
  interrupted run left in other repositories.
- `internal/testguard`: the test guard and the source guards (Test isolation).

## The seams

- **Only `internal/runner` starts a process.** It alone imports `os/exec`; `os.StartProcess` and
  `syscall.Exec` are its too. testguard's source guard pins it.
- **Every command is logged through `runner.WithLog`:** `$ <argv>`, then its output, then
  `(exit <code>)`. A secret command (`security unlock-keychain <keychain>`, given the password on
  stdin, never `-p`, and the `zsh -fc` that reads the password file) is logged as `$ <name> … (secret)` and its code, nothing else, and
  fails `Must` with press's words alone. A command's `Input` is never logged. `Command` prints
  as the log writes it, under `%v`, `%#v`, slog and `encoding/json` alike, so a command logged,
  printed or marshalled whole can't leak a secret argument, its `Input` or its `Env`.
- **`Exec` runs each command in a session of its own,** so in a process group of its own away from
  press's terminal: a program opening `/dev/tty`, as ssh asking for a passphrase does, fails at
  once rather than stopping for good. Stdin is `Input` or `/dev/null`; the environment is
  `Exec.Env`, less what `Command.Withhold` names, by name or by a prefix ending in `*`, but what
  `Command.Inherit` names, plus `Command.Env`, or `Command.Env` alone with `CleanEnv`; the
  program is found on that environment's `PATH`, or, named by a relative path, in `Dir`.
- **How a command ended is read from its process first,** whatever os/exec's error, in one
  place (`outcome`):
  - exited on its own: its exit code, even where what it started held its output past a
    deadline;
  - killed by SIGKILL once press killed its group for its timeout: code 124, "<name> didn't
    finish within N seconds";
  - killed by press as ctx ended: -1, saying ctx's error, which callers turn into an interrupt, as
    is a run whose ctx had ended before it began, which runs nothing;
  - killed by any other signal, its own SIGSEGV racing a timeout among them: -1, saying which;
  - no process: it couldn't start, code 126, saying why. A missing program is 127.

  The reason is the last line of its stderr, and reaches the log, streamed or not.
- **What a command leaves behind:** output is copied over press's own pipes, both streams at
  once. What holds it more than 5 seconds past the program's end, or past a timeout or cancel, is
  killed with the group, and the copies get a second to drain what was written before the kill;
  a daemon that let the output go, as git's credential cache does, is left to run. Accepted: an
  orphan in a session or group of its own that holds the output escapes the kill (its reads are
  closed all the same), and with `Input` the hold can run to two waits.
- **The signing keychain's password reaches no command:** once `machine.toml`'s
  `password_variable` is read, every command runs through the runner's `Withhold(name)`, so no
  child, nor the build scripts Xcode logs, inherits it. A runner that isn't a
  `runner.Withholder` is refused before any command runs.
- **A wait with an exit kind of its own** (Apple's notarising or processing: exit 4)
  counts its own time and fails with `failure.Waitingf`. It is never a context deadline passed
  through `Must`: that reads as the run's interrupt, or the command's failure, and loses exit 4.
- **HTTP is in-process,** through the `*http.Client` main builds from a clone of
  `http.DefaultTransport`. The App Store Connect token lives in a request header, never in a
  log, an error or a command.

## Gates

While working, run these with the tests of what you changed alone, as
`scripts/test-isolated ./internal/runner/...`. Once a change is finished, before its PR is marked
ready and before merging, run them all on the whole, each passing clean. `scripts/gate` does, in
this order, and records a clean tree that passes, so a release finds the record and doesn't run
them again (`scripts/gated`, mint's pre_tag). In an orchestrated change that whole run is the
orchestrator's, on the merged whole; its implementers run what they changed.

```bash
gofmt -l .                  # must print nothing
go vet ./...
scripts/test-isolated       # every test, race detector on, isolated: see Test isolation
golangci-lint run           # go-quality's drop-in (.golangci.yml)
go build ./...
scripts/personal-data-scan  # no personal data in the files or the history
```

`.golangci.yml` is go-quality's drop-in. Its depguard domain is `internal/config`,
`internal/version`, `internal/tap` and `internal/process`, which never import `os/exec`,
`net/http`, cobra, `internal/runner` or `internal/logs`. forbidigo lets `cmd/press/main.go` and
`internal/testguard` read and exit the process, and nothing else.

## House rules

- **Go 1.27, standard library first.** The dependencies are `spf13/cobra` and
  `BurntSushi/toml`, nothing else. No helper or utility libraries: no `testify`, no `lo`.
- **Errors say what's wrong and how to put it right.** `What` in press's words for what it was
  doing, lower case, no closing punctuation; the fix rides on the error (`failure.Fail(what,
  fix)`), and the renderer shows it on a line of its own: `press: <what>`, then `fix: <fix>`.
  The fix is apart, as go-errors prescribes, because it's the error's, its layout the renderer's:
  a message stays one fact a caller can wrap or match, a fix can be read and tested on its own,
  and a renderer that isn't text shows it its own way.
  An outside tool's failure is said inside press's words (`runner.Must`). Wrap with `%w`, handle
  an error once, and pin whole messages in tests.
- **Schema 1 is frozen.** Code that reads it changes only to fix a bug proven against a real old
  tag. Schema 2 keys are only ever added, never renamed, once a project uses it: until then
  decision 11 redefines it in place (§9.2).
- **No defaults built into press, and no block that runs an arbitrary shell command** (decision
  11): a process is the user's config, never press's code, so per-project scripts don't creep
  back.
- **Comments are rare and earned:** only what the code can't say, such as a non-obvious
  constraint, or something that looks wrong but was proven right (say so). Never narration.
- **Nothing personal, ever,** in code, tests, fixtures, docs or commit messages: the repository
  goes public with its history. Use team `ABCDE12345`, App Store Connect key `KEY1234567`, issuer
  `00000000-0000-0000-0000-000000000000`, `Example Ltd`, `Someone`, `com.example.*` and
  `/Users/someone`. Real values live in kit-config alone. `docs/design/design.md`,
  `docs/design/phase-1*.md`, `docs/design/secrets-rename.md` and `tools/`, phase 1's records, hold placeholders
  too, in every revision, and `scripts/personal-data-scan` skips nothing but itself. The public
  repository, `leeovery/press`, which the module path, the formula and the tap need, starts at
  the Go press's first commit, the first whose tree holds `go.mod` or `.agntc/manifest.json`.
  The scan reads the commits that HEAD, a tag or a remote-tracking ref reaches, from the Go
  press's first on, every commit message among them: what the checked-out branch and its tags
  carry, and what GitHub held at the last fetch, but not another local branch, so push from the
  branch scanned. It refuses a shallow repository.

## Writing the docs

The README and `docs/` are written for developers who ship Mac software outside the App Store, or
iPhone apps to TestFlight, from their own Mac: Mac first, iOS second. These rules are the
readme-and-docs skill's, adapted to press where this section says so. Every page keeps them, and
a reviewer checks them. The contributor records, everything under `docs/design/`, are outside
these rules. The code wins over any page: check every claim against it.

1. **One idea a sentence.** Fewer than 5% of a page's sentences run over 25 words.
2. **One topic a paragraph,** its point first, 3 to 5 sentences. No paragraph runs over 100 words.
3. **Example first, rule after.** Show the command and what it prints, then explain.
4. **No fact-chains.** Three or more items make a list. Conditions make an if-then table.
5. **Name the thing.** At most one "its" a sentence, and only for the subject. Repeat the noun
   rather than leave a pronoun to work out.
6. **No possessive chains.** One possessive a noun phrase, and under 1.5 per 100 words on a page.
   A single possessive that reads naturally ("the project's tag") beats "the tag of the
   project"; a verb ("the project tags it") beats both. The limit is a ceiling, not a target:
   never write "the X of the Y" to dodge it. Never drop the verb from a second clause.
7. **Plain words in their usual sense:** "if", not "where"; "only", not "alone"; "because" and
   "for example", not "as". "Runs alone", for a block run as its own command, is press's term in
   its help and errors, and stays.
8. **One term, one meaning.** Each term is defined once, in `docs/glossary.md`, and never used for
   anything else. Use the words press's help and errors use.
9. **Headings that inform,** the first two words carrying it. H3 at most.
10. **The main path on the page.** Edge cases go one level down, in Reference or Troubleshooting,
    behind a clear link.
11. **Link to whole pages.** Never link to a heading in another file: the GitHub phone app opens
    such a link at the top of the page.
12. **Benefits first, and specific:** a number or something you'll see, never praise. No
    question openers.
13. **"You" and the active voice.** Give a condition before the instruction it governs.

**On a phone,** where the pages are read in the GitHub app:

- Code lines run 52 columns at most. A comment goes on a line of its own above its command, never
  trailing it. A TOML array that runs wider is written over several lines.
- Tables run 4 columns at most, with short cells. No `<br>`.
- Output press prints goes in a `console` or `text` fence. A wide line there can't be rewrapped,
  so it's a sign for a reviewer, not a failure.

**The measured limits,** which the skill's meter checks, and fails a page on:

| Check | Limit |
|---|---|
| Sentences over 25 words | under 5% of a page |
| Paragraphs and list items | 100 words at most |
| Possessives | under 1.5 per 100 words |
| Links to a heading in another file | none |
| Broken relative links | none |
| Code lines over 52 columns | none |
| Heading depth | H3 at most |

```bash
S=~/.claude/skills/readme-and-docs/scripts
# Measure one page, with every offending line
python3 -I $S/measure.py --root . \
  docs/processes.md --detail
# Measure the README and docs/, records left out
python3 -I $S/measure.py --root . \
  --exclude 'docs/design/*'
```

With no page named, the meter measures `README.md` and `docs/`, the records under `docs/design/`
among them unless left out. Fix what it flags in the prose, never by bending the prose to the
meter.

**Nothing personal,** as the house rules say. The docs keep placeholders of their own, apart from
the code's, the same way on every page:

- company Acme; team ID `A1B2C3D4E5`; identity `Developer ID Application: Acme Ltd (A1B2C3D4E5)`;
- App Store Connect key ID `ABC123DEFG`, issuer `00000000-0000-0000-0000-000000000000`;
- a command-line tool `widget`, a Mac app `Widget.app`, an iPhone app `Widget`, bundle ID
  `com.acme.widget`;
- GitHub repository `acme/widget`; tap `git@github.com:acme/homebrew-tap.git`;
- versions `1.4.0` and `1.4.1`; tag `v1.4.0`.

The docs name no other project of the maintainer's and not the maintainer's tap; press's own
install line, `brew install leeovery/tools/press`, is the one exception. press knows no release
tool, so the docs say "your release tool" and show its hooks generically. mint is named on two
pages only: `docs/release-tool.md` and `docs/reference/environment.md`.

**A feature page** runs 300 to 700 words, with headings no deeper than H2, in this order. The
skill's "moment", a still or clip, is dropped: press has no screens to record, so no page has a
logo, hero, screenshot or recording.

- **Title:** the benefit, its first two words carrying it, for example "Processes: your release
  steps, named once in config".
- **Opening:** 40 to 60 words on what it does for you and when you'd want it. A reader who stops
  here has the point.
- **Try it:** two to four shell commands, or a config file and the command that reads it, before
  any rule. Each command has a comment on its own line above it.
- **What happens:** 3 to 6 one-sentence bullets on what you'll notice, not how it's built.
- **Good to know:** 2 to 4 bullets of limits, costs and objections.
- **Reference:** a table of 8 rows at most, or links to the command, configuration and
  troubleshooting pages.
- **Related:** 2 or 3 links to other pages.

No table of contents: the page is short enough not to need one.

**Pages by purpose:**

| Page | Shape |
|---|---|
| README | The skill's outline, its screens section a "What it ships" table |
| Docs index | Grouped by task; each line says what the page answers |
| Feature page | The template above |
| Command page | Title "`press <verb>`: what it's for". One line on why you'd run it. An example with its output. The synopsis, then a flags table. Details, examples, related pages |
| Reference page | One a config file. An example first, then a table of key, type and meaning. Describe only |
| Troubleshooting page | One an area: each symptom a heading, then the cause and the fix |
| Glossary | Each term in bold, then one to three plain sentences; one meaning a term |

## Test isolation

No test touches the real network, environment, home folder, config, keychains, keys or programs.
Ever. Only the smoke test, build tag `smoke`, runs real tools.

- **Inject** what a test needs: a runner (`runnertest`), clocks, a `getenv`, a home folder and a
  `PATH` of its own. Write files under `t.TempDir()`; set variables with `t.Setenv`.
- **Every package with tests** runs them through `internal/testguard`, in a `TestMain` of that one
  statement: `func TestMain(m *testing.M) { testguard.Main(m) }`. Before the tests, it:
  - points `HOME` and XDG's folders into a throwaway root;
  - clears `PRESS_*`, `MINT_*`, `APPLE_*`, `GH_*`, `GITHUB_*`, `GIT_*`, `HOMEBREW_*`, `TMUX*` and
    `*_PROXY`;
  - puts only stubs on `PATH` (`stubbed`, in `internal/testguard/stubs.go`);
  - lets `http.DefaultTransport`, and transports cloned from it, dial loopback, and unix sockets
    in the temporary folder, alone.
- **testguard fails the run, even when every test passed,** when a stub ran, a dial was blocked,
  the real `account.toml`, `machine.toml` or `processes.toml` changed, anything in
  `~/.appstoreconnect/private_keys` changed, or the real signing keychain's size or modification
  time did. It doesn't watch the cache and logs folders, which a real release beside the tests
  writes; the sandbox denies the tests any write there.
- **testguard's source guards** (`source_test.go`) fail on: a package with tests without that
  `TestMain`, but the smoke test's files built under its tag; `os/exec` or another way to start a
  process outside `internal/runner`; the process read outside `cmd/press` and `testguard`; the
  environment changed outside `testguard`, or read as a package initialises; `fakemac`,
  `runnertest` or `asctest` imported outside tests; an `http.Transport` made from scratch;
  `os/user`; a grab-bag package name; and a table's rows run outside `t.Run`.
- **`scripts/test-isolated` is the test gate:** every test, race detector on, inside a macOS
  sandbox (`scripts/isolation.sb`) that denies the network beyond loopback, unix sockets outside
  the temporary folder, writes into the home but Go's caches, into press's real config, cache and
  logs folders, the keychains and the App Store Connect keys, and into the folders on `PATH`, and
  running the real codesign, security, xcrun, xcodebuild, spctl, xattr, ditto, plutil, lipo, gh
  and git, and xcodebuild, notarytool and stapler where xcrun and the shims lead, in Xcode and
  the Command Line Tools. It unsets the variables testguard clears before anything starts, and fetches modules
  outside the sandbox first. Each run first proves the sandbox holds (`--self-check` does only
  that). On macOS without `sandbox-exec`, the tests don't run.
- **A real process's test waits on the real clock,** since a synctest bubble can't host one:
  `Exec`'s tests run the test binary again as their helper, and wait on a handshake, bounded by a
  deadline only a broken runner reaches. Every other wait is in a bubble. The test that a command
  has no terminal gives its helper a pseudo-terminal of its own, so it proves it with or without
  one around the tests.
- **The scripts run under macOS's own bash 3.2** as well as a newer one: an array is expanded as
  `${a[@]+"${a[@]}"}`, as 3.2 calls an empty one unbound under `set -u`.
- **Never loosen a guard to make a test pass.** A test that needs what a guard blocks is a
  finding: inject it instead.

## Releasing

Releases are the maintainer's alone: never tag or release. press ships through mint
(`./release`, made by `mint init`) and the Homebrew tap, as the other tools do. The order
(Lee, 30 Nov): building blocks (§9), then the README, then the repository goes public, then
0.1.0.

- `.mint.toml`'s hooks run plain `press`, whichever is on `PATH`: `press check` in preflight;
  in pre_tag `scripts/gated`, then `go run ./cmd/press check "$MINT_NEW_VERSION"`, so the
  checkout's own press checks its release before it ships, given the version, as the Go press
  reads no mint variable (mint runs hooks with `sh -c`, so the variable expands), then
  `scripts/smoke`, then `press prepare`; `press upload` in post_release. The plain `press`
  hooks are the Python press's, which reads mint's variables itself. mint only warns when
  post_release fails, so `press upload <version>`, run by hand, finishes the release.
- Today's Python press releases the first Go press, 0.1.0, from `.press.toml` in schema 1, the
  bootstrap form, released with `./release -m`: a first release bumps from 0.0.0, so a minor
  bump is 0.1.0 (plain `./release` would make it 0.0.1). It tells the tap through its `update-formula.yml`, whose
  `press` branch writes `Formula/press.rb`. From 0.2.0 the installed Go press releases the next,
  from a schema 2 `.press.toml` that picks a process, with hooks `press check "$MINT_NEW_VERSION"`,
  `press run prepare "$MINT_NEW_VERSION"` and `press run publish "$MINT_NEW_VERSION"`; its tap
  block pushes `Formula/press.rb`, filled from `packaging/homebrew/press.rb`, to the tap itself.
- `scripts/smoke` must leave nothing in the tree that git doesn't ignore: `press prepare`
  (from 0.2.0, `press run prepare`) runs straight after it and refuses a checkout with changes.
- `docs/design/phase-2-plan.md` §6 holds the bootstrap and its recovery: for one command, `go run
  ./cmd/press <command> [<args>]` from a checkout at the fix; for a whole release, the
  checkout's press built into a folder put first on `PATH` before `./release`, which mint's
  hooks inherit.
