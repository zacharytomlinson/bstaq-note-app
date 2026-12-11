# HTTP API and local CLI

The embedded client uses the same JSON API as other clients. Send `Authorization: Bearer <credential>` on note, identity, team, and administration requests. Send JSON bodies with `Content-Type: application/json`. Omit the body where none is listed. The browser assets and `GET /health` are public. First-time setup has its own local access rules. [Deployment and upgrades](deployment.md)

## HTTP contract

A note contains `id`, `owner_id`, `title`, `content`, `created_at`, and `updated_at`. The server derives ownership from the bearer credential and supplies UTC RFC 3339 timestamps. A team contains `id` and `name`. An identity contains `id`, `email`, and `admin`.

| Request | Input and successful result |
| --- | --- |
| `GET /health` | 200 with `{"status":"ok"}` after a database ping. |
| `GET /setup` | Local setup status. 200 with `domain` set to the configured domain or `null`. |
| `POST /setup` | Send `{"domain":"example.org","email":"admin@example.org"}` and the `X-Setup-Code` header. 201 with `{"credential":"…"}`. Both setup routes return 404 once setup is complete. |
| `GET /me` | 200 with the caller's identity and a `teams` array. Optional `X-Expected-Email` requires a case-insensitive match with the account or returns 401. |
| `GET /teams` | 200 with all provisioned teams in ID order. |
| `POST /notes` | Send `title` and `content`. 201 with the new private note. |
| `GET /notes` | 200 with a page of accessible notes. See filters below. |
| `GET /notes/{id}` | 200 with the readable note. |
| `PUT /notes/{id}` | Send both text fields and `X-Edit-Token`. 200 with the updated note. The lease stays active. |
| `DELETE /notes/{id}` | Owner only. 204 if the note has no active lease. |
| `GET /notes/{id}/shares` | Owner only. 200 with an array of `{team_id, can_edit}`. |
| `PUT /notes/{id}/shares/{team_id}` | Owner only. Send `{"can_edit":true}` for edit access or `{"can_edit":false}` for read access. 200 with the grant. Repeating the request updates the same grant. |
| `DELETE /notes/{id}/shares/{team_id}` | Owner only. 204 after revocation. |
| `POST /notes/{id}/lock` | 201 with `{note, token, expires_at}`. Start editing the returned snapshot. This is the only response containing the acquisition token. |
| `PUT /notes/{id}/lock` | Send `X-Edit-Token`. 200 with `{expires_at}`. The token stays valid for the renewed lease. |
| `DELETE /notes/{id}/lock` | Send `X-Edit-Token`. 204 for the matching active holder, including after loss of edit access. |
| `GET /admin/users` | 200 with a page of identities in user ID order. Accepts `limit`, `offset`, and optional `team_id` to list a roster. |
| `POST /admin/users` | Send `email` and optional `admin` (defaults to false). 201 with a one-time `credential`. |
| `POST /admin/credentials/rotate` | Send `email`. 200 with the replacement `credential`. |
| `POST /admin/teams` | Send `name`. 201 with the new, empty team. |
| `GET /admin/memberships?email=…` | 200 with the specified user's teams. URL-encode the email, including any literal plus sign. |
| `PUT /admin/teams/{team}/members` | Send `email` in the JSON body. 204 after adding the user. |
| `DELETE /admin/teams/{team}/members` | Send `email` in the JSON body. 204 after removing the user. |

All `/admin/` routes require the administrative capability. Numeric resource IDs are positive decimal integers without leading zeros. A request body is limited to 128 KiB and must contain one UTF-8 JSON value when JSON is expected. Unknown fields are rejected. Titles require non-whitespace text up to 200 bytes, content can be empty and may use up to 64 KiB, and team names require non-whitespace text up to 128 bytes.

**Listing.** Both paginated endpoints default to `limit=50` and `offset=0`, with limits of 1–100 rows and offsets of 0–100000. On `GET /notes`, use `team_id` for notes shared with a given team and `owned_only=true|false` for ownership. These filters narrow the caller's accessible set. A note shared through multiple teams appears once. An editing grant through any current membership is sufficient to acquire a lease. Use `sort=created_at|updated_at` and `order=asc|desc`. The default is `updated_at` descending with ascending ID for ties.

