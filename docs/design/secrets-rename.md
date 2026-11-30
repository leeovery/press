# Renaming every secret to one convention

> **Revised on 26 Nov, after Lee's challenge.** The new vault and the 14 items are dropped: churn for no real benefit. The vault was only there to avoid the title clashes the item split would cause. Example Secrets and Homelab stay as they are, secure notes in their vault. Apple becomes a section of Example Secrets rather than an item of its own, which reverses decision 3. What remains is fixing names inside the items:
> - **Example Secrets' sections go by issuer:** MCP splits into Refero and Resend, Workflows becomes OpenAI, N8N becomes Acme, and Harvest moves in from Homelab. The two fields with no section, npmrc and composer-auth, get npm and Composer sections.
> - **Fields are kebab-case `<thing>-<kind>`.**
> - **Variables:** four renames, plus Apple's (`APPLE_SIGNING_PASSWORD`; `NOTARYTOOL_PASSWORD` retired).
> - **Homelab is left alone.**
>
> The convention below still applies, apart from rules 1–2 and the item table.

This is the breakdown Lee asked for before he commits to decision 4. It's research only: nothing has changed. It's built from kit 0.5.3's source, every declarations file, a search for consumers (kit-config, `~/.claude`, `~/Code/*`, rc files, LaunchAgents, Raycast, and `gh secret list` across all repos) and a read-only check of the Mac mini. The full report, with every file:line, is in the session transcript, 26 Nov 2026.

## The convention

**1Password**
1. **Vault:** a vault of kit's own, `Kit`. Items titled by vendor (GitHub, Google…) would clash with Login items of the same title in the existing vault, and two items with one title make an `op://` read fail. A separate vault also lets everything be copied before anything switches over.
2. **Items:** one item per issuer, meaning whoever issues and revokes the credential. That's where you rotate it.
   - A file mixing vendors goes under the tool that reads it (npm, Composer).
   - Keys you own go under their kind (GPG, SSH Key).
   - A system you run keeps its own item (Homelab).
3. **Fields:** kebab-case `<thing>-<kind>`. Drop `<thing>` when the item holds only one credential of that kind, and never repeat the item's name. For example, Resend › `alpha-api-key`, Refero › `api-key`.
4. **Labels:** unique within an item. Declarations name a field without its section, so sections only group.
5. **File fields:** named for the file, extension kept. Where a tool fixes an opaque filename, the field gets a descriptive name instead: `app-store-connect.p8` → `AuthKey_<id>.p8`.
6. **Sections:** only where one item mixes systems, which is Homelab alone.

**Environment variables**
7. **Pattern:** `VENDOR_PRODUCT_QUALIFIER_KIND`, derived from the item and field: Acme › `n8n-dev-api-key` → `ACME_N8N_DEV_API_KEY`.
8. **Kinds:** `_TOKEN`, `_API_KEY`, `_PASSWORD` and `_PASSPHRASE`. `_PAT` folds into `_TOKEN`.
9. **Tool-fixed names stay,** and their note says `tool-fixed: <tool>`. A name counts as tool-fixed only if the tool reads the shell environment itself. A variable kit hands to an MCP server follows the convention on the outside.
10. **Qualifier abbreviations** follow the vendor's own: `RWY` stays.

**Files and blocks**
11. **Files:** under `~/.config/<vendor-or-tool>/`, unless a tool fixes the path.
12. **Blocks:** `--as` is the item's title in kebab-case, the same in every machine's file.

## What changes

Outside the Apple redesign, only four environment variables change name. Everything else moves inside 1Password and keeps its variable or file name, and `kit secret sync` proves each such move by reporting "0 changed".

