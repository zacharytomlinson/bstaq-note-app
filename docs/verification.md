# Verification

Linux amd64 has runtime verification for both the CLI and the embedded browser client. The Linux Firefox acceptance was a manual review of the administration interface. The automated Linux Chrome run starts the executable with no arguments, follows the `xdg-open` handoff, and exercises setup, team membership, credential rotation, and note sharing in three isolated browser profiles. It checks that a competing editor is refused, a failed save preserves the draft, restored access permits saving with the same active lease, and a note created after switching accounts in one tab belongs to the newly signed-in user. It also checks that an accepted write completes during shutdown. [Successful Chrome run](https://github.com/zacharytomlinson/bstaq-note-app/actions/runs/48887231447)

Windows amd64, macOS amd64 (Intel), and macOS arm64 (Apple silicon) have cross-compilation verification only. Native startup, browser launching, and browser use on those operating systems remain unqualified.

## Run the checks

From the repository root with Go 1.26.2, run the integration suite against temporary SQLite databases. The tests cover the HTTP contract, authorization, migration and reopening, lease contention and expiry, and failed writes. Controlled clocks and independent database connections exercise cases that are difficult to reproduce interactively. The race build requires a supported host and a native C toolchain. [Integration tests](../pkg/db)

```sh
go test ./...
go test -race ./...
go vet ./...
```

The release build uses a POSIX shell and GNU `sha256sum`. It writes four standalone executables and their checksum manifest to `dist/`. All release targets use `CGO_ENABLED=0`. [Release build script](../scripts/release.sh)

```sh
./scripts/release.sh
(cd dist && sha256sum -c SHA256SUMS)
```

To reproduce the browser check on Linux amd64 after building the releases, install Google Chrome, a matching ChromeDriver, `xdg-open`, and Python 3.9 or later with Linux pidfd support. Make loopback ports 8080 and 9515 available and run the command below. It creates an isolated configuration directory, database, and Chrome profiles. The same check can be dispatched from the repository’s **Browser verification** workflow. [Browser script](../scripts/browser_smoke.py) · [Workflow](../.github/workflows/browser.yml)

```sh
python3 scripts/browser_smoke.py "$PWD/dist/bstaq-note-app-linux-amd64"
```
