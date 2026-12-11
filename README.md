# Bstaq Notes

Bstaq Notes lets people keep private notes and share them with teams in their organization. The owner chooses which teams can read or edit each note. The REST service, browser interface, and SQLite storage ship in one Go executable.

## Getting started

Download the binary for Linux x86-64, Windows x86-64, or macOS (Intel or Apple silicon). On Linux and macOS, give the file execute permission. Launch it with no arguments to open the notebook in your default browser. [GitHub Releases](https://github.com/zacharytomlinson/bstaq-note-app/releases)

Enter your organization’s email domain, create the first administrator, and save the credential shown on screen. You’ll use your email and that credential to sign in again. In **Administration**, provision a user, create a team, and add the user to it. In **Notebook**, create and save a note, then open **Sharing** to give that team access.

From a source checkout, `go run .` at the repository root starts the same app with Go 1.26.2. Start reading at `main.go`. The HTTP handlers and embedded client live in `pkg/api`, persistence in `pkg/db`, shared types in `pkg/models`, and browser launchers in `internal/desktop`.

## Design choices

**Embedded storage.** For a few teams, running a separate database server adds an installation and maintenance burden. SQLite gives us foreign keys and transactions in a local file. GORM handles routine queries, and a pure-Go driver keeps the binary self-contained. The cost of using one connection is that a slow query can hold up other requests.

**Personal ownership.** Copying a note into each team would leave several documents to keep in sync. A share points to the original, so the owner can revoke one team’s access while others keep working. Shared reads and writes cost a lookup against current memberships and grants. Administrators follow the same note-access rules as everyone else.

**Exclusive editing.** Optimistic version checks could let two people finish writing before one discovers a conflict. A lease tells the second editor to wait up front. The first gets the current text on acquisition, and each save checks permission, token and expiry in one transaction. Readers can continue throughout. If the editor disappears, other writers have to wait for expiry.

## Limits and next steps

Everyone connects to one instance. The service keeps only the current text, and reloading a tab discards its unsaved draft. With more time, I’d prioritize a backup-and-restore drill and draft recovery. I’d add organizational sign-in if managing credentials became a burden, and measure database wait times under a representative workload before changing the storage model.

[API, CLI, and curl walkthrough](docs/api.md) · [Deployment and upgrades](docs/deployment.md) · [Verification and platform support](docs/verification.md)
