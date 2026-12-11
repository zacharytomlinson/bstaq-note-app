# bstaq-note-app

A single Go executable serves private notes for one organization. An owner can share a note with several teams and grant each team read or edit access. An editor acquires an exclusive, expiring lease before changing the text.

## Open the app

1. Download the executable for your operating system and CPU from [GitHub Releases](https://github.com/zacharytomlinson/bstaq-note-app/releases). On macOS or Linux, give the file execute permission. Launch it with no arguments. Keep the application running while you use the browser.
2. On first launch, enter the organization domain and the first administrator's email. Save the one-time access credential in a password manager. The browser signs you in. On later launches, enter your email address and its access credential in **Sign in**. The app checks that they identify the same account before opening the notebook.
3. In **Administration → Users**, choose **New user** to provision an account and deliver its credential privately. Open a user to view their role, manage team memberships or rotate their credential. In **Administration → Teams**, create a team or open its roster. Add a member by email, or remove them from their row. New teams start empty.
4. In **Notebook**, create a note and save it. Select **Sharing**, choose a team and its permission, and apply it. To try both grant types, create Review and Writing teams, add a second user to both, then give Review read access and Writing edit access. Open a separate browser session with that user's credential.
5. Select **Edit note** to acquire a lease and load its snapshot. **Save** keeps the lease. **Renew lease** extends it. **Finish editing** releases it. Another editor can read during the lease and sees a contention message if they try to edit. Team, ownership and chronological filters apply to the accessible note list.

The application prints its local URL if the browser does not open. During setup, open that URL and paste the code from the indicated `setup-code-*.txt` file beside the database. The automatic browser handoff supplies the code in a URL fragment and removes it from the address bar. Completing setup creates the administrator and permanently closes setup in the same transaction. A restart before completion generates a fresh code.

**Data location and upgrades.** An explicit `-db` path takes precedence. Otherwise, the app opens an existing `notes.db` in the working directory. For a new database it uses `bstaq-note-app/notes.db` under the user's configuration directory (Linux `$XDG_CONFIG_HOME` or `~/.config`, macOS `~/Library/Application Support`, Windows `%AppData%`). When upgrading, stop v0.1.0 and open its original database. Schema version 2 preserves notes, IDs, grants, memberships, credentials and outstanding leases. Enter a **new** email in the original domain for the first administrator. Existing accounts keep their ordinary privileges.

Credentials and drafts stay in browser memory. Reloading requires signing in again. A failed save leaves both text fields intact so you can retry or copy the draft. Closing the tab drops its local draft, and any outstanding lease expires on the server clock.

## Build from source

The service embeds its browser client and SQLite. A source build requires Go 1.26.2 and Git.

```sh
git clone git@github.com:zacharytomlinson/bstaq-note-app.git
cd bstaq-note-app
CGO_ENABLED=0 go build -o bstaq-note-app .
./bstaq-note-app
```

## Source layout

| Location | Responsibility |
| --- | --- |
| [main.go](main.go) | Executable entry point, CLI commands, startup and graceful shutdown |
| [pkg/api](pkg/api) | HTTP routing, authentication at the request boundary, JSON and status codes. The [browser assets](pkg/api/web) sit beside [their embed declaration](pkg/api/ui.go). |
| [pkg/db](pkg/db) | SQLite schema, migrations, provisioning and transactions. Note mutations evaluate permissions and leases in the same transaction as the write. |
| [pkg/models](pkg/models) | Shared identities, identifiers, notes, team grants, token types and domain validation |
| [internal/desktop](internal/desktop) | OS-specific default browser launch |

The Go integration tests in `pkg/db` exercise the HTTP API against a real SQLite store. Their clock and connection-pool accessors exist only in test builds.

## Optional CLI and HTTP walkthrough

In that checkout, run the following in a Bash shell. The example uses a fresh, private directory. Keep this shell open for the HTTP examples below. With a release download, set `binary` to the absolute path of the executable and grant execute permission on Linux or macOS.

```bash
binary="$PWD/bstaq-note-app"
data_dir=$(mktemp -d)
notes() { "$binary" -db "$data_dir/notes.db" -domain example.org "$@"; }
notes init
alice=$(notes user-create alice@example.org)
bob=$(notes user-create bob@example.org)
review=$(notes team-create Review)
writing=$(notes team-create Writing)
notes member-add bob@example.org "$review"
notes member-add bob@example.org "$writing"
notes serve &
server_pid=$!
```

Put flags before the command. `-listen` defaults to `127.0.0.1:8080` and `-lease` to `15m`. Use `-domain` to preconfigure or verify the organization domain. Explicit `serve` prints the URL without launching a browser. Stop the server with SIGINT or SIGTERM. It allows active requests up to ten seconds to drain.

## Exercise sharing and editing

Run these commands in the same shell with curl and jq installed. Alice owns the note and Bob belongs to both teams.

```bash
base=http://127.0.0.1:8080
curl -fsS --retry 5 --retry-connrefused "$base/health"
as_user() {
  local bearer=$1
  shift
  curl -sS -H "Authorization: Bearer $bearer" "$@"
}

id=$(as_user "$alice" --json '{"title":"Handoff","content":"First draft"}' \
  "$base/notes" | jq -er .id)
note="$base/notes/$id"
as_user "$bob" -o /dev/null -w '%{http_code}\n' "$note"                   # 404
as_user "$alice" -X PUT --json '{"can_edit":false}' "$note/shares/$review"
as_user "$bob" "$note"                                                     # 200
as_user "$bob" -X POST -o /dev/null -w '%{http_code}\n' "$note/lock"        # 403
as_user "$alice" -X PUT --json '{"can_edit":true}' "$note/shares/$writing"
acquired=$(as_user "$bob" -X POST "$note/lock")
jq '.note' <<<"$acquired"                                                  # authoritative snapshot
lease=$(jq -er .token <<<"$acquired")
as_user "$alice" -X POST -o /dev/null -w '%{http_code}\n' "$note/lock"      # 423
as_user "$bob" -X PUT -H "X-Edit-Token: $lease" \
  --json '{"title":"Handoff","content":"Reviewed"}' "$note"
as_user "$bob" -X DELETE -H "X-Edit-Token: $lease" "$note/lock"            # 204
kill "$server_pid"
wait "$server_pid"
```

Local administrators can rotate a credential with `notes user-rotate EMAIL` and remove a team membership with `notes member-remove EMAIL TEAM_ID`. Provisioning and rotation print the new bearer credential once. Capture it privately. Rotation invalidates the previous credential for subsequent authentication.

## HTTP contract

Send `Authorization: Bearer <credential>` on all note, identity, team and administration routes. The UI assets and health check are public. Local setup requires its own one-time code. Send `X-Edit-Token: <token>` on note replacement, renewal and release. Times are UTC RFC 3339. Note responses contain `id`, `owner_id`, `title`, `content`, `created_at` and `updated_at`.

| Request | Success |
| --- | --- |
| `GET /setup`, `POST /setup` | Local setup status (200) or first administrator creation (201). POST JSON `{domain,email}` with `X-Setup-Code`. Both return 404 once complete |
| `GET /admin/users`, `POST /admin/users` | List users (200, note-list pagination limits, optional `team_id` roster filter) or create one (201) with `{email,admin?}` |
| `POST /admin/credentials/rotate` | 200 with a one-time credential for `{email}`. Creation and rotation return `{"credential":"…"}` |
| `POST /admin/teams` | 201 with the created team for `{name}` |
| `GET /admin/memberships?email=…` | 200 with the user's teams |
| `PUT` or `DELETE /admin/teams/{team}/members` | 204 after adding or removing the user in the JSON body `{email}` |
| `GET /health` | 200 with `{"status":"ok"}` |
| `GET /me`, `GET /teams` | 200 with identity and memberships, or the array of provisioned teams. On `/me`, the optional `X-Expected-Email` header requires a case-insensitive match with the authenticated account. A mismatch returns 401 |
| `POST /notes` | 201 with the new private note. Supply `title` and `content` |
| `GET /notes`, `GET /notes/{id}` | 200 with an array of accessible notes, or one readable note |
| `PUT /notes/{id}` | 200 with updated note. Supply both text fields. The lease stays active |
| `DELETE /notes/{id}` | 204 for the owner when the lease is absent or expired |
| `GET /notes/{id}/shares` | 200 with an owner-visible array of `{team_id, can_edit}` |
| `PUT /notes/{id}/shares/{team_id}` | 200 with the grant. Supply `{"can_edit":true}` or `false` as the field value |
| `DELETE /notes/{id}/shares/{team_id}` | 204 after owner revocation |
| `POST /notes/{id}/lock` | 201 with `{note, token, expires_at}`. Start editing the returned snapshot |
| `PUT /notes/{id}/lock` | 200 with `{expires_at}`. Keep using the same token |
| `DELETE /notes/{id}/lock` | 204 for the matching active holder, including after access revocation |

`GET /notes` accepts `team_id` (positive integer), `owned_only=true|false`, `sort=created_at|updated_at`, `order=asc|desc`, `limit=1..100` and `offset=0..100000`. Defaults are updated time descending, ascending ID for ties, 50 rows and offset zero. Team and ownership filters narrow the caller's accessible results. Several matching grants produce a single note.

JSON requests have a 128 KiB wire limit. Titles require non-whitespace text up to 200 UTF-8 bytes. Content can be empty and may use up to 64 KiB. Team names require non-whitespace text up to 128 bytes. Resource IDs are positive decimal integers. Creation and replacement reject unknown JSON fields.

Errors have the shape `{"error":"code"}`. The status/code pairs are 400 `invalid_input`, 401 `unauthorized`, 403 `forbidden`, 404 `not_found`, 405 `method_not_allowed`, 409 `already_exists`, 413 `body_too_large`, 423 `lease_unavailable`, 500 `internal_error` and 503 `unavailable`. Missing and unreadable notes share the 404 response. A readable note with insufficient privilege returns 403. A missing, incorrect, expired or competing lease returns 423 for an authorized editor. Retry a temporary database-busy response after a short delay.

## Identity and deployment

The configured domain and the ASCII dot-atom email local part are case-insensitive. Dots and plus suffixes are preserved. For example, `A.B+dev@EXAMPLE.ORG` becomes user ID `a.b+dev`. Administrative provisioning establishes the account. A bearer credential establishes the caller's identity. The database stores SHA-256 digests of independently generated 32-byte random credentials and lease tokens.

Run the service and local CLI under a trusted OS account. Database access conveys administrative power, and note text is stored in the database in plaintext. For remote access, terminate TLS at a trusted reverse proxy and restrict direct access to the backend. Keep setup local. Exclude credentials, setup codes, lease tokens and token-bearing responses from logs. Unexpected HTTP failures log a database code or error type on the server. Administrators manage accounts, including credential rotation. Their own note access follows the ordinary ownership and team grants.

## Design and limits

- **Embedded storage.** SQLite foreign keys and transactions protect note, membership and share relationships in one local file. GORM defines the schema. A pinned pure-Go driver makes each release self-contained. Each process uses one database connection. Short write transactions serialize with administrative CLI changes.
- **Ownership and grants.** One record holds each note's text. Team shares refer to that record. Any current editing grant suffices, and revoking a membership or share affects the next operation. Ownership survives team changes.
- **Editing leases.** A write transaction reserves SQLite before the server evaluates permissions and expiration. Acquisition returns its snapshot in that transaction. Readers can continue reading throughout the lease. Crashed editors' leases expire on the server clock. The service keeps only current content and provides no merge, edit history or fairness guarantee.

The lease excludes competing sessions. Concurrent requests bearing the same valid lease token take effect in database execution order. The browser waits for each action to finish before allowing the next one. Removing edit access blocks writes and renewals immediately. Restoring access before expiry makes the same token usable again. A matching holder may release after revocation. Automatically assigned note IDs remain reserved after deletion within the lifetime of the database.

One instance serves one organization and assumes one long-running server process. With more time, I would measure database wait times under representative workloads before changing the connection model, and add a documented backup-and-restore drill for operators.

## Verification and release builds

```sh
go test ./...
go test -race ./...
go vet ./...
./scripts/release.sh
(cd dist && sha256sum -c SHA256SUMS)
```

The integration suite uses real temporary SQLite files, controlled clocks and simultaneous contenders. It covers authorization changes during active leases, reopening the database, digest storage, foreign keys, failed writes and time spent waiting for a connection. The race check needs a supported native C toolchain. The release script uses a POSIX shell, Go and GNU `sha256sum` to build Linux amd64, Windows amd64, macOS amd64 and macOS arm64 binaries under `dist/` with `CGO_ENABLED=0`. Release notes identify the targets exercised at runtime.

The manual **Browser verification** workflow runs the Linux executable with no arguments and exercises setup, administration, two independent user sessions, lease contention, draft recovery and shutdown. To reproduce on Linux with Chrome, ChromeDriver and Python 3 installed, run `python3 scripts/browser_smoke.py /absolute/path/to/bstaq-note-app` with loopback ports 8080 and 9515 available. It uses temporary data and configures Linux's default browser handoff to use an isolated Chrome profile.
