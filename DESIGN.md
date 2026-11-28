# press: the redesign of Apple signing and releases

Board: sitrep session sr-jcfbs2 ("Redesign Apple signing and press", project Press).

## Why

Ferry's first release over SSH (26 Nov 2026) failed signing. Then two repairs went in opposite directions within an hour. Lee asked to step back. Signing, secrets and press had each grown one fix at a time:

1. Homebrew signing.
2. The SSH problem, solved with a separate keychain.
3. press replacing each project's own scripts.
4. iOS, bolted on.

He wants everything coherent before the Mac Studio arrives (due 27 Nov to 4 Dec): naming, credentials, the kit step, and press's pipelines. "Create this as if it's being designed now."

## What the audits found (26 Nov)

**Credentials:**
- One password does three jobs under a name from its first (`DEVELOPER_ID_P12_PASSWORD`).
- "notarytool" names the tool, the step, the profile and an env var.
- The App Store Connect key is a hand-placed `.p8`, with its IDs only in press's config.
- The Developer ID certificate expires on 1 Feb 2027, and nothing warns.
- Signing is declared only in `macbook/`. vm-test's copies have drifted.
- Leftovers:
  - old notary profiles
  - a spare Apple Development certificate
  - `-T productbuild`
  - SitRep's stale cask token guard
  - `CICD_PAT` in mint and switchboard

**press:**
- The build side is config-driven; the ship side isn't.
  - The tap workflow is a per-tool `if/elif` with `sed`.
  - `[binary]` assumes Go.
  - The mint coupling is hard-coded.
- The App Store route is a subclass of the Mac route, blocked by name lists. Its check signs from the signing keychain, but the archive lets xcodebuild pick a key off the search list.
- One file of 2,481 lines, copied per machine, with identifying values in its tests.
- Three release routes in use: press, portal's scripts, and tick's GoReleaser in CI.

## Decisions (Lee, 26 Nov)

1. **Notarise with the App Store Connect key.** This retires the app-specific password (`NOTARYTOOL_PASSWORD`), the hardcoded Apple ID, the notary profile and the `notarytool` step.
2. **Fresh credentials:**
   - A new Developer ID Application certificate, so the February expiry goes away. Apple issued it for about 13 months (to 26 Dec 2027), not 5 years as first claimed.
   - A new App Store Connect team key (Admin), named for press, with the old key revoked.
   - One Apple Development certificate carried across Macs in 1Password.
3. **A dedicated 1Password item, "Apple Developer",** holding four secrets:
   - `developer-id.p12`
   - `apple-development.p12`
   - `app-store-connect.p8`
   - the signing password, `APPLE_SIGNING_PASSWORD`
4. **One naming convention for every secret.** Lee approved it in principle but wants a clear breakdown of the rename, done carefully so nothing breaks, before committing. The breakdown is in progress.
5. **Both Macs release:** the signing step, press and its config go in the shared declarations.
6. **Two phases:**
   - **Phase 1, before the Studio:** credentials, 1Password, naming, one kit step (`apple-signing`), and the current Python press updated to the new names. Ferry's first release closes it.
   - **Phase 2:** press rebuilt in Go in this repo, as a redesign. A project becomes a set of outputs (formula, cask, TestFlight, Mac App Store later). One worktree build model, with declared untracked files. The archive signs exactly as the check does. Config in three layers: project, account, machine. A schema version. A generic tap workflow that writes formulae and casks from config. A real-tools smoke test. press releases itself through mint. Phase 2 starts from a spec Lee reviews.
7. **tick and portal move onto press in phase 2,** and the leftover `CICD_PAT` goes.
8. **The repo starts private,** as leeovery/press, and goes public when press is ready to release.
9. **A proper README comes last,** once press is designed and built, following the readme-and-docs skill and the layout of Lee's other projects.
10. **press is released with mint, and press dogfoods itself:**
    - press's `.mint.toml` hooks run press, as every other tool's do.
    - Each release is signed with Developer ID and notarised, then shipped as a Homebrew formula from the tap, as Switchboard is.
    - **Bootstrap:** today's Python press can already build, sign, notarise and tap a Go binary, so it releases the first Go press. From then on, the installed press releases the next version.
    - **Recovery:** if an installed press is broken, `go run ./cmd/press` from the checkout releases the fix.
    - **The new code also runs on itself before the tag:** pre_tag runs the checkout's own `press check` against press's config. Ideally it also runs the real-tools smoke test. A new build that can't handle its own release then fails before it ships.

