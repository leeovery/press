# Phase 1: Apple signing and secrets, made coherent

This is what phase 1 builds before the Mac Studio arrives:
- fresh Apple credentials;
- coherent names in Example Secrets;
- one kit step for signing;
- the current press on the new names;
- Ferry's first tagged release to close it.

Phase 2, press rebuilt in Go in its own repo, gets a spec of its own. The decisions behind this are in `docs/design/design.md`, and the rename research in `docs/design/secrets-rename.md`.

Each line ends with where it comes from. "Claude's proposal" marks anything you haven't explicitly agreed. Tick what you agree with, comment on anything else, and tell me in the chat when you've left comments.

## 1. Credentials

### 1.1 What signs what

1.1.1 Four credentials cover everything: the Developer ID identity, the Apple Development identity, the App Store Connect key and the signing password. [docs/design/design.md, the design in short]

1.1.2 A new Developer ID Application certificate is made now and every Mac release signs with it. It is valid until 26 Dec 2027, so it renews yearly, which 2.1.7 warns of. [Lee, 26 Nov: decision 2]

1.1.3 The current Developer ID certificate is left to expire on 1 Feb 2027 and never revoked, because revoking it can stop software already shipped with it from launching. [Claude's proposal]

1.1.4 One Apple Development certificate is shared by every Mac through 1Password. It is the one Xcode made on 25 Nov 2026, valid until 25 Nov 2027, and Xcode archives iOS apps with it. [Lee, 26 Nov: decision 2]

1.1.5 A new App Store Connect team key is made with Admin access, named "press". It does uploads, cloud signing, API queries and notarisation. [Lee, 26 Nov: decision 2]

1.1.6 The current App Store Connect key ("Old Key (Admin)") is revoked once press has released with the new one. [Lee, 26 Nov: decision 2]

1.1.7 Notarisation signs in with the App Store Connect key, which retires the app-specific password, the notary keychain profile and the hardcoded Apple ID. [Lee, 26 Nov: decision 1]

1.1.8 Apple Distribution stays cloud-managed by Xcode, through the App Store Connect key, and nothing of it is kept on a Mac. [Ferry's DESIGN.md, TestFlight]

1.1.9 The team ID, the key ID and the issuer are not secrets. They live once, in press's config, and nothing else repeats them. [docs/design/design.md, the design in short]

### 1.2 1Password

1.2.1 Example Secrets and Homelab stay as they are: secure notes in their vault, with no new vault and no new items. [Lee, 26 Nov: the smaller rename]

1.2.2 Example Secrets' Apple section holds `signing-password`, `developer-id.p12`, `apple-development.p12` and `app-store-connect.p8`. [Lee, 26 Nov: the smaller rename]

1.2.3 The signing password keeps its current value, renamed only, so the signing keychain needs no rebuilding. Both .p12s are exported with it. [Claude's proposal]

1.2.4 Example Secrets' sections are grouped by issuer:
- MCP splits into Refero and Resend.
- Workflows becomes OpenAI.
- N8N becomes Acme.
- npmrc moves into a new npm section, and composer-auth into a new Composer section.
- Harvest moves in from Homelab.

[docs/design/secrets-rename.md, revised]

1.2.5 Fields are named in kebab-case as `<thing>-<kind>`, never repeating their section's name. A file field keeps its extension. [docs/design/secrets-rename.md, the convention]

1.2.6 The field renames:

- `GitHub/gh-cli-pat` → `GitHub/cli-token`
- `GitHub/composer-pat` → `GitHub/composer-token`
- `GitHub/homebrew-pat` → `GitHub/homebrew-token`
- `GitHub/release-dispatch-pat` → `GitHub/release-dispatch-token`
- `Apple/developer-id-p12-password` → `Apple/signing-password`
- `MCP/refero-api-key` → `Refero/api-key`
- `MCP/resend-api-key-alpha` → `Resend/alpha-api-key`
- `MCP/resend-api-key-beta` → `Resend/beta-api-key`
- `MCP/resend-api-key-gamma` → `Resend/gamma-api-key`
- `N8N/dev-api-key` → `Acme/n8n-dev-api-key`
- `N8N/runway-api-key` → `Acme/n8n-rwy-api-key`
- `N8N/prod-api-key` → `Acme/n8n-prod-api-key`
- `Workflows/credentials` → `OpenAI/ledger-credentials.json`
- `npmrc` → `npm/npmrc`
- `composer-auth` → `Composer/auth.json`
- `TablePlus/connections` → `TablePlus/connections.tableplusconnection`
- `GPG/key` → `GPG/secret-key.asc`
- Homelab `Mini/harvest` → Example Secrets `Harvest/credentials.json`

[docs/design/secrets-rename.md, the rename table]

1.2.7 `Apple/notarytool-password` is deleted once notarising with the App Store Connect key works, and the app-specific password behind it is revoked at appleid.apple.com. [Lee, 26 Nov: decision 1]

### 1.3 Variables and files

1.3.1 Environment variables follow `VENDOR_PRODUCT_QUALIFIER_KIND`. The kinds are `_TOKEN`, `_API_KEY`, `_PASSWORD` and `_PASSPHRASE`. A name fixed by the tool that reads it stays, and its declaration says `tool-fixed: <tool>`. [docs/design/secrets-rename.md, the convention]

1.3.2 Five variables change:
- `DEVELOPER_ID_P12_PASSWORD` → `APPLE_SIGNING_PASSWORD`
- `COMPOSER_PAT` → `GITHUB_COMPOSER_TOKEN`
- `RESEND_API_KEY_ALPHA` → `RESEND_ALPHA_API_KEY`
- `RESEND_API_KEY_BETA` → `RESEND_BETA_API_KEY`
- `RESEND_API_KEY_GAMMA` → `RESEND_GAMMA_API_KEY`

`NOTARYTOOL_PASSWORD` is retired. [docs/design/secrets-rename.md, revised]

1.3.3 The .p12s stay at `~/.config/apple/`. kit writes the .p8 to Apple's own path, `~/.appstoreconnect/private_keys/AuthKey_<key id>.p8`. Harvest's file moves to `~/.config/harvest/credentials.json`. [docs/design/secrets-rename.md, the rename table]

1.3.4 Signing's secrets and step are declared for the MacBook only, and the Studio gets them by being made from the MacBook's declarations once phase 1 is done. The shared declarations would also put them on the Mac mini, which never releases. [Claude's proposal]

## 2. The kit step

### 2.1 apple-signing

2.1.1 One step, `apple-signing`, replaces `developer-id`, `notarytool` and `apple-development`. [Lee, 26 Nov: one step, everything in it]

2.1.2 The step makes the signing keychain, `~/Library/Keychains/signing.keychain-db`, if it's missing:
- opened with `APPLE_SIGNING_PASSWORD`;
- set never to lock;
- first on the search list.

It never deletes, locks or remakes a keychain that's already there. [developer-id step, today]

2.1.3 It imports the Developer ID and Apple Development identities from their .p12s. Each keychain holds one valid identity of each kind. [developer-id step, today; docs/design/design.md]

2.1.4 It removes the stale certificates of each kind, as a renewal leaves the old one, without removing a key another certificate still uses. [developer-id and apple-development steps, today]

2.1.5 It lets codesign use both keys with no dialog, through the partition list, and leaves a note for each certificate so its check can tell this was done. It grants codesign alone; productbuild, which nothing uses, is dropped. [developer-id step, today; audit, 26 Nov]

2.1.6 Its check proves:
- the password opens the keychain, and the keychain never locks;
- both identities are there, valid and alone of their kind;
- both partition notes are there;
- the keychain is first on the search list.

[developer-id step, today]

2.1.7 Its check names any identity that expires within 30 days, in the first line `kit status` shows. [Lee, 26 Nov: the expiry warning in the design]

Left to the builder: the step's internal helpers, and how it shares code between the two identities.

### 2.2 Retired

2.2.1 The `developer-id`, `notarytool` and `apple-development` steps, and their declarations, are deleted from kit-config. [Lee, 26 Nov: one step]

2.2.2 The old notary profiles, `sitrep` and `notarytool`, are deleted from every keychain that holds them. [audit, 26 Nov]

2.2.3 The spare Apple Development certificate in the login keychain, which has no key, is deleted. [audit, 26 Nov]

2.2.4 vm-test, the Studio rehearsal copy whose files have drifted, is removed from kit-config. [docs/design/secrets-rename.md, judgment call 10]

## 3. press on the new names

### 3.1 Only what the new credentials need

3.1.1 Phase 1 changes press only where the new credentials make it. Its redesign waits for phase 2. [Lee, 26 Nov: decision 6]

3.1.2 press reads the signing password from `APPLE_SIGNING_PASSWORD`. [1.3.2]

3.1.3 press notarises with the App Store Connect key. The key's ID, issuer and path move from `[appstore]` to an `[app_store_connect]` section that both routes read, and `[notary]` goes. [Claude's proposal]

3.1.4 The App Store archive signs from the signing keychain by name, as its check does, so the check and the archive can't disagree. [audit, 26 Nov: press finding 1]

3.1.5 press's fix hints name `kit status apple-signing`. [2.1.1]

3.1.6 press's tests use made-up team, certificate and key values, not the real ones, ahead of the repo going public. [audit, 26 Nov: press smells]

## 4. Order and proof

### 4.1 The order

4.1.1 The renames that keep their variable or file land first. The fields are renamed in Example Secrets, then every declaration follows in one commit. `kit secret sync` must report 0 changed. [docs/design/secrets-rename.md, migration step 2]

4.1.2 Next, the four non-Apple variables:
1. The new names are added beside the old ones.
2. Composer reads either name while they switch.
3. The Resend MCP servers are applied again, and those Claude sessions restarted.
4. The old names are removed only once Composer and Resend are proven working.

[docs/design/secrets-rename.md, migration step 3]

4.1.3 Harvest moves next, proven with `harvest.sh me` before its old file is removed. [docs/design/secrets-rename.md, migration step 4]

4.1.4 Apple lands in one commit: the credentials in Example Secrets, `apple-signing`, the retired steps and press. [docs/design/secrets-rename.md, migration step 5]

4.1.5 The Mac mini syncs once, with you at its screen to approve 1Password. Expect 0 changed. [docs/design/secrets-rename.md, migration step 6]

4.1.6 Ferry's first tagged release, 0.3.0, run over SSH, closes phase 1. [Lee, 26 Nov: decision 6]

4.1.7 The Studio is made from the MacBook's declarations only after 4.1.1 to 4.1.5. [docs/design/secrets-rename.md, judgment call 11]

### 4.2 Proof

4.2.1 `kit status` is clean on the MacBook and the Mac mini. [docs/design/secrets-rename.md, migration]

4.2.2 A real `press prepare` of Switchboard, with no upload, runs over SSH and signs with the new Developer ID. It notarises with the App Store Connect key, asking nothing. [Claude's proposal]

4.2.3 A real `press check` of Ferry passes over SSH, and the release in 4.1.6 reaches TestFlight as VALID. [Claude's proposal]

4.2.4 Until 4.1.4 lands, the old variables and steps stay in place. Reverting that commit and syncing puts every Mac back as it was. [Claude's proposal]

### 4.3 What you do by hand

4.3.1 Make the new Developer ID Application certificate on developer.apple.com. Only the account holder can. I make the key and the signing request on this Mac, so the private key never leaves it unencrypted. [Claude's proposal]

4.3.2 Make the new App Store Connect key in App Store Connect, then revoke the old one once 4.1.6 has passed. [1.1.5, 1.1.6]

4.3.3 At the Mac, allow the export of the Apple Development identity from the login keychain, when macOS asks on screen. [1.1.4]

4.3.4 Approve the 1Password writes with Touch ID at the Mac. [1.2]

4.3.5 Revoke the app-specific password at appleid.apple.com once 4.2.2 has passed. [1.2.7]

## 4-S. Scenarios for §4

4.S1 Given phase 1 has landed, when you run `./release` in Ferry over SSH, then press signs the archive from the signing keychain and nothing asks for a password. (2.1.2, 3.1.4)

4.S2 Given the Developer ID certificate expires in 20 days, when `kit status` runs, then its line for apple-signing names the certificate and the date. (2.1.7)

4.S3 Given a new Mac made from the MacBook's declarations, when `kit apply` runs, then it makes the signing keychain with both identities, and `press check` passes on a Mac project and on Ferry. (1.3.4, 2.1.2, 2.1.3)

4.S4 Given a renamed field, when `kit secret sync` runs on the MacBook, then it reports 0 changed. (4.1.1)