| New item (vault Kit) | Fields | Variable or file changes |
|---|---|---|
| GitHub | `cli-token`, `composer-token`, `homebrew-token`, `release-dispatch-token` | `COMPOSER_PAT` → `GITHUB_COMPOSER_TOKEN`. `GH_TOKEN`, `HOMEBREW_GITHUB_API_TOKEN` and `CICD_PAT` stay. |
| Apple Developer | `signing-password`, `developer-id.p12`, `apple-development.p12`, `app-store-connect.p8` | `DEVELOPER_ID_P12_PASSWORD` → `APPLE_SIGNING_PASSWORD`. `NOTARYTOOL_PASSWORD` is retired. The `.p8` is declared for the first time. |
| Acme | `n8n-dev-api-key`, `n8n-rwy-api-key`, `n8n-prod-api-key` | none |
| Resend | `alpha-api-key`, `beta-api-key`, `gamma-api-key` | `RESEND_API_KEY_*` → `RESEND_*_API_KEY` (three) |
| Refero | `api-key` | none |
| Google | `vision-api-key` | none |
| OpenAI | `ledger-credentials.json` | none (Ledger's and workflows' fixed paths) |
| npm | `npmrc` | none |
| Composer | `auth.json` | none |
| TablePlus | `connections.tableplusconnection`, `export-password` | none |
| GPG | `secret-key.asc`, `passphrase` | none |
| Harvest | `credentials.json` | `~/.config/homelab/creds/harvest.json` → `~/.config/harvest/credentials.json` |
| Homelab (kept, moved to Kit) | Fields renamed to `<service>.json` (one for each of the home network's services); `cloudflare.ini` | none (the paths stay). Block `homelab-network` → `homelab`. |
| SSH Key (was "Old SSH Key") | `private_key`, `public_key` (fixed by 1Password) | none; it gets a block of its own |

**The consumers that must change:**
- `COMPOSER_PAT`: `shared/home/.omz/composer.zsh:5`. Use a fallback during the switch.
- `RESEND_*`: the three `[claude mcp]` lines in the macbook declarations. `kit apply` rewrites `~/.claude.json`; restart those Claude sessions afterwards.
- Harvest: the harvest skill's `harvest.sh:4` and `SKILL.md:14`.
- The Apple variable: the signing step, `press config.toml`, press's messages and tests, and two project docs.
- Docs and memories naming "Example Secrets": these are updated afterwards and have no runtime effect.

**Never touched:** launchd jobs. None reads a secret on either Mac.

## Migration, so nothing breaks

0. **Before anything:**
   - Settle the judgment calls.
   - Check for title clashes and list the labels in 1Password, without printing any values.
   - Back up `~/.secrets.zsh`.
   - Finish the rename before the Studio's folder is copied from macbook.
1. **Copy, never move:** make the Kit vault and copy each item into it, renamed. Compare every value old against new with `cmp`, printing nothing. To roll back, delete the copies.
2. **One commit for every secret that keeps its name:** move the declaration lines into the new blocks, then `kit secret sync`. It must report **0 changed**. To roll back, `git revert`.
3. **The four renamed variables:**
   - Add the new names beside the old ones.
   - Switch composer.zsh (with the fallback) and the MCP lines, then `kit apply`.
   - Verify Composer resolves a private Acme package, and that Resend answers in each project after a restart.
   - Only then `kit secret remove` the old names.
4. **Harvest:** the new path, the skill switched, verified with `harvest.sh me`, then the old file removed.
5. **Apple:** the redesign's own commit. The variable, the step and press's config switch together, verified with `press check`. `NOTARYTOOL_PASSWORD` goes only once notarising with the App Store Connect key works.
6. **Each machine:**
   - Mac mini: `kit secret sync` with someone at its screen to approve 1Password. Expect 0 changed.
   - Studio: `kit machine add studio --from macbook`, but only after steps 2–5.
   - vm-test: retired.
7. **Retire the old:** after every Mac reports clean for a day, **archive** (don't delete) the old vault's copies of Example Secrets, Homelab and Old SSH Key. A missed reader then fails loudly, and unarchiving undoes it. Delete them about 30 days later.

kit has no `secret move`, so this is done by hand with kit's existing commands. A `kit secret move` that copies, reads back and rewrites references would make future renames one command. That's for later.

## Judgment calls (recommendation first)

1. A `Kit` vault: yes.
2. `_PAT` → `_TOKEN`: yes.
3. Keep `RWY`: yes.
4. Items by issuer (14 in place of 3), with npm and Composer separate: yes.
5. Fields named without their section: yes.
6. OpenAI stays a file (Ledger's credentials.json), not `OPENAI_API_KEY` in every shell: yes.
7. Harvest out of Homelab, and the Homelab fields that only a person reads renamed to kebab-case in the same pass: yes.
8. "Old SSH Key" → "SSH Key", with a block of its own: yes.
9. `CICD_PAT` keeps its name, since phase 2 retires it. Remove it from the repos that don't use it: yes.
10. Retire vm-test: yes, unless you still use it.
11. Timing: everything before the Studio's folder is made from macbook. Dev secrets stay out of shared, so they don't reach the Mac mini.

## Also found

- `gh-ci-secret-sync` targets leeovery/kit, which neither holds nor uses `CICD_PAT`.
- `macbook/home/.omz/claude.zsh:16–17` wrongly says switchboard's tokens come from kit.
- A stale worktree, `~/.config/kit/.claude/worktrees/side-panel`, holds old secrets blocks.
- SitRep's cask is still declared behind the Homebrew token, though SitRep went public on 18 Nov.
