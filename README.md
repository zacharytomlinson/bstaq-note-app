# Bstaq Notes

Bstaq Notes lets people keep private notes and share them with teams in their organization. The owner chooses which teams can read or edit each note. The REST service, browser interface, and SQLite storage ship in one Go executable.

## Getting started

Download the binary for Linux x86-64, Windows x86-64, or macOS (Intel or Apple silicon). On Linux and macOS, give the file execute permission. Launch it with no arguments to open the notebook in your default browser. [GitHub Releases](https://github.com/zacharytomlinson/bstaq-note-app/releases)

Enter your organization’s email domain, create the first administrator, and save the credential shown on screen. You’ll use your email and that credential to sign in again. In **Administration**, provision a user, create a team, and add the user to it. In **Notebook**, create and save a note, then open **Sharing** to give that team access.

From a source checkout, `go run .` at the repository root starts the same app with Go 1.26.2. Start reading at `main.go`. The HTTP handlers and embedded client live in `pkg/api`, persistence in `pkg/db`, shared types in `pkg/models`, and browser launchers in `internal/desktop`.

## Design choices

**Storage and delivery.** I chose Go because the workload centers on HTTP handling, database operations, and concurrent requests, with little need for Rust’s fine-grained control over memory. Go’s standard library, static typing, and straightforward cross-compilation let me ship a readable, self-contained service without an application framework or a separate runtime such as the JVM. I first considered a key-value store because the body of a note is just text. The harder query was “Which notes can this user see, in chronological order?” That depends on ownership, team memberships, and sharing permissions. A relational database made that query straightforward and let me check permissions and update a note in one transaction. I chose SQLite to keep deployment to one executable and a local file, with GORM for routine queries. Embedding the browser client meant the same download also gave people a usable notebook.

**Ownership and access.** The brief left ownership open. I considered team-owned notes, but wanted someone to be able to write before joining a team and keep the note after leaving one. I chose individual ownership with a separate grant for each team. The owner can give one team read access and another edit access to the same note. The cost is that the backend has to evaluate the grants against current memberships on every shared read or edit.

**Concurrent editing.** I considered revision counters and optimistic writes. A second writer could spend ten minutes on a draft before discovering a conflict at save time. I chose an exclusive lease so they find out as soon as they try to edit. Acquisition is atomic and returns the current text. The lease survives a restart, expires if the editor disappears, and gets a fresh token on each acquisition so a delayed save from an earlier session can’t overwrite the note. The tradeoff is that even two edits to different paragraphs have to take turns.

## What I’d change with more time

I’d start with the editing session. Today the user has to renew the lease manually, and a failed save leaves the draft in the open tab. I’d renew the lease while the user is actively editing and let them recover their draft after expiry or reload.

I’d add a backup-and-restore procedure, exercise the releases on Windows and macOS, and measure database wait times with several teams working at once. I’d keep the embedded client and one shared database until those measurements or a concrete client requirement justified changing them.

I’d stop asking administrators to issue and distribute long-lived bearer credentials by hand. Using the organization’s identity provider would let people sign in with an existing account while the notes service continued to enforce ownership and team grants.

[API, CLI, and curl walkthrough](docs/api.md) · [Deployment and upgrades](docs/deployment.md) · [Verification and platform support](docs/verification.md)
