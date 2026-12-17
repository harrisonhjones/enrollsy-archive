# enrollsy-archive

A desktop app that keeps a local archive of everything a school posts to a parent's Enrollsy timeline (photos, videos, notes, daily reports) and picks up new posts. It's meant to be shared with other parents, at any school that uses Enrollsy.

The project summary, the API findings, and the decision log are in the Obsidian vault at `C:\Users\hhjones\Documents\Obsidian Vault\Projects\enrollsy-archive\PROJECT.md`. Read it first, and keep it current (see the workspace `CLAUDE.md` one folder up).

## Layout

| Path | What | In git? |
|---|---|---|
| `internal/enrollsy/` | API client: login, children list, timeline pages, file download, JWT expiry. `queries/activities.graphql` is embedded. | yes |
| `internal/archive/` | Archive layout, post JSON, `timeline.md`, `new-items.log` (same format as the prototype) | yes |
| `internal/syncer/` | Token renewal and the incremental or full sync loop | yes |
| `internal/config/` | Settings file (`%APPDATA%\enrollsy-archive\config.json` or the OS equivalent); no secrets | yes |
| `internal/creds/` | OS keychain; on Windows it follows Python keyring's scheme (see below) | yes |
| `internal/cli/` | The headless command line | yes |
| `cmd/enrollsy-sync/` | Plain-Go headless binary; cross-compiles with `go build` | yes |
| `main.go`, `archiveservice.go`, `frontend/`, `build/`, `Taskfile.yml` | Wails v3 desktop app. `main.go --headless ...` runs the same CLI. | yes |
| `prototype/enrollsy.py` | Python reference implementation (uv script) | yes |
| `prototype/config.json` | Harrison's school and enrollment IDs | **no** |
| `archive/` | Harrison's family archive: `<Child>/<YYYY-MM>/<YYYY-MM-DD_HHMMSS>_<type>_<id8>.<ext|json>`, `<Child>/timeline.md`, `new-items.log` | **no** |
| `capture/` | Firefox HAR captures, if one is ever needed again; they contain session tokens. Delete them once used. | **no** |

The `internal/` packages have **no GUI imports**; keep it that way so `cmd/enrollsy-sync` cross-compiles with plain `go build`. Keep the archive layout identical to the prototype's so existing archives carry over. In `.gitignore`, family-data patterns are anchored (`/archive/`) because an unanchored `archive/` would also hide `internal/archive/`.

## House rules

- **No family data in git, ever.** That covers children's names, enrollment, company, and parent-account IDs, photos, post JSON, and HAR files. Tests and examples use made-up data. Before every commit, run `git status` and check that nothing under `archive/`, `capture/`, or `prototype/config.json` is staged.
- **Secrets only in the OS keychain** (Windows Credential Manager, macOS Keychain, Secret Service), under service `enrollsy-archive`: user `token` holds the JWT and user `login` holds `{"email","password"}`. Python keyring and `go-keyring` store Windows credentials differently, so `internal/creds/keychain_windows.go` copies Python's scheme (target `enrollsy-archive` or `<user>@enrollsy-archive`, UTF-16LE secret) and both read the same entries; macOS and Linux use `go-keyring`. Never log or print tokens or passwords.
- **The app talks only to Enrollsy:** `gql.enrollsy.com`, and `app.enrollsy.com` if needed. No analytics or phone-home.
- **Be gentle with Enrollsy's servers:** pause between requests (the prototype uses 0.5 s and 25 posts per page), use incremental sync by default, and keep scheduled checks to a few a day.
- **Read-only:** the app never calls mutations other than login.
- **Commit or push only when Harrison asks.** No remote exists yet; publishing to GitHub is his call.

## API essentials (details in PROJECT.md)

- GraphQL endpoint `https://gql.enrollsy.com/`, with header `Authorization: Bearer <JWT>`. The JWT lasts 14 days; renew it when it's within 2 days of expiry.
- Login: the mutation `authenticateParentAccount(companyId, email, password) { token parentAccount { id } parentAccountAccesses { accessFromParentAccount { id } } }`. The payload's own `id` is always null. A secondary login (such as a spouse's) has `parentAccount: null`, and the family's parent-account ID is `parentAccountAccesses[0].accessFromParentAccount.id`. The JWT's `authId` claim is neither ID. Login needs the school's company ID.
- Children: `getParentPortalAccountEnrollees($id: parentAccountId, $companyId)` returns active enrollments (tested 2026-12-16). A parent token gets "Unauthorized" on `enrollments` and empty results for other `parentAccounts` filters. GraphQL introspection is disabled. Don't query lists like `parentAccounts` or `enrollments` without filtering to the signed-in parent's own ID.
- Timeline: `getActivitiesAsParentAccount`, a Relay connection, newest first, paginated with `first` and `after`.
- Files: `https://gql.enrollsy.com/file/<URL-encoded key>`. These need no authentication.
- Post types: IMAGE, VIDEO, NOTE, CUSTOM (daily reports: label, time, optional comment), CHECK_IN, CHECK_OUT, ABSENT, PRESENT, ROOM_TRANSFER.

## Building and running

```powershell
go test ./...
go build -o bin/enrollsy-sync.exe ./cmd/enrollsy-sync   # headless CLI
bin/enrollsy-sync.exe sync              # also: init, set-login, children [--add], token-info, sync --full
wails3 build                            # desktop app -> bin/enrollsy-archive.exe (wails3 dev for live reload)
```

The desktop exe is a GUI-subsystem binary, so PowerShell doesn't wait for `enrollsy-archive.exe --headless`. Use it for scheduled tasks; use `enrollsy-sync.exe` in a terminal.

The prototype still works:

```powershell
uv run prototype/enrollsy.py sync          # new posts only
uv run prototype/enrollsy.py sync --full
uv run prototype/enrollsy.py token-info
uv run prototype/enrollsy.py set-login     # interactive; run in a normal terminal
```
