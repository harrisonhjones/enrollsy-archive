# enrollsy-archive

A desktop app that keeps a local archive of everything a school posts to a parent's Enrollsy timeline (photos, videos, notes, daily reports) and picks up new posts. It is meant to be shared with other parents, at any school that uses Enrollsy.

Machine-specific notes (the maintainer's paths and project documentation) are in `CLAUDE.local.md`, which is git-ignored; read it too if it exists.

## Layout

| Path | What | In git? |
|---|---|---|
| `internal/enrollsy/` | API client: login, school lookup, children list, timeline pages, file download, JWT expiry. `queries/activities.graphql` is embedded. | yes |
| `internal/archive/` | Archive layout, post JSON, `timeline.md`, `new-items.log`, library summaries for the app | yes |
| `internal/syncer/` | Token renewal and the incremental or full sync loop | yes |
| `internal/config/` | Settings file (`config.json` in the OS user config dir under `enrollsy-archive`); no secrets | yes |
| `internal/creds/` | OS keychain through `zalando/go-keyring` | yes |
| `internal/cli/` | The headless command line | yes |
| `internal/exiftag/`, `internal/autostart/`, `internal/updater/` | Photo details (EXIF), start at sign-in, update checks and install | yes |
| `internal/demo/`, `demo.go` | Demo mode (`--demo`): a made-up school served on 127.0.0.1 from inside the app, with drawn pictures. Uses its own settings folder, keychain service and WebView2 data folder, and sends nothing. All demo names are invented; keep it that way. | yes |
| `scripts/screenshots.mjs`, `scripts/cdp.mjs`, `docs/screenshots/` | README screenshots, taken from a fresh demo through the WebView2 debugging port (`ENROLLSY_ARCHIVE_DEMO_DEBUG_PORT`, demo mode only) | yes |
| `site/`, `.github/workflows/pages.yml` | Landing page on GitHub Pages, deployed by Actions from `main` (no pages branch). The workflow adds `docs/screenshots` and the app icon; downloads link to `releases/latest`. Changes only here don't make a release. | yes |
| `cmd/enrollsy-sync/` | Plain-Go headless binary; cross-compiles with `go build` | yes |
| `main.go`, `archiveservice.go`, `background.go`, `children.go`, `settings.go`, `setup.go`, `frontend/`, `build/`, `Taskfile.yml` | Wails v3 desktop app (vanilla TypeScript frontend). `main.go --headless ...` runs the same CLI. | yes |
| `archive/` | Your family's archive (local only, git-ignored): `<Child>/<YYYY-MM>/<YYYY-MM-DD_HHMMSS>_<type>_<id8>.<ext>`, `<Child>/timeline.md`, `new-items.log`; post JSON in the hidden `.enrollsy-archive/posts/<Child>/<YYYY-MM>/` (visible copies next to photos only if "save raw data" is on) | **no** |
| `capture/` | Browser HAR captures, if one is ever needed; they contain session tokens. Delete them once used. | **no** |

The `internal/` packages have **no GUI imports**; keep it that way so `cmd/enrollsy-sync` cross-compiles with plain `go build`. Keep the archive layout stable so existing archives keep working. In `.gitignore`, family-data patterns are anchored (`/archive/`) because an unanchored `archive/` would also hide `internal/archive/`.

## House rules

- **No family data in git, ever.** That covers children's names, enrollment, company, and parent-account IDs, school names, emails, photos, post JSON, and HAR files. Tests and examples use made-up data. Before every commit, run `git status` and check that nothing under `archive/` or `capture/` is staged.
- **Secrets only in the OS keychain** (Windows Credential Manager, macOS Keychain, Secret Service), under service `enrollsy-archive`: user `token` holds the JWT and user `login` holds `{"email","password"}`. Never log or print tokens or passwords.
- **Network:** the app talks to Enrollsy (`gql.enrollsy.com`, and `app.enrollsy.com` if needed), loads the school's logo from Enrollsy's file host (`enrollsy-serverless-userfiles.s3.amazonaws.com`), checks GitHub releases for updates, and sends one anonymous usage report a day to PostHog (`internal/telemetry`) unless the user turns it off. Nothing else.
- **Usage reports stay anonymous:** a random install ID, never names, the account email, enrollment or parent-account IDs, post content or file names. Counts go in ranges. The school is sent by its Enrollsy ID only. Any new field must be shown by Settings → Show what's sent (it is, automatically, if it goes through `telemetry.Properties`) and listed in the README. `setup_completed` is sent once when setup finishes, only if usage data is on; nothing is ever sent before setup finishes, because the user hasn't seen the switch yet. Local builds have no PostHog key and send nothing.
- **Feedback** is the one exception to "never the email": it carries the account email only when the user leaves "Send my login for follow ups" ticked, and the backend takes it from the settings, not from the window.
- **Error reports** (`internal/telemetry/errors.go`) use the same switch. Only errors `telemetry.Reportable` accepts are sent (not sign-in, network or cancellation), every message and file path goes through `telemetry.Scrub`, and there are per-day limits. New goroutines in the app start with `defer s.crashGuard("<where>")`; report handled errors with `s.reportError(where, err)`.
- **Be gentle with Enrollsy's servers:** pause 0.5 s between requests, fetch 25 posts per page, use incremental sync by default, and keep scheduled checks to a few a day (the settings screen refuses less than 2 hours).
- **Read-only:** the app never calls mutations other than login.
- **Every merge to `main` ships a release** to everyone with auto-update on (the release workflow tags it from Conventional Commit messages: `feat` minor, `!`/`BREAKING CHANGE` major, else patch). Use the right commit type in PR titles, since merge commits and squash titles decide the bump, and don't merge to `main` what isn't ready to ship.
- **Settings writes go through `updateConfig`** (root package), which re-reads the file under a lock, so a long sync never overwrites settings changed meanwhile.

## API essentials

- GraphQL endpoint `https://gql.enrollsy.com/`, with header `Authorization: Bearer <JWT>`. The JWT lasts 14 days; renew it when it's within 2 days of expiry.
- Login: the mutation `authenticateParentAccount(companyId, email, password) { token parentAccount { id } parentAccountAccesses { accessFromParentAccount { id } } }`. The payload's own `id` is always null. A secondary login (such as a spouse's) has `parentAccount: null`, and the family's parent-account ID is `parentAccountAccesses[0].accessFromParentAccount.id`. The JWT's `authId` claim is neither ID. Login needs the school's company ID.
- Schools: `company(where: {slug})` or `company(where: {id})` returns the name, slug, time zone and logo, and needs no sign-in.
- Children: `getParentPortalAccountEnrollees($id: parentAccountId, $companyId)` returns active enrollments. A parent token gets "Unauthorized" on `enrollments` and empty results for other `parentAccounts` filters. GraphQL introspection is disabled. Don't query lists like `parentAccounts` or `enrollments` without filtering to the signed-in parent's own ID.
- Timeline: `getActivitiesAsParentAccount`, a Relay connection, newest first, paginated with `first` and `after`.
- Files: `https://gql.enrollsy.com/file/<URL-encoded key>`. These need no authentication.
- Post types: IMAGE, VIDEO, NOTE, CUSTOM (daily reports: label, time, optional comment), CHECK_IN, CHECK_OUT, ABSENT, PRESENT, ROOM_TRANSFER.

## Building and running

```powershell
go test ./...                           # the root package needs frontend/dist (built by wails3)
go build -o bin/enrollsy-sync.exe ./cmd/enrollsy-sync   # headless CLI
bin/enrollsy-sync.exe sync              # also: init, set-login, children [--add], token-info, sync --full
wails3 build                            # desktop app -> bin/enrollsy-archive.exe (wails3 dev for live reload)
wails3 generate bindings -clean=true -ts -i   # after changing exported service methods
(cd frontend && npx tsc --noEmit -p .)  # type-check the frontend
```

The desktop exe is a GUI-subsystem binary on Windows, so PowerShell doesn't wait for `enrollsy-archive.exe --headless`. Use it for scheduled tasks; use `enrollsy-sync.exe` in a terminal.

Releases are built by `.github/workflows/release.yml` when a `v*` tag is pushed. The app's updater expects assets named `enrollsy-archive_<os>_<arch>.zip` and a `checksums.txt`.
