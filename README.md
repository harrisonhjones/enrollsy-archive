# Enrollsy Archive

Enrollsy Archive is a desktop app that keeps a private, local copy of everything your child's school posts to your Enrollsy parent timeline: photos, videos, notes and daily reports. It works with any school that uses Enrollsy, checks for new posts on a schedule, and keeps working on your own computer even if the school stops using Enrollsy.

Website and downloads: https://harrisonhjones.github.io/enrollsy-archive/

This is an unofficial tool. It is not made by, affiliated with, or endorsed by Enrollsy.

## Features

- Setup wizard: find your school, sign in with your Enrollsy email and password, choose the children and the folder to keep the archive in.
- One card per child, with a feed of their posts (photos, videos, notes, daily activity) and a photo and video lightbox.
- Photo details: who posted each photo, its caption and the class are written into the JPEG file (EXIF), so other photo apps show them. Optional.
- Post data is kept in a hidden folder inside the archive; an optional setting also saves a visible `.json` file next to each photo.
- Lives in the system tray, checks for new posts every few hours, and can notify you about new photos and videos. Optionally starts when you sign in.
- Settings for the children being archived, folder, check interval, notifications, light or dark theme, and sign-in.
- Updates itself from GitHub Releases: it checks once a day, installs new versions in the background and switches over the next time the window is closed and no sync is running. With auto-update off (Settings), it notifies you instead and installs with one click. "What's new" shows the release notes; Settings → Updates → Release notes lists recent releases, and for a week after an update the footer links to what changed.

## Screenshots

