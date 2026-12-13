# Bookmark Sync

Bookmark Sync is a command-line tool that copies bookmarks between web browsers.
It supports Firefox and the Chromium based browsers Google Chrome, Chromium,
Brave, Microsoft Edge and Vivaldi on macOS, Linux and Windows.

```mermaid
flowchart LR
    SRC[("<b>Source browser</b><br/>Bookmarks / places.sqlite")]
    DST[("<b>Destination browser</b><br/>Bookmarks / places.sqlite")]
    T1["bookmark.Tree"]
    T2["bookmark.Tree"]
    MERGE{{"<b>bookmark.Merge</b><br/>add missing URLs<br/>keep folders"}}
    OUT[("<b>Destination browser</b><br/>+ new bookmarks")]

    SRC -->|"Read()"| T1
    DST -->|"Open()"| T2
    T1 --> MERGE
    T2 --> MERGE
    MERGE -->|"Save()<br/>backup → write"| OUT
```

## Table of Contents
- [Installation](#installation)
- [Usage](#usage)
- [How syncing works](#how-syncing-works)
- [Architecture](#architecture)
- [Command-Line Interface](#command-line-interface)
- [Troubleshooting](#troubleshooting)
- [Development](#development)
- [Contributing](#contributing)

## Installation
Bookmark Sync requires Go 1.26 or newer (https://go.dev/dl/). It is written in
pure Go, so no C compiler is needed.

```sh
go install github.com/jonasrdl/bookmark-sync/cmd/bookmark-sync@latest
```

Or build it from source:

```sh
git clone https://github.com/jonasrdl/bookmark-sync.git
cd bookmark-sync
go build ./cmd/bookmark-sync
```

## Usage
1. **Quit the destination browser.** Bookmark Sync refuses to write while it is
   running, because the browser would overwrite the changes. The source browser
   may stay open.
2. Preview what would be added:
   ```sh
   bookmark-sync sync --from=chrome --to=firefox --dry-run
   ```
3. Sync:
   ```sh
   bookmark-sync sync --from=chrome --to=firefox
   ```

Profiles of the same browser can be synced as well:

```sh
bookmark-sync sync --from=chrome --source-profile="Profile 1" --to=chrome --dest-profile=Default
```

Supported browser names: `chrome`, `chromium`, `brave`, `edge`, `vivaldi`, `firefox`.

## How syncing works
- Bookmarks of the source that are missing in the destination are **added**.
  Bookmarks are compared by URL, so a bookmark that exists anywhere in the
  destination (even in another folder) is not added again.
- Nothing in the destination is changed, moved or deleted. Running the sync
  twice is safe.
- The folder structure is kept: the bookmarks toolbar goes to the bookmarks
  toolbar, "Other bookmarks" to "Other bookmarks" and mobile bookmarks to
  mobile bookmarks. Folders are matched by name. Firefox' bookmarks menu goes
  into a folder "Bookmarks Menu" in "Other bookmarks" of Chromium browsers.
- Internal pages of a browser (e.g. `chrome://settings` or Firefox `place:`
  queries) are skipped when the other browser cannot open them.
- Before writing, a backup is created next to the bookmarks file
  (`Bookmarks.bookmark-sync-<time>.bak` or
  `places.sqlite.bookmark-sync-<time>.bak`). To restore it, quit the browser
  and copy the backup over the original file.

For Chromium browsers the `Bookmarks` JSON file of the profile is updated
(including its checksum); all other data in the file is kept. For Firefox the
bookmarks are inserted into `places.sqlite`, so Firefox Sync uploads them like
bookmarks created in the browser.

## Architecture

The diagram at the top shows how a sync works.

| Package | Responsibility |
| --- | --- |
| `cmd/bookmark-sync` | Command-line interface, picks browsers and profiles |
| `internal/bookmark` | Browser independent bookmark tree and the merge logic |
| `internal/browser` | `Browser`/`Store` interface, profile lookup, backups, atomic writes |
| `internal/browser/chromium` | Reads and writes the `Bookmarks` JSON file of Chromium based browsers |
| `internal/browser/firefox` | Reads and writes bookmarks in Firefox' `places.sqlite` |

`Read()`, `Open()` and `Save()` are implemented per browser in
`internal/browser/chromium` and `internal/browser/firefox`; the merge only sees
the browser independent `bookmark.Tree`. Adding a browser means implementing
`browser.Browser` and registering it in `cmd/bookmark-sync`.

## Command-Line Interface
- `sync`: Copy missing bookmarks from one browser to another.
  - `--from`: source browser (required)
  - `--to`: destination browser (required)
  - `--source-profile`, `--dest-profile`: profile directory or display name
    (default: the browser's default profile)
  - `--dry-run`, `-n`: only show what would be added
  - `--verbose`, `-v`: list every added bookmark
- `list-profiles --browser=<browser>`: List the profiles of a browser.
- `list-browsers`: List the supported browsers and where their data was found.

## Troubleshooting
- **"browser is running"**: quit the destination browser completely (on macOS
  with ⌘Q) and try again.
- **"operation not permitted" on macOS**: macOS protects the data of some
  browsers (e.g. Chrome). Grant your terminal app "Full Disk Access" in
  System Settings → Privacy & Security.
- **Chrome Sync**: bookmarks written to the local profile are uploaded by
  Chrome Sync on the next start, like bookmarks you add manually.

## Development
```sh
go test ./...
golangci-lint run
```

## Contributing
Contributions are welcome! If you'd like to contribute to Bookmark Sync, please follow these steps:

1. Fork the repository on GitHub.
2. Create a new branch with a descriptive name.
3. Make your changes and test thoroughly.
4. Commit your changes with clear commit messages.
5. Push your branch to your forked repository.
6. Create a pull request to the main repository.