**Editing.** The authenticated holder, acquisition token, current edit access and unexpired lease must all match to save or renew. A new acquisition gets a fresh token even for the same user. Restoring access before expiry makes the original lease usable again. API clients should serialize requests using the same token because concurrent saves take effect in database execution order. Reads and changes to sharing can proceed during a lease. Only text updates change the note's modification time. Deleted note IDs are not reassigned within the database.

**Errors.** Responses use `{"error":"code"}`. Input and routing errors are 400 `invalid_input`, 405 `method_not_allowed`, 409 `already_exists` for a duplicate user or team name, or 413 `body_too_large`. Invalid authentication returns 401 `unauthorized`. A readable note with insufficient privilege returns 403 `forbidden`. Missing and unreadable notes both return 404 `not_found`. A competing acquisition, deletion during an active lease, or invalid lease on an otherwise authorized edit returns 423 `lease_unavailable`. A temporary database failure returns 503 `unavailable`. Unexpected failures return 500 `internal_error`.

## Local CLI

Use `bstaq-note-app [flags] [command]`. Put the flags before the command. See [startup and data location](deployment.md#startup-and-data-location) for the database, domain, listener, and lease settings.

```text
init                         Open or initialize the database
serve                        Run the service without opening a browser
user-create EMAIL            Create an ordinary user and print the credential once
user-rotate EMAIL            Replace the credential and print the new one once
team-create NAME             Create an empty team and print its numeric ID
member-add EMAIL TEAM_ID     Add a user to a team
member-remove EMAIL TEAM_ID  Remove a user from a team
```

## Try sharing a note with curl

Run this example in one Bash shell with jq, curl supporting `--json`, and port 18080 free. Set `binary` to the absolute path of your executable. The example uses a fresh temporary database. Alice owns the note and Bob belongs to both Review and Writing.

```bash
binary=/absolute/path/to/bstaq-note-app
data_dir=$(mktemp -d)
db_args=(-db "$data_dir/notes.db" -domain example.org)
notes() { "$binary" "${db_args[@]}" "$@"; }

notes init
alice=$(notes user-create alice@example.org)
bob=$(notes user-create bob@example.org)
review=$(notes team-create Review)
writing=$(notes team-create Writing)
notes member-add bob@example.org "$review"
notes member-add bob@example.org "$writing"

base=http://127.0.0.1:18080
"$binary" "${db_args[@]}" -listen 127.0.0.1:18080 serve &
server_pid=$!
curl -fsS --retry 5 --retry-connrefused "$base/health"
as_user() {
  local bearer=$1
  shift
  curl -sS -H "Authorization: Bearer $bearer" "$@"
}
```

Create a private note, then grant the two teams different permissions. Bob can read through Review. Adding the Writing grant lets him edit.

```bash
id=$(as_user "$alice" --json '{"title":"Handoff","content":"First draft"}' \
  "$base/notes" | jq -er .id)
note="$base/notes/$id"
as_user "$bob" -o /dev/null -w '%{http_code}\n' "$note"                 # 404
as_user "$alice" -X PUT --json '{"can_edit":false}' "$note/shares/$review"
as_user "$bob" "$note"                                                   # 200
as_user "$bob" -X POST -o /dev/null -w '%{http_code}\n' "$note/lock"      # 403
as_user "$alice" -X PUT --json '{"can_edit":true}' "$note/shares/$writing"
```

Bob acquires the lease. Even Alice must wait until he finishes. Read the acquired snapshot, update it, and release the lease.

```bash
acquired=$(as_user "$bob" -X POST "$note/lock")
jq '.note' <<<"$acquired"
lease=$(jq -er .token <<<"$acquired")
as_user "$alice" -X POST -o /dev/null -w '%{http_code}\n' "$note/lock"    # 423
as_user "$bob" -X PUT -H "X-Edit-Token: $lease" \
  --json '{"title":"Handoff","content":"Reviewed"}' "$note"              # 200
as_user "$bob" -X DELETE -H "X-Edit-Token: $lease" "$note/lock"          # 204
kill "$server_pid"
wait "$server_pid"
```