These come from [demo mode](#demo-mode), with a made-up school, children and pictures.

![Your children: one card per child with photo, video, note and daily-report counts](docs/screenshots/home.png)

| | |
|---|---|
| ![A child's photos, by month](docs/screenshots/child-photos.png) | ![A child's timeline: naps, meals, check-ins and notes](docs/screenshots/child-timeline.png) |
| ![Settings](docs/screenshots/settings.png) | |

<details>
<summary>Setup, step by step</summary>

| | |
|---|---|
| ![1. Find your school from its Enrollsy link or name](docs/screenshots/setup-1-school.png) | ![2. Sign in with your Enrollsy email and password](docs/screenshots/setup-2-sign-in.png) |
| ![3. Choose where the archive goes](docs/screenshots/setup-3-folder.png) | ![4. Choose the children to archive](docs/screenshots/setup-4-children.png) |

</details>

To take them again: start a fresh demo with `ENROLLSY_ARCHIVE_DEMO_DEBUG_PORT=9333`, then run `node scripts/screenshots.mjs` (see the comment at the top of that script).

## Install

Download the zip for your system from the Releases page of this repository and unzip it:

| System | File |
|---|---|
| Windows | `enrollsy-archive_windows_amd64.zip` |
| macOS (Apple silicon) | `Enrollsy-Archive-macOS-arm64.app.zip` |
| macOS (Intel) | `Enrollsy-Archive-macOS-amd64.app.zip` |
| Linux | `enrollsy-archive_linux_amd64.zip` |

The builds are not code-signed. Windows SmartScreen may say the app is from an unknown publisher (choose "More info", then "Run anyway"), and macOS Gatekeeper may refuse to open it at first (right-click the app and choose Open, or allow it in System Settings, Privacy & Security). Linux needs GTK 4 and WebKitGTK 6.0 installed (on Ubuntu 24.04 and later: `sudo apt install libgtk-4-1 libwebkitgtk-6.0-4`).

## First run

Open the app and follow the wizard. After setup it fetches the full history for each child, which can take a while for a long enrollment, and then only looks for new posts. You can close the window; the app keeps running in the tray and checks on its schedule.

## Where things are stored

- **Archive:** the folder you chose, with one folder per child:
  ```
  <archive>/<Child>/<YYYY-MM>/<YYYY-MM-DD_HHMMSS>_<type>_<id8>.<ext>   photos, videos, attachments
  <archive>/<Child>/timeline.md                                         a readable text timeline
  <archive>/new-items.log                                               what each check found
  <archive>/.enrollsy-archive/posts/<Child>/<YYYY-MM>/<base>.json       post data (hidden folder)
  ```
- **Settings:** `config.json` in the `enrollsy-archive` folder of your user configuration directory: `%APPDATA%\enrollsy-archive` on Windows, `~/Library/Application Support/enrollsy-archive` on macOS, `~/.config/enrollsy-archive` on Linux. It holds no passwords.
- **Credentials:** your email and password, and the sign-in token, are in the operating system's keychain (Windows Credential Manager, macOS Keychain, or the Secret Service on Linux) under the service name `enrollsy-archive`.

Logging out removes the settings and the stored credentials. It never deletes the archive.

## Privacy

The app talks to Enrollsy's servers (the GraphQL API and file downloads), loads your school's logo from where Enrollsy hosts it, and asks GitHub whether a newer release exists (and for recent release notes, when you open them). It also sends anonymous usage reports to PostHog (once a day, and once when setup finishes; see below); nothing else is sent anywhere. Apart from signing in, it only reads from the Enrollsy API, and it pauses between requests to be gentle with the servers. Your photos and data stay on your computer.

### Anonymous usage reports

"Share anonymous usage data" is on by default; turn it off in Settings → Privacy, where "Show what's sent" displays the exact report. Once a day the app sends:

- a random install ID (made on this computer, not linked to your Enrollsy account)
- app version, desktop app or command line, whether it started with the computer
- operating system and version, processor type, language, the computer's time zone and the school's time zone (from Enrollsy)
- your school's Enrollsy ID (not its name)
- number of children (1, 2, 3 or 4+) and archive size in ranges (posts, photos, videos)
- which settings are on (photo details, raw data, check interval, notifications, auto-update, theme)
- how many syncs and updates worked or failed since the last report, and the kind of the last error (sign-in, network, disk, other)

When first-time setup finishes, and only if usage data is left on, the app sends the same report once as "setup completed", plus roughly how long setup took (in ranges) and whether the school was found from a link or by name. Nothing is sent before setup finishes, so the app never reports anything before you've seen the switch.

PostHog works out a rough location (country and region) from the connection; the project is set not to store IP addresses. The report never contains names, your email, enrollment IDs, photos, captions or file names. Builds you make yourself send nothing.

"Send feedback" in the footer sends the message you write, with the app version and operating system, to the developer through PostHog, plus your Enrollsy login email if you leave "Send my login for follow ups" ticked. It is sent only when you click Send, even with usage data off (then it isn't linked to your install ID).

With the same switch on, the app also reports unexpected errors and crashes (not sign-in or connection problems) to PostHog's error tracking: the error message, the part of the app, the code location (stack trace), app version and operating system. Before sending, the message is scrubbed: the archive folder, your home folder and user name, children's names, the school's name, emails, IDs, tokens and file keys are replaced with placeholders. The same error is sent at most once a day, and at most 10 errors a day.

## Headless command line

`enrollsy-sync` (a separate download, `enrollsy-sync_<os>_<arch>.cli.zip`) runs without a window, for servers and scheduled tasks. The desktop app also accepts `--headless` with the same commands.

```
enrollsy-sync init --company ID-OR-LINK --archive DIR [--timezone TZ]
enrollsy-sync set-login          # asks for email and password, tests them, stores them in the keychain
enrollsy-sync children [--add]   # list active enrollments; --add puts new ones in the settings
enrollsy-sync token-info         # when the stored sign-in token expires
enrollsy-sync sync [--full]      # download new posts (--full re-walks all history)
```

Exit codes: 0 ok, 1 error, 2 sign-in needed.

## Building from source

You need Go (see `go.mod`), Node.js 22 or newer, and [Wails v3](https://v3.wails.io) (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`).

```
wails3 build                       # desktop app -> bin/
go build ./cmd/enrollsy-sync       # headless CLI, plain Go
go test ./...                      # needs frontend/dist, which wails3 build creates
```

Every push to `main` is released by `.github/workflows/release.yml`. The version comes from the [Conventional Commit](https://www.conventionalcommits.org/) messages since the last tag: `feat:` bumps the minor version, a `!` or `BREAKING CHANGE` footer the major version, anything else the patch version. The workflow tags the commit, builds each platform and publishes the zips and a `checksums.txt`, with release notes generated from the merged pull requests. To release a specific version, push a `vX.Y.Z` tag yourself; a commit that already carries one is released as that version. The updater uses those names, and the repository name is baked into release builds, so nothing needs configuring. Where this document needs a repository URL, read `OWNER/enrollsy-archive` as this repository.

## Demo mode

Start the app with `--demo` (or set `ENROLLSY_ARCHIVE_DEMO=1`) to try it, or take screenshots, without a real account. The app then talks to a made-up school served from inside the app: Sunny Hill Learning Center, with three children, about three months of posts, and drawn pictures instead of photos. Type anything to find the school, and sign in with any email and password. Each "check for new posts" finds a new photo or two, so notifications can be shown too.

A demo keeps apart from a real install: it has its own settings and keychain entry, saves to `Documents/Enrollsy Archive Demo` by default, can run at the same time as the real app, never starts with the computer, and sends nothing (no usage reports, error reports, feedback or update checks). To start over, log out in the demo.

## License

MIT; see `LICENSE`.
