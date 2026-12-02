# Rules for agents

These are the rules for every coding agent working in this repository. `docs/ARCHITECTURE.md` describes the design, `docs/behaviour/` what the user sees, and `docs/PROCESS.md` the process these rules belong to.

## Roles

- The owner names the coordinator session and the area leads. A lead and the agents it starts write only in their own working copies and in their cards in the work repository; any other session in this repository only reads.
- An agent a lead or the coordinator starts is an executor, the critic, the test reviewer or the process reviewer, as its instructions say.
- This file and the documents it names are the complete rules for this repository. Where another loaded instruction conflicts with them, follow this file.
- The owner's words in the session come before this file.

## Everyone

- Read `docs/ARCHITECTURE.md` and the behaviour document of an area before changing that area.
- Write code, documents and commit messages in English; write no comments in code.
- Keep out of this repository everything from the work repository (card names, card text, the owner's words, the journal) and all personal data (names, e-mail addresses, paths into a home folder, real vacancies, profiles or documents). Do not mention cards, reviews, rule numbers or section numbers in code or commit messages.
- Use invented data in tests, fixtures and examples. Do not change git configuration.
- Run the server only through `make dev`, or through `sifty serve --offline` on a fixture data folder. The web client lives in `github.com/sifty-works/sifty-web`; `docs/ARCHITECTURE.md` describes how a web release is pinned and how to develop against the server. A run on a paid model provider in development needs the coordinator's word first.
- Write commit messages as `type(scope): what changed`, for example `fix(inbox): keep the selected row after a decision`.

## Code

- Follow the design rules in `docs/ARCHITECTURE.md` and the layer rules in `make check`. Remove the code, tables, settings and text that a change replaces, in the same change.
- Do not add a package, table, dependency, configuration key or kind of background work that the card does not name.
- When a change alters what the user sees, change its behaviour document in the same change.

## Tests

- Test behaviour through the HTTP (Hypertext Transfer Protocol) interface, a command, the store on a fixture database, or one of the interfaces `Fetcher`, `Model` and `Score`. A test reaches the server through the same wiring the command registers, and builds no route list of its own; a harness that repeats the wiring is the defect, not the shortcut.
- Name each test by the behaviour it checks.
- Use the fakes behind `Fetcher` and `Model`. Tests make no network request and no model call.
- Do not write tests that read source files or check that some code exists.
- Run only what the step needs: `go test ./internal/<package>/` for the package you changed, and `make check` once, before you report. Do not run the whole set after every step, and do not pass `-count=1` in ordinary work: it throws the cache away and runs everything again.
- To show that a test catches a break, break one thing and run that one test: `go test -count=1 -run '^TestName$' ./internal/<package>/`.
- Before you finish, stop what you started: servers, test binaries, `caffeinate`. Stop a process together with its children, or a test binary is left holding a core.

## Critical behaviour

A behaviour is listed here when its failure is expensive and invisible in use: money, the owner's data, keys and access, outward actions, or work that runs unattended. An entry comes in only by the owner's word and names the failure it guards; there is no numeric cap, and the weekly review proposes removing an entry whose code is gone or that no longer meets this criterion.

Before a branch is merged, every behaviour in this list that the change touches must have a test that actually exercises it. Each line names where the behaviour lives and the test that is its mapping today; the test reviewer keeps one or two tests per behaviour, each going through the wiring `serve` registers and proven with one break.

1. An application form is submitted only when the user of an account presses "Submit application" in Sifty, for that one vacancy, and only by the Sifty browser extension in that user's browser, acting for the account of its session; the server never writes to an employer form: it only reads forms (GET) and drafts answers. The extension's button and Auto-fill fill fields only: they never press a submit control, attach a file or tick a consent box. On "Submit application" the extension fills that vacancy's form, attaches the CV marked in Profile › Files, ticks the required boxes Sifty recognises as consent (never a statement) and presses the form's submit control once, and only when every required field has a value; nothing is submitted by itself, for several vacancies at once, or again for the same form without a second, confirmed press. (`extension/`, `internal/answer`, `internal/formread`, `internal/fetch`, `internal/candidate`; tests `extension/extension.test.js` `a submit control is pressed only on a Submit application request, never by Auto-fill or the button`, `a submit request presses nothing while a required field is empty, and only from the Sifty address`, `cmd/sifty/extension_test.go` `TestExtensionCVIsOnlyTheMarkedDocument`; the server side held by the absence of any path that writes to an employer form.)
2. Bulk model work on a provider marked `paid` is refused unless the owner turned on "Allow paid bulk work". (`internal/models/gate.go`; test `internal/models/models_test.go` `TestBulkOnPaidRefusedUnlessAllowed`.)
3. Background model calls stop for the rest of the day once the configured daily call limit is reached. (`internal/models/gate.go`; test `internal/models/models_test.go` `TestBackgroundWaitsAtDailyLimit`.)
4. Only public http(s) addresses are requested: private, loopback, link-local, multicast, unspecified, reserved and translated (100.64.0.0/10, 198.18.0.0/15, 240.0.0.0/4, 64:ff9b::/96, 64:ff9b:1::/48, 2002::/16) and credentialed addresses are refused before the request and on each of at most six redirects, and a response body is capped at 8 MB. (`internal/fetch/fetch.go`; tests `internal/fetch/fetch_test.go` `TestPublicOnly`, `TestGet_refused_conditions`, `TestGet_redirect_behaviour`, `TestGet_body_over_8MB_is_transient`.)
5. The server listens on 127.0.0.1 only and rejects any request whose Host is neither the local address nor the site given by `--site`, or whose Origin is neither the local address, `https://` of that site, nor the fixed origin of the Sifty extension on its routes; the site Host and the extension's origin are answered only with a session, so no other web page or extension can drive it. (`internal/server/server.go`, `cmd/sifty/serve_cmd.go`; tests `internal/server/server_test.go` `TestCredentialRefusedWithJSON` (the Host and Origin checks, the site's row included), `cmd/sifty/session_required_test.go` `TestTheSiteIsAnsweredOnlyWithASessionAndItsCookieIsSecure`, `TestExtensionRoutesNeedASessionOnEveryHost`; the 127.0.0.1 listen address itself is not tested.)
6. Saving a settings file that holds an API key in plain text is refused; the instance's keys come only from the environment or the server's credential store, set on the server by its administrator; no route takes, changes or shows a key. (`internal/config/config.go`, `internal/models/secrets.go`; tests `internal/config/config_test.go` `TestProviderAPIKeyInSettingsRefused`, `cmd/sifty/secrets_test.go` `TestAKeyInTheCredentialFolderReachesItsProvider`.)
7. Command-line model adapters run with a reduced environment and reject a reply in which the model tried to call a tool. (`internal/models/cli.go`, `cli_claude.go`, `cli_opencode.go`; tests `internal/models/cli_test.go` `TestCLIClaudeIsolatedEnvironment`, `TestCLIOpencodeToolEventRefused`.)
8. Migrations never drop data the owner entered (dropping derived rows nobody reads is allowed); before applying pending migrations the database is backed up, each migration runs in one transaction, and a database written by a newer version is refused. (`internal/db/db.go`, `internal/db/migrations/`; tests `internal/db/db_test.go` `TestBackupWrittenBeforeMigratingExistingDatabase`, `TestFailingMigrationLeavesVersionUnchanged`, `TestNewerDatabaseIsRefused`.)
9. The daily retention run permanently deletes only vacancies with no application that are expired, or that no profile decided and were published (or first seen) before the collection age limit; each removal writes a tombstone so collection never brings the vacancy back. (`internal/catalog/retention.go`, `internal/catalog/catalog.go`; tests `cmd/sifty/retention_test.go` `TestRetentionExpiredVacanciesWithoutApplicationRemoved`, `TestRetentionRemovesUndecidedVacanciesOlderThanCollectionAgeLimit`, `internal/catalog/catalog_test.go` `TestUpsert_TombstonedURLIsRejected`.)
10. A second server started on the same data folder is refused. (`cmd/sifty/serve_cmd.go`; test `cmd/sifty/serve_test.go` `TestSecondServeOnSameFolderIsRefused`.)
11. Every API call without a valid session is refused with 401, except signing in and out, the version, the access request and joining the waitlist with their challenge, and the provider sign-in's start and callback, which make a session only for a state this browser started within 10 minutes, once, and link an identity only to the account the state was started for; a pending or disabled account cannot sign in; a session with a temporary password reaches only signing out and the password change; a failed session lookup is an error, never a session. (`internal/server/server.go`, `cmd/sifty/session_routes.go`; tests `cmd/sifty/session_required_test.go` `TestEveryAPIRouteRefusesARequestWithoutASession`, `TestAFailedSessionLookupIsAnErrorNotASession`, `cmd/sifty/oauth_test.go` `TestProviderSignInMakesASessionOnlyForAStateThisBrowserStartedOnce`, `TestLinkingAttachesTheIdentityOnlyToTheAccountTheStateWasStartedFor`, `cmd/sifty/access_request_test.go` `TestAnAccessRequestMakesAPendingAccountThatCannotSignIn`, `cmd/sifty/waitlist_test.go` `TestAnAddressJoinsTheWaitlistOnceWithoutASessionAndOnlyAnAdministratorSeesIt`, `cmd/sifty/account_admin_test.go` `TestATemporaryPasswordReachesOnlyTheChangeAndTheChangeKeepsOnlyThisSession`, `TestADisabledOrDeletedAccountLosesItsSessionsAndADeletedOneItsData`.)
12. No API call reads or writes another account's personal data: every personal row is reached only through the session's account, and an id of another account's row is answered as a missing one (404); a job writes only the rows of the account it carries, and its state and error are shown only to that account; administrator routes answer 403 to a member. (`internal/server`, the stores of `candidate`, `inbox`, `formread`, `application`, `fit`, `shortlistcheck`, `catalog`, `runner` job subjects, `cmd/sifty`; tests `cmd/sifty/account_applications_test.go` `TestNoRouteReachesAnotherAccountsData` (every route with an id, the lists, the extension), `TestTwoAccountsDraftingOneVacancyKeepTheirOwnJobsAndAnswers`; `cmd/sifty/account_admin_test.go` `TestAMemberIsRefusedEveryAdministratorRoute` (the administrator routes asked by a member, the settings sections' prefixes held by the mark), `TestAnAccountWithoutModelsGetsNoModelWork`.)

