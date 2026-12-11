# Deployment and upgrades

Run one instance for the organization. People on other computers should open the URL of that instance in their browsers. Starting a copy of the executable on each computer creates separate notebooks if each copy uses its own database.

## Startup and data location

With no [CLI command](api.md#local-cli), the application starts its HTTP listener and opens the system browser using `xdg-open` on Linux, `open` on macOS, or the Windows shell. The process prints the application URL so you can open it yourself. Explicit `serve` starts the same listener and prints the URL without opening a browser.

- `-listen` defaults to `127.0.0.1:8080`.
- `-lease` sets the editing lease duration. It must be positive and defaults to `15m`.
- `-domain` preconfigures the organization domain on first use or checks it on later opens. A conflicting domain stops startup.
- `-db` selects the SQLite file. Use an absolute path in a private local directory to make the choice independent of your working directory.

Without `-db`, an existing `notes.db` in the working directory takes precedence. Otherwise the app uses `bstaq-note-app/notes.db` beneath the user's configuration directory. On Linux this is `$XDG_CONFIG_HOME` or, when unset, `~/.config`. On macOS it is `~/Library/Application Support`, and on Windows it is `%AppData%`.

## Setup and access

Complete first-time setup on the host over loopback. The launch URL carries a one-time code in its fragment, which the client clears from the address bar. If the browser fails to open, visit the printed local URL and enter the code from the indicated `setup-code-*.txt` file beside the database. A restart before setup finishes generates a fresh code. Creating the first administrator also closes setup in the same database transaction.

Users belong to one configured email domain. The ASCII local part and domain are case-insensitive. Dots and plus suffixes are significant. For example, `A.B+dev@EXAMPLE.ORG` identifies user `a.b+dev`. Provisioning issues a random 32-byte bearer credential. The service stores SHA-256 hashes of credentials and lease tokens. Deliver issued credentials privately. Rotation replaces the previous credential immediately. The browser holds the active credential in tab memory. Reloading requires signing in again.

Administrators manage accounts and teams. Their own access to notes follows the usual ownership and sharing rules. Trust administrators with credential rotation, since someone who rotates a user's credential can sign in as that user. Local CLI and database access also confer administrative power. Restrict the database directory and its backups to trusted OS accounts. Note text is stored in plaintext.

For shared network access, terminate HTTPS at a trusted reverse proxy and restrict direct connections to the HTTP listener. Keep setup local and exclude bearer headers, edit tokens, setup codes, and credential- or token-bearing responses from proxy logs. The service reports unexpected HTTP failures using a database error code or an error type.

## Upgrading an existing database

Stop the running executable and use the same database path with the new one. SIGINT or SIGTERM allows active requests up to ten seconds to finish. For v0.1.0 databases, use the original domain and create the first administrator with a **new email address** in that domain when prompted. Opening the file migrates schema version 1 to version 2 transactionally. Existing users keep their ordinary privileges, and notes, IDs, memberships, shares, credentials and outstanding lease expirations carry over. Subsequent v0.2.x upgrades reuse schema version 2 and the existing administrator.
