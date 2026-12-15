# Development process

This document says how a change reaches Sifty's users: how it is made, merged and released, and what holds the main branch.

## How a change is made

- The owner decides what a user can do. Each change starts from the owner's words and goes through the owner's development process: its requirements are written and the owner approves them, then it is planned, implemented and verified, each step by a fresh agent with its own instructions. The process, its records and the owner's words are private and live outside this repository; the local instructions of the session that runs the process name them.
- Every step follows `AGENTS.md`. A step's own instructions say what that step may change.
- A change that alters what the user sees also changes its behaviour document, in the same merge.

## Where things live

- This repository (`sifty-works/sifty-server`) is public. It holds the Go server, the tests, `README.md`, `CHANGELOG.md`, `AGENTS.md`, `CLAUDE.md` and `docs/`. `CLAUDE.md` holds one line, `@AGENTS.md`, which makes Claude Code load `AGENTS.md`. The web client lives in `sifty-works/sifty-web`; a versioned release archive is pinned in `web/release.txt` and embedded into the binary by `make build`.
- Nothing private enters this repository. Code, tests, commit messages and changelog entries describe a change in its own terms. Test data is invented.
- Working copies live in `.worktrees/<name>/` of the main checkout or in the process's own folders; this repository ignores `.worktrees/`. The main checkout receives only merges and releases, and no one edits its tracked files.
- The live data lives on the server machine. The untracked `release.local` names the release folders and the checkout, and `deploy.local` the machine; `make release`, `make deploy` and `make rollback` read them. `make dev` and tests use their own data folders; `/data/` is ignored so a default run cannot add data to a commit.

## Merging

- The main branch is protected on GitHub for everyone, administrators included: a change reaches it only through a pull request whose required checks (`make check` and the match of the pinned web client with `api/openapi.yaml`) pass. No one pushes to the main branch; a release pushes only its tag.
- The session that runs the process pushes the verified branch, opens its pull request and merges it by squash. A pull request is opened only when the change can be merged as it stands: the changes it depends on are in the main branch.
- A pull request is merged only at the head commit the process verified. A commit added afterwards, including one that brings the branch up to date with the main branch, needs verification again.
- Before merging, `make budget` runs on the branch. A change over a budget in `docs/ARCHITECTURE.md` is merged only when the owner accepts the exception.
- Merging is not releasing. A merge changes the main branch only; the running application changes only through `make release`.

## Releases

A release is the only event that changes the running application. Work the owner cannot see, such as server internals, is released whenever `make check` passes; a release that holds anything the owner sees waits for the owner's word for that release, given after the owner has seen it on the owner's instance on port 8080. A rollback needs no word.

- **Version.** Releases are numbered `MAJOR.MINOR.PATCH` and tagged `vMAJOR.MINOR.PATCH`. MINOR rises when the release has an entry starting with "New: ", and PATCH rises otherwise. MAJOR rises only by the owner's decision. `sifty version` prints the version of the running build.
- **Changelog.** The notes of a release are its GitHub release, made from its tag; `CHANGELOG.md` keeps the releases before 0.44.2. A change adds an entry for notable functionality, a notable refactoring, or another notable change, such as a change of the data layout, as one line starting with "- " in a file `changes/<name>.md` of its branch, named for the change in its own terms, so branches never edit the same file; `make check` refuses a change to a file an earlier release already had. Entries are written in the user's terms. An entry for a capability the user did not have starts with "New: ", and a branch that pins a new web client adds the entry "Web client <version>." beside the entries for what that client changes. A release's notes are the entries of the files added since the previous tag (`bash scripts/release.sh notes <version>` prints them); a release without entries has the line "No notable changes".
- **`make release`** works in this order. It refuses to run unless the main checkout is clean and on the main branch, `CHANGELOG.md` has no Unreleased section and the web client matches the interface. It computes the version and writes a release folder with the extension (its manifest carrying the version) and its store package, keeping five. It refuses unless the checkout is at `origin/main`, then tags, pushes the tag and makes the GitHub release with the notes; a failure is repeated with `bash scripts/release.sh publish <version>`. Last `scripts/deploy.sh` builds that tag, copies it to the machine, waits until no collection is in progress, switches the service and waits until the application answers its health check; the new build runs `sifty migrate` while the service is stopped and copies the database before it changes its layout. When migrate or a step up to the health check fails, it switches back and restores that copy if the layout changed. When the deploy fails the release stays published and `bash scripts/release.sh publish <version>` repeats the deploy and what follows it. After a successful deploy it refreshes the fixed extension folder (`extension_dir` in `release.local`, by default `~/Library/Application Support/Sifty Extension`) in place with the release's extension. The machine keeps five builds.
- **`make rollback`** returns the machine to the previous release in one command. When the release did not change the database layout, the command returns to the previous build and nothing is lost. When it did, going back restores the copy made before that release, so everything entered since is lost; there the command refuses, names the time the copy was made and what will go, and runs only as `make rollback CONFIRM=1`. It prints the copy it restored and when. The tag and changelog section of the undone release stay, and the next release takes the next version. After a rollback caused by the application, its fix is the next change, and nothing is released until that fix is merged. The fixed extension folder keeps the newer copy; when the rollback crosses a change of the extension, copy `<releases>/<previous>/extension` into it and press ⟳.
- **A change to the interface description.** A pull request that changes `api/openapi.yaml` is merged only together with the pin of a web client built against that branch's description, as the required check `api-pin` demands. The client comes first: in the client repository `npm run sync-api -- <path to the server branch>`, `npm run check`, `npm run build`, `npm run release -- <version>`, the tag and the release; then the new version goes into `web/release.txt` in the server's pull request. A change that only tidies the server leaves `git diff main -- api/openapi.yaml` empty and costs no client release.

## Tests

Tests check behaviour through public boundaries, so the code behind those boundaries can be rebuilt without rewriting the tests. The rules a test follows are in `AGENTS.md`, section "Tests".

- A test is a top-level `Test*`, `Fuzz*` or `Example*` function in any `*_test.go` file of the repository, named by its package and name. A subtest or table row is a case of its test. A rename is a deletion plus an addition.
- The protected behaviours are listed in `AGENTS.md`, section "Critical behaviour"; each keeps one or two tests.
- Test names contain no rule numbers or section numbers. Behaviour that needs a job site is checked against recorded responses behind the fake `Fetcher`. `make check` runs every test; selecting a test by name is for showing that it catches a break, and for nothing else.

## Incidents

An incident is a failure in the way the work is done, such as a broken merge, a failed release script, lost work, or a rule that was not followed. A defect of the application is not an incident; its fix is a change. Whoever meets an incident recovers at once, for example with `make rollback`, and tells the owner what happened and what was done.

## Changing the process

The process is the owner's and changes only on the owner's word. A new protective rule is added only against a failure that repeated, and it names the rule or mechanism that it replaces. The process adds no git hooks and no agent hooks to this repository. The commands named in this document are part of the code.