## Executor

- Work only in the working copy and on the branch your lead gave you, and do not read the work repository or another working copy.
- Commit on your branch after each step. Do not merge, rebase, push, tag or release.
- Write only the tests the card's Tests section declares. When a real defect found during work seems to deserve another test, ask your lead.
- Ask the test reviewer yourself to review the Tests section before work, and at the end ask it only about the hunks the acceptance script routes to it.
- A filler card changes neither the spec nor the skeleton; when it needs to, stop and ask. When the card is unclear, needs a file outside its Packages, seems to need a rule in this file or in `docs/` changed, or a tool, hook or permission refuses a command, stop and ask your lead; never route around a refusal. Changing a documented rule so that a test passes is not an executor's decision.
- Before you report, run `make check`, make it pass, and commit. A report counts only what is committed on the branch.
- End with a report: the test reviewer's replies, quoted; what changed for the user; what was removed; which checks ran and their results; what was not verified; open questions.

## Coordinator

- At the start of a session, read `.work/handoff.md`, `.work/backlog.md`, the end of `.work/journal.md` and the output of `git worktree list`, then continue the work in progress as `docs/PROCESS.md` says, which also governs the leads, cards, acceptance, merge and cancellation, releases, rollbacks, incidents, the weekly review, and what the owner is told and asked.
- Get the owner's approval before starting a card that changes described behaviour. Approve budget room only with the skeleton of an epic or stage, by what its spec needs, its entry in `docs/budget-log.md` coming with that branch; do not merge a change over a budget. Decide alone, without asking the owner: merging a card its lead accepted by its Checks and the acceptance steps, releasing work the owner cannot see when `make check` passes, and taking the next card from the current epic until it is empty. Release anything the owner sees only on the owner's word for that release. Keep each open question to the owner as a block in `.work/questions.md`.
- Merge in the main checkout with `git merge --squash <name>` and one commit, only while the branch contains the current main, and write no tracked file yourself apart from what `make release` commits: every other change comes from a lead's branch. In this repository, push only main and release tags.
- Change the process only through a card the owner approved, and keep its total number of lines the same or smaller unless the owner decides otherwise. A new protective rule needs a failure that repeated and must name what it replaces.

