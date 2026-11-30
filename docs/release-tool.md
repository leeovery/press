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
git tag -a "v$v" -m "v$v"
git push origin HEAD "v$v"
gh release create "v$v" --verify-tag
# Upload the release, then tell the tap
press run publish "$v"
```

Run it as `./release 1.4.0`.

## What happens

- `press check` runs first and changes nothing. A keychain that won't open stops the release in seconds, and so does a missing key.
- `press run prepare` builds and keeps the release, and stops your tool before the tag if anything fails.
- Your tool then tags `v1.4.0`, after any commit of its own, such as the changelog. It pushes the tag and makes the GitHub release.
- `press run publish` uploads the kept release to that GitHub release, then pushes the formula or cask to your tap.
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

  `VERSION` stands for mint's `version_file`. If that file holds more than the version, list it as `{ path, line }`, with mint's `version_pattern` as the line.

- Make `press run prepare` the last command before the tag. mint commits whatever a `pre_tag` command leaves in the tree, and a commit beyond the bookkeeping makes publish build the tag again.
- Your tool makes the GitHub release, and press uploads to it. With mint, keep `publish` on. If no GitHub release exists, press refuses, and the `fix:` line gives the `gh release create` command.
- press tags `v{version}` unless `.press.toml` names another `tag` pattern. Your tool must tag the same way. mint does, with the default `tag_prefix` of `v`.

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