## The design, in short

**Credentials, each named for its job:**

| Credential | Does | Lives |
|---|---|---|
| Developer ID Application | signs Mac software shipped outside the App Store | `.p12` in 1Password → the signing keychain |
| Apple Development | Xcode's iOS archive | `.p12` in 1Password → the signing keychain |
| App Store Connect key | upload, cloud signing (Apple Distribution), API, notarisation | `.p8` in 1Password → Apple's path |
| `APPLE_SIGNING_PASSWORD` | opens the signing keychain and every `.p12` | 1Password |

- **Non-secret facts,** the team ID, key ID and issuer, live once, in press's account config.
- **kit step `apple-signing`:**
  - makes the signing keychain: never locks, first on the search list;
  - imports both identities and sets their partition lists;
  - removes stale certificates;
  - warns 30 days before any certificate expires.

  It replaces `developer-id`, `notarytool` and `apple-development`.

## Status

- **26 Nov:** all decisions approved. The rename was cut back after Lee's challenge: no new vault and no new items. Apple becomes a section of Example Secrets (see `docs/secrets-rename.md`, revised).
- **Phase 1 landed, 26 Nov:** 1Password renames, the field renames, the new variable names, Harvest, and the Apple commit (`apple-signing`, press on the new names) are on kit-config's main, each proven. Over SSH, `press check` passes for Ferry and Switchboard, and Switchboard's `press prepare 0.0.0-check` signed with the new Developer ID (11111111…) and notarised with key KEY1234567. What's left: Ferry's 0.3.0 release (Lee), the Mac mini sync (4.1.5), and the cleanup in `docs/phase-1-cleanup.md`.
- **Phase 1 spec:** `docs/phase-1.md`, under review on a spec-review page. Its store is seeded from git; the build data is in the session scratchpad.
- **Phase 2:** started on 26 Nov in parallel with phase 1, at Lee's word ("just get on with it, run it all in parallel"; no review of the plan needed). The GitHub repo leeovery/press was created private. The plan is `docs/phase-2-plan.md` (slices F1 → F2 → wave 2 A–E, T, R, S → H → J bootstrap → K, L, M, N, O → Z). Building orchestrated from the worktree `.claude/worktrees/go-press` (branch `go-press`): F1 and T (homebrew-tools, worktree `~/Code/homebrew-tools-write-formula`) started 26 Nov.
- **Go skills (Lee, 26 Nov):** installed with agntc (`agntc add leeovery/agentic-skills/go --all`), never copied, and every slice keeps to them as Portal and Switchboard do. Every implementer and reviewer brief says to read them. The orchestrate process governs the build: two reviews a slice, fixes back to the same agent, draft PRs until reviewed, the full suite once per PR.
- **Merging (Lee, 26 Nov):** Claude merges press's own PRs and the tap's (homebrew-tools) once each passes its two reviews, and never hands Lee the merge. kit-config and the projects wait for Lee's word to push.
- **Before the repo goes public (Lee, 28 Nov; slice P):** the private repo is renamed `leeovery/press-archive` and kept private, holding the history before F1, the old pull requests and the real values. A new public repo takes `leeovery/press`, which the module path, the formula and the tap need, and its history starts at F1's commit: what came before is left out of it, kept in the archive. `DESIGN.md`, `docs/phase-1*.md`, `docs/secrets-rename.md` and `tools/`, phase 1's records, stay in press, cleaned: every real account value in them is a placeholder, at HEAD and in every revision since F1, and nothing moves to kit-config. `scripts/personal-data-scan` skips nothing but itself.
- **Ferry:** its first release (0.3.0) waits for phase 1. Its `./release` is back to mint init's version.
- **Already in kit-config (pushed), to be replaced by `apple-signing`:**
  - the `apple-development` step and its declaration;
  - press reading the development identity from the signing keychain.
