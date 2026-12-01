# Your release tool: two hooks run the whole release

press doesn't replace the tool you release with. That tool still bumps the version, writes the
changelog, tags and pushes. It calls press twice: `press run prepare` before the tag, and
`press run publish` after it. Everything from the build to the tap then lives in press, so no
project needs a release script of its own.

## Try it

With [mint](https://github.com/leeovery/mint), the hooks go in `.mint.toml`:

```toml
[release.hooks]
preflight = ['press check "$MINT_NEW_VERSION"']
pre_tag = ['press run prepare "$MINT_NEW_VERSION"']
post_release = [
  'press run publish "$MINT_NEW_VERSION"',
]
```

Any other tool works the same way. For example, a short script that tags:

```sh
#!/bin/sh
set -e
v="$1"
# Check the Mac, the config and the checkout
press check "$v"
# Build, sign, notarise and keep
press run prepare "$v"
# Tag, push, and make the GitHub release
git tag -a "v$v" -m "v$v"
git push origin HEAD "v$v"
gh release create "v$v" --verify-tag \
  --notes-from-tag
# Upload the release, then tell the tap
press run publish "$v"
```

Save it as `release`, make it executable, and run `./release 1.4.0`. The `--notes-from-tag` flag
takes the notes from the tag, so `gh` asks for none.

## What happens

- `press check` runs first and changes nothing. A keychain that won't open stops the release in seconds, and so does a missing key.
- `press run prepare` builds and keeps the release, and stops your tool before the tag if anything fails.
- Your tool then tags `v1.4.0`, after any commit of its own, such as the changelog. It pushes the tag, and makes the GitHub release if the process runs `github-release` or `tap`.
- `press run publish` uploads the kept release to that GitHub release, then pushes the formula or cask to your tap. An App Store project publishes with `testflight` instead, and needs no GitHub release.
- Each hook passes the version as an argument. press reads none of the variables a release tool sets, so `$MINT_NEW_VERSION` reaches press only through the hook.

## Good to know

- If your tool commits between `prepare` and the tag, list each file the commit changes in `bookkeeping`. For mint, list these:

  ```toml
  # In .press.toml, beside the rest
  bookkeeping = [
    "CHANGELOG.md",
    ".mint.toml",
    "VERSION",
  ]
  ```

  `VERSION` stands for the `version_file` in `.mint.toml`. If that file holds more than the version, list it as `{ path, line }`, with the `version_pattern` as the line. That works only if the pattern holds `{version}` once, with text beside it; otherwise list the file whole. The file must already exist, holding a version, when `prepare` builds.

  List `.mint.toml` even if your past release commits never touched it. On a release you attend, mint makes a commit that holds only `.mint.toml` whenever its exclusion check records an answer. That commit, "release-notes path answers", lands after `pre_tag`, so after `prepare`, and before the tag. If `.mint.toml` isn't listed, publish builds the tag again after the push.

- Make `press run prepare` the last `pre_tag` command. A command before it that leaves files makes `prepare` refuse the checkout. mint commits what the commands after it leave, beyond the bookkeeping, so publish builds the tag again.
- If the process runs `github-release` or `tap`, your tool makes the GitHub release, and press uploads to it. With mint, keep `publish` on. If no GitHub release exists, press refuses, and the `fix:` line gives the `gh release create` command.
- press expects the tag `v{version}`, unless `.press.toml` names another `tag` pattern. Your tool must make that tag. mint does, with the default `tag_prefix` of `v`.

## Reference

| Page | What it covers |
|---|---|
| [Environment](reference/environment.md) | The variables press reads, and the hooks |
| [`press run`](commands/run.md) | Workflows, refs and `--dry-run` |
| [`press check`](commands/check.md) | What the first hook checks |
| [`.press.toml`](reference/press-toml.md) | `bookkeeping` and `tag` |

## Related

- [Before the tag: problems found while they're cheap](before-the-tag.md)
- [Finishing a release: rerun only what failed](finishing-a-release.md)
- [First release: set up a project and ship it](first-release.md)