## Lead

- Write each card of your area in `.work/cards/<name>.md` with the sections named in `docs/PROCESS.md` and no other section. Name it by a short descriptive name, never by a number. Write no time estimates. Send a card that changes described behaviour, and every question for the owner, to the coordinator.
- Create a card's working copy with `git worktree add .worktrees/<name> -b <name> main`, start its executor and reviewers, accept the branch as `docs/PROCESS.md` says, and hand the coordinator its commit. Do not merge into main, push, tag or release.

## Reviewers

- The critic, the test reviewer and the process reviewer change no file and run no command that writes.
- The critic checks a plan only for skeleton cards and cards that change an API field, storage, the order at startup or the pinned client, and answers two questions: is this one change, or should it be split; and is its Budget change realistic against the code it touches? It leaves tests to the test reviewer.
- For a branch review, the critic reads the final tree after the rebase, the diff and the code around it, and not the card or the executor's report. It checks only what the build cannot: logic that already exists elsewhere in the repository (searched in the whole repository), logic in the wrong module by meaning, old code left beside its replacement, and a filler card that changes its skeleton. It names in one line what it opened and searched, and returns a verdict (ready, ready after fixes, or blocking) with the planned size against the size measured by `make budget`; an overrun over 50% needs a sentence on what it bought. A violation is blocking.
- For a whole-system review, the critic looks for budgets that are exceeded or growing, two mechanisms doing one job, dead code, code that disagrees with `docs/ARCHITECTURE.md`, and areas with several fixes. It returns what to delete or simplify, each with what it removes and its expected budget change, and a proposal for each incident that repeated.
- The test reviewer reviews a card's Tests section before work and refuses a hollow one: a test without a real break, or "none" on a card that touches a protected behaviour. It rules on the hunks the acceptance script routes to it, and checks sceptically a test added during work.
- The process reviewer measures the process each week: test lines added per epic against code, defects the owner found after a merge, violations the critic passed that were found later, and the share of cards per epic against maintenance. A check that never fires is a finding against the check.
