# Before the tag: problems found while they're cheap

A tag is public, and hard to take back once it's pushed. So press does the slow work, and the
work most likely to fail, before your release tool tags. It builds, signs and notarises the
release, and checks what publishing will need. Then it keeps the release. If anything fails,
nothing is public yet: you fix it and run again.

## Try it

```bash
# Check what the whole release needs
press check 1.4.0
```

Among other lines, `press check` prints these for the project:

```text
widget
  tag               v1.4.0
  bookkeeping       CHANGELOG.md
  checkout          clean at 1a2b3c4, but for the bookkeeping; v1.4.0 is free
  github            acme/widget, from origin
  tap               git@github.com:acme/homebrew-tap.git, Formula/widget.rb from packaging/homebrew/widget.rb
```

Each line is something press checked:

- `checkout`: the checkout has no changes beyond the bookkeeping, and the tag `v1.4.0` isn't made yet.
- `github`: the `origin` remote names a GitHub repository, which `github-release` uploads to.
- `tap`: the tap answers, and the formula template fills.
- Under `the Mac`, above these: the signing keychain opens, and the App Store Connect key signs in.

Your release tool may change some files between the build and the tag, such as the changelog.
List them as the bookkeeping in `.press.toml`:

```toml
# In .press.toml, beside the rest
bookkeeping = [
  "CHANGELOG.md",
  { path = "app.yml", line = "version: {version}" },
]
```

Then build the release, before the tag:

```bash
# Build, sign, notarise and keep 1.4.0
press run prepare 1.4.0
```

If the tag is made already, press stops before it builds:

```text
press: v1.4.0 is tagged already, so HEAD isn't what's to be tagged
fix: build the tag: press run prepare 1.4.0 v1.4.0 builds it
```

## What happens

- press builds the one commit whose `.press.toml` it read, HEAD unless you give a ref, in a fresh worktree in the cache.
- A build of HEAD stops if the checkout has changes or HEAD has moved. It checks before it builds, and again after it builds and before it keeps.
- `press run prepare` checks what every workflow of the process needs first, so a publishing problem stops the release before the tag.
- `notarise` waits for Apple's verdict, so a build Apple refuses stops here, with Apple's log.
- `keep` stores the release with its commit, and refuses a build Apple hasn't notarised since it was signed.
- After the tag, publish reads the tag's `.press.toml`, and sends the kept release only if it fits the tag. If it doesn't fit, publish builds the tag again first.

## Good to know

- A whole path, which may be a folder, may change in any way. A file with a line pattern may change only on the lines the pattern matches, and only to the release's version. That file must exist at the commit built, holding a version where the pattern matches.
- The clean check leaves the bookkeeping out too, so your release tool may write those files before `prepare` runs.
- A line pattern holds `{version}` once, with text beside it. `.press.toml` itself can't be listed, because a change to it changes what's built.
- The kept release fits the tag if it was built from the tag's commit or one before it. The tag must also change nothing since then beyond the bookkeeping:

  | Since the build, the tag changes | The kept release |
  |---|---|
  | Nothing | Fits |
  | A path listed whole | Fits |
  | A listed line, to `1.4.0` | Fits |
  | Any other file or line | Doesn't fit |

  Building the tag again signs and notarises it anew. So if the GitHub release already lists any of its files, press refuses.

## Reference

| Page | What it covers |
|---|---|
| [`.press.toml`](reference/press-toml.md) | `bookkeeping`, `tag` and `worktree_include` |
| [`press check`](commands/check.md) | Every line it prints |
| [`press run`](commands/run.md) | Workflows, refs and `--dry-run` |
| [Troubleshooting](troubleshooting.md) | What each refusal means |

## Related

- [Your release tool: two hooks run the whole release](release-tool.md)
- [Finishing a release: rerun only what failed](finishing-a-release.md)
- [Processes: your release steps, named once in config](processes.md)
