# Contributing to press

This page is for changing press itself. To use press, start with [the docs](docs/README.md).

## Read CLAUDE.md first

[`CLAUDE.md`](CLAUDE.md) holds the rules every change keeps:

- **Layout:** `cmd/press` holds `main`, and each job has one package under `internal/`.
- **The seams:** only `internal/runner` starts a process, and every command it runs is logged.
- **House rules:** cobra and the TOML reader are the only dependencies. Errors say how to fix
  them, and no file or commit holds anything personal.
- **Writing the docs:** the rules every page in `README.md` and `docs/` keeps.

Go style is the go-* skills in `.claude/skills`, from go-architecture to go-quality. Follow them in
every change. If the design records and a skill disagree, the skill wins, and your change says so.

## Run the gates

While you work, run the tests of the packages you changed:

```bash
# Only the packages you touched
scripts/test-isolated ./internal/tap/...
```

Before a pull request is ready, run every gate on the whole tree:

```bash
# Every gate, in order, stopping at the first
scripts/gate
```

`scripts/gate` runs these in turn:

1. `gofmt -l .`, which must print nothing;
2. `go vet`, with and without the `smoke` tag;
3. `scripts/test-isolated`, every test with the race detector on;
4. `golangci-lint run`, with and without the `smoke` tag;
5. `go build ./...`;
6. `scripts/personal-data-scan`, over the files and the history.

If the checkout was clean before and after, `scripts/gate` records the tree as passed. A release
runs `scripts/gated`, which accepts that record. It also accepts a later commit that changes only
the paths `scripts/gated` lists, which no build or test reads:

- `README.md`, `CONTRIBUTING.md`, `CLAUDE.md` and `CHANGELOG.md`;
- `.mint.toml`, `.press.toml` and `release`, at the top;
- anything under `docs/` or `packaging/`.

## Keep tests isolated

No test touches the real network, home folder, config, keychains, keys or programs. Inject what a
test needs instead: a scripted runner from `internal/runner/runnertest`, a clock, a home folder
and a `PATH` of its own.

- Every package with tests has `func TestMain(m *testing.M) { testguard.Main(m) }`. It gives the
  tests a throwaway home, clears variables such as `PRESS_*`, `APPLE_*` and `GH_*`, and puts
  only stubs on `PATH`.
- testguard fails the run, even if every test passed, if any of these happened:
  - a stub ran;
  - a dial was blocked;
  - a real config file, the signing keychain or an App Store Connect key changed.
- `scripts/test-isolated` runs the tests in a macOS sandbox. It blocks the network, and any write to
  the real config, keychains or keys. On a Mac without `sandbox-exec`, the tests don't run. Off
  macOS, they run under testguard only.

If a guard blocks a test, inject what the test needs. Never loosen the guard.

## Run the smoke test

The smoke test is the one test that runs the real tools. It builds this checkout's press, then
signs, notarises, staples and packages a fixture. The fixture holds every kind of part a Mac
release signs:

- an app with parts inside: a framework, a helper tool and a helper app;
- an embedded app;
- a Go tool for both Mac chips.

The smoke test uses your real signing keychain and `account.toml`, and notarises for real. It
uploads nothing: its tap is a bare repository in a temporary folder. An App Store project runs
only if you ask, with `SMOKE_APPSTORE`.

```bash
# The whole smoke test, up to an hour
scripts/smoke
# One test, with go test's flags
scripts/smoke -run Gatekeeper
# Clear what an interrupted run left behind
scripts/smoke --clean
```

The smoke test locks the signing keychain to prove press opens it, so run no release beside it.
These settings add tests, or skip a proof:

| Setting | What it does |
|---|---|
| `SMOKE_REFUSAL=1` | Apple refuses an unsigned build, and press shows why |
| `SMOKE_TAP=1` | Dry runs `press tap` against your real tap |
| `SMOKE_APPSTORE=<repo>` | Checks and archives that App Store project |
| `SMOKE_SWEEP=1` | Builds the latest tag of each project in `SMOKE_PROJECTS` |
| `SMOKE_SKIP_ENV_PASSWORD=1` | Skips opening the keychain from the variable |
| `SMOKE_SKIP_PASSWORD_FILE=1` | Skips opening it from the password file |

`SMOKE_PROJECTS` defaults to the folders in `~/Code`, and a sweep may take three hours. The run
lists every test it skipped as it ends.

## Releases are the maintainer's

Never tag or release press yourself. The maintainer runs `./release`, which runs press's release
tool, [mint](https://github.com/leeovery/mint). Its hooks in `.mint.toml` run in this order:

1. `press check`, first of all;
2. `scripts/gated`, before the tag;
3. `go run ./cmd/press check "$MINT_NEW_VERSION"`, so the checkout checks its own release;
4. `scripts/smoke`;
5. the installed press, building and keeping press;
6. after the tag, the installed press, uploading the release and updating the Homebrew tap.

Until 0.2.0, the installed press in these hooks is the Python press, with its own `press prepare`
and `press upload`. From 0.2.0, the Go press releases the next version. Its hooks are
`press check`, `press run prepare` and `press run publish`, each given `"$MINT_NEW_VERSION"`.

The smoke test must leave the checkout clean, because press refuses to build a checkout with
changes.

## Write the docs to the rules

A change to `README.md` or `docs/` keeps the rules in CLAUDE.md "Writing the docs". Among them
are short sentences, examples first, links to whole pages, and code lines of 52 columns at most. Review
measures each page against those limits. The design records in `docs/design/` are outside these
rules.
