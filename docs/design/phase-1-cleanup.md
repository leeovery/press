# Phase 1: Apple account cleanup

Lee, 26 Nov: "let's do cleanup where appropriate. I don't want a load of old shit lying around in my Apple account."

| Item | Decision | Done |
|---|---|---|
| Development certificate CERT000001 (serial 000000…, SHA-1 33333333…). Its key was on no Mac. | Revoked through the API, and its copy deleted from the login keychain. | 26 Nov |
| Development certificate CERT000002 (SHA-1 22222222…). It has its key. | Kept: it's the shared Apple Development identity that goes into 1Password. | — |
| Developer ID Application CERT000003 (the old one, expires 1 Feb 2027) | Kept until it expires: revoking it can stop already-installed releases from launching (spec 1.1.3). | expires 1 Feb 2027 |
| Developer ID Application CERT000004 (new, 26 Dec 2027) | Kept: every Mac release signs with it. | — |
| Distribution Managed (cloud, made by an API key) | Kept: Xcode's cloud signing uses it for TestFlight. | — |
| App Store Connect key "Old Key (Admin)" OTHER12345 | Revoke once Ferry's 0.3.0 is on TestFlight with the new key (spec 4.3.2). | done, 26 Nov: revoked after Ferry 0.3.0 reached TestFlight on key KEY1234567; local .p8 trashed |
| The App Manager key THIRD12345 | Already revoked by Lee on 25 Nov. | 25 Nov |
| The app-specific password for notarytool | Notarising with the key works (Switchboard, 26 Nov). Nothing of Lee's needs it: rootshell's `deploy-vpn-host.sh` is upstream's (Kit Knox's), signs with its author's team, and reads its profile from `NOTARY_PROFILE`, which nothing sets. Revoke at account.apple.com. | done: Lee revoked it, and one other (26 Nov) |
| The old notary profiles `sitrep` and `notarytool` in the keychains | Delete (spec 2.2.2). `sitrep` is already gone; `notarytool` was deleted from the signing keychain with Lee's approval; no notary profile is left. | done (26 Nov) |
| The old steps' notes in the signing keychain | Deleted ("kit developer-id: codesign's partition list"). | 26 Nov |
| `DEVELOPER_ID_P12_PASSWORD`, `NOTARYTOOL_PASSWORD`, `COMPOSER_PAT`, `RESEND_API_KEY_*` in `~/.secrets.zsh` | Removed with `kit reconcile … --remove` after each proof. | 26 Nov |
| Homelab's `Mini/harvest` field and `~/.config/homelab/creds/harvest.json` | Deleted and trashed; Harvest reads Example Secrets' copy. | 26 Nov |
| The GitHub composer token (printed into an agent's output on 26 Nov) | Rotate: a new token on GitHub, into Example Secrets `GitHub/composer-token`, old one revoked. | dropped, 26 Nov: Lee chose not to rotate it |
| `~/.phase1-work` (old Developer ID .p12, new key, .p8 copy) | Delete once everything above is done. | done: on no Mac (checked on the Studio and the Mac mini, 1 Dec) |
