# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.2.0] - 2026-12-01

Drop support for schema 1 project files, so press reads only schema 2 `.press.toml`.

💥 Breaking
- Schema 1 `.press.toml` files (no `schema` key) are no longer read — rewrite them in schema 2 as `press agent project` shows.
- Old tags whose `.press.toml` is schema 1 can no longer be rebuilt or published — release the next version on schema 2.
- Schema 1 `[tap]` patching of the tap's own file is gone — commit the tap file as a template and use `[output.formula]` or `[output.cask]`.
- Schema 1 App Store projects are no longer archived from the checkout — archives now build in a fresh worktree, so list git-ignored build files under `worktree_include`.

✨ Added
- `press check` verifies every `worktree_include` file is present in the checkout and its links resolve, before other checks read build settings.

🔧 Changed
- Error messages and `press check` output now refer only to schema 2 keys, such as `xcode.project` and `xcode.scheme`.
- `press agent` and the `press agent project` guide no longer include schema 1 migration material.

🐛 Fixed
- Releasing with a publish dry run before `prepare` is now explained in the guide, including that `press check <version>` is the check until then.
- The release guide now says to list `.mint.toml` in the release hooks, so `publish` doesn't rebuild the tag after the push.

## [0.1.0] - 2026-12-01

Initial release.
