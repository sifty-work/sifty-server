# Budget log

Every change of a budget in the Budgets table of `docs/ARCHITECTURE.md`, newest first. An entry says when the budget changed, which measure, from what to what, what the lines are spent on, and why the change was accepted instead of making the code smaller. Lines are counted the way `scripts/budget.sh` counts them, so this log and the measure cannot drift apart. An entry is never edited once written; a change that is later undone gets an entry of its own.

## 2026-11-30 — room for signing in and the server on a site

The backend code budget goes from 25,396 lines to 25,686, with the skeleton of the first stage of accounts: Sifty on a rented server for its owner, signed in, while the local model stays on his own machine. Measured on this day: 25,394 on the main branch, after the requirement parsing stage took its room; with the empty interfaces of the skeleton, 25,410. The 290 lines are spent on accounts, password hashes, sessions and the delay of failed sign-ins (about 150), the session check, the site's Host and Origin, the cookie and the client address behind the proxy in `server` (about 35), the session routes (about 40), the command that makes an account and changes its password (about 45), and the `--site` flag, its wiring and the collection state in the version answer (about 20). The process grows by about 40 lines for `make deploy`, whose switch, way back and kept builds are shared with `make release`, by the owner's approval of the deploy procedure; the service and site templates are configuration and are not counted. The rise was accepted because the owner approved the stage and its changes of the critical behaviours, and none of it can be paid by removing code: the open local interface it replaces has no code of its own.

## 2026-11-30 — room for reading requirement lists more closely

The backend code budget goes from 25,371 lines to 25,396. Measured on this day: 25,371, with no line left. The new lines go to one approved stage of changes to how requirement lines are read, about 25 lines: a list item such as "Bonus:" opens nice-to-have items, skills whose names are ambiguous count when they stand together in one list, and the requirements section closes at a closing paragraph after its lines. The rise was accepted instead of making other code smaller because the stage was measured on a copy of the data before it was approved, and no room was left under the previous figure.

## 2026-11-30 — room for one confirm rule and the Chrome Web Store extension

The backend code budget goes from 25,370 lines to 25,371. Measured on this day: 25,365. The new lines go to two approved changes not yet merged. About 6 lines decide in the server alone, by the current answer, whether a field is long and whether it waits for Confirm, so the page, the disabled "Submit application" and the extension's stop always agree. Moving the extension to its Chrome Web Store item changes only its key and adds no Go lines. The rise was accepted instead of making other code smaller because both are approved changes the owner asked for, and 5 lines were left.

## 2026-11-30 — sizes by module measured and printed, speed measures enforced

No budget figure changes. The sizes by capability in `docs/ARCHITECTURE.md` were estimates that added up to 18,350 lines against a backend of 25,335; they are replaced by today's measure per line of `layers.txt` (collection 4,035, analysis 4,004, fit 1,832, lists 1,907, profiles 3,259, application 3,358, upkeep 79, mechanisms 4,511, wiring 2,293, outside 57), which `scripts/budget.sh` now prints on every run, reading the packages from `layers.txt`, without failing on them. The p95 of the list and of the vacancy view now fail the run when over 50 ms and 30 ms twice in a row (one more measure of a slow one, with the machine's load printed). Printing instead of enforcing per module was decided because a limit per module would need a raise for almost every change, while the total already holds the backend.

## 2026-11-29 — room for the CV the extension attaches and for a plus inside a required line

The backend code budget goes from 25,307 lines to 25,370. Measured on this day: 25,302. The room left under the previous figure went to two approved changes now merged: pay just below the minimum shown as close (about 5 lines) and a field of My data the drafting model names taken only when the question names it (3 lines). The new lines go to two approved changes not yet merged. About 35 lines serve the PDF marked as the CV to the Sifty extension and say so in a note. About 33 lines cut a required line only at real sentence ends, so a "plus" inside it makes only its own part nice to have, and drop a cut part that talks about the company. The rise was accepted instead of making other code smaller because all four are approved changes the owner asked for, and 5 lines were left.

## 2026-11-29 — room for a place question answered only with a place, and the employer search's time limits

The backend code budget goes from 25,294 lines to 25,307. Measured on this day: 25,254, with the 40 lines left under the previous figure kept for two approved changes not yet merged. The lines go to two changes. About 5 lines let a question about a place take from My data only the location, city or country, so a slip of the drafting model can no longer put the current employer into it. About 8 lines stop the employer search after 30 seconds, or 120 seconds when the user asked for it, as `docs/behaviour/application.md` already promised. The rise was accepted instead of making other code smaller because the first fixes a wrong answer found on a real form and the second makes the code keep a documented promise, and no room was left.

## 2026-11-29 — room for pay shown close to the minimum, skill families and a CV the extension can attach

The backend code budget goes from 25,247 lines to 25,294. Measured on this day: 25,247. The lines go to three approved changes. About 5 lines show pay just below the minimum as close, and further below with its percentage. About 7 lines count a skill you lack as close when you hold another skill of its family. About 35 lines let one PDF in Files be marked as the CV, serve it to the Sifty extension and say so in a note. The rise was accepted instead of making other code smaller because all three are approved changes the owner asked for, and no room was left under the previous figure.

## 2026-11-29 — room for the Shortlist check queued in the background after a quiet pause

The backend code budget goes from 25,221 lines to 25,247. Measured on this day: 25,216. About 31 lines go to one approved change, 13 more than the 18 kept for it: every time Fit has been recomputed, and once at start, the Shortlist checks of the vacancies in Shortlist that are missing or out of date are queued in the background through the vacancy page's own rule, after two minutes without a further change so a run of edits costs one round of checks. The rise was accepted instead of making other code smaller because the owner asked for the check to be ready when a vacancy is opened and for the pause, and the room left under the previous figure was 5 lines.

## 2026-11-29 — room for clean company names and a Shortlist check ready before it is opened

The backend code budget goes from 25,210 lines to 25,221. Measured on this day: 25,197. The lines go to two approved changes. About 6 lines drop from a company name a trailing web address and a parenthesis that holds an address or an accelerator or funding tag ("Hedge (YC)" becomes "Hedge"). About 18 lines queue the Shortlist check of a vacancy when it is moved to the Shortlist, and once at start for every Shortlist vacancy whose check is missing or out of date, so the check is ready when the vacancy is opened. The rise was accepted instead of making other code smaller because both are approved changes the owner asked for, and the room left under the previous figure was 13 lines.

## 2026-11-29 — room for vacancy pages that give no words, and a company exclusion that follows a renamed company

The backend code budget goes from 25,160 lines to 25,210. Measured on this day: 25,156. The lines go to three approved changes. About 13 lines stop a vacancy page that gives markup without a single word from counting as the vacancy's text, find the Greenhouse board of a careers page whose own host does not name it, and read again the vacancies already stored with such an empty text. About 22 lines read a vacancy listed on jobs.gem.com through Gem's public job post. About 15 lines are kept for a company exclusion that follows its company when collection renames it, a change waiting for the owner's word. The rest is a small margin. The rise was accepted instead of making other code smaller because each of these is an approved change of the collection of vacancies, and the room left under the previous figure was 4 lines.

## 2026-11-29 — room for vacancy texts that arrive escaped or as one block

The backend code budget goes from 25,140 lines to 25,160. Measured on this day: 25,139. About 18 lines go to one approved change of how a vacancy's text is read: a description that arrives with its HTML escaped ("&lt;p&gt;", from LinkedIn through Paradigm and from compound.xyz) is decoded and read as HTML, a tag left without its "<" ("p&gt;", "/li&gt;") ends a block, a "•" inside a paragraph starts a new item, and a stored text is read through the same rules so vacancies already collected are read again. The rest is a small margin. The rise was accepted instead of making other code smaller because this is an approved change of the reading of vacancies, and the room left under the previous figure was 1 line.

## 2026-11-29 — room for reading places, collecting them, and the counts of the last run

The backend code budget goes from 24,980 lines to 25,140. Measured on this day: 24,965. The lines go to five approved changes. About 27 lines read more place labels (country names such as Czechia and Türkiye, "US-NYC", "Bethesda MD", "Beaverton, OR") and stop one place without a country from making a vacancy's places unknown when another of its places names one. About 60 lines read a place and a work mode that the vacancy text states but analysis misses (a place alone on a line, a place in the title, location lines without a colon, a place in a "based in" phrase). About 3 lines cap at 40 an onsite or hybrid vacancy that states no place at all, for a profile that relocates only to chosen places. About 60 lines collect the place that some sources lose before analysis (a board page saved without its description, a location block not read, a vacancy whose text was not fetched). About 25 lines are kept for the counts of the last run, a change being planned. The rise was accepted instead of making other code smaller because each of these is an approved change of the fit or of the reading and collection of vacancies, and the room left under the previous figure was 15 lines.

## 2026-11-29 — room for relocation places in Fit, the Nice to have marker rule and key facts after the heading change

The backend code budget goes from 24,930 lines to 24,980. Measured on this day: 24,915. About 33 lines go to relocation places counting in the Location criterion of Fit, so a vacancy that needs presence outside Can work in and the relocation places is penalised unless the employer offers visa help. About 12 lines go to the rule that a Nice to have marker inside a requirement line keeps that line optional. US cities read with their state code came out 2 lines over their plan. The rest is room for correcting the key facts after the move of requirement headings, which is being checked. The rise was accepted instead of making other code smaller because each of these is an approved change of the fit or of the reading of vacancies, and the room left under the previous figure was 15 lines.

## 2026-11-29 — room for document routes, heading placement, visa offers, US cities, the Fit cap and relocation places

The backend code budget goes from 24,790 lines to 24,930. Measured on this day: 24,783. About 12 lines go to the API description of the routes that write their own answer (a document upload, a document's text and file, the profile photo), so `api/openapi.yaml` says what they answer, and to reading a document's text whenever it has one. About 2 lines go to placing a heading on the line that is wholly the heading. About 5 lines go to a visa offer read only from an offer, not from an application-form question or a refusal. About 12 lines go to US cities read with their state and without a country. About 73 lines go to the cap on Fit when most required lines name nothing My data holds: the entry of 24,660 gave it up to 50, and the exact list of words it needs took more. About 33 lines go to relocation places counted in Fit's Location. The rise was accepted instead of making other code smaller because each of these is an approved change of the fit, the analysis or the API, and the room left under the previous figure was taken by the settings editor.

## 2026-11-29 — room for editing the settings file in the application

The backend code budget goes from 24,730 lines to 24,790. Measured on this day: 24,711. About 78 lines go to Settings › Advanced, the settings file edited as text: reading the file and replacing it from text under the store's lock with the same check as at start (a key in plain text, an empty text or an invalid file is refused and nothing is written), a backup of each saved text in the one backups folder, the cached adapter of every provider whose configuration changed dropped so the next call uses the new one, the two routes, and the refusal and ignored-keys sentences moved into one place each. The rise was accepted instead of making other code smaller because the editor is described behaviour that was never built, the only way to add a provider was to edit the file by hand and restart, and the room left under the previous figure was 19 lines.

## 2026-11-29 — room for reach counts per profile and one company-name rule

The backend code budget goes from 24,660 lines to 24,730. Measured on this day: 24,574. About 98 lines go to the reach counts of a profile: how many vacancies each target role, keyword and "All of these" term finds on its own by the rule the visibility filter uses, and how many collected vacancies no profile's search finds, counted in one pass over the set the Inbox draws from. About 7 lines went to one rule for a company name without its legal suffix, used wherever two names of one employer are compared. The rise was accepted instead of making other code smaller because the reach counts are an approved change of the profile and the room left under the previous figure was 86 lines.

## 2026-11-29 — room for relocation to chosen places, weekly exchange rates and two Fit rules

The backend code budget goes from 24,460 lines to 24,660. Measured on this day: 24,420. About 45 lines go to relocation to chosen places: the profile says No, To these places or Anywhere, keeps the chosen countries and regions only while To these places is set, refuses a place it does not know, and the Shortlist check is told the choice in words. Up to 100 lines go to the weekly exchange rates, whose fetching and storing did not fit the previous figure. About 5 lines go to a Fit penalty for a skill from the vocabulary that the vacancy asks for and My data does not hold. Up to 50 lines go to a cap on Fit when most of a vacancy's required lines name nothing My data holds, so such a vacancy no longer reads as a good fit. The rise was accepted instead of making other code smaller because each of these is an approved change of the fit or the profile, and the room left under the previous figure was 40 lines.

## 2026-11-29 — room for answers checked against their shape, the application module and the daily limit of web searches

The backend code budget goes from 24,400 lines to 24,460. About 20 lines more than planned go to checking an answer from the opencode command-line adapter against the asked shape: a small checker of the keywords the task shapes use (object, array, string, integer, boolean, required and unknown keys, allowed values, the most items), so a wrong shape is asked again once and then refused instead of being stored. About 20 more than planned went to moving the application policy into its own module: the interfaces to profiles and the catalogue with their adapters, and a copy of one answer type that keeps the interface description unchanged. The rest goes to automatic web searches counting in the daily limit of background calls, and to the weekly exchange rates.

## 2026-11-29 — room for weekly exchange rates and answers in the shape asked

The backend code budget goes from 24,300 lines to 24,400. About 75 lines go to exchange rates: salaries were converted by rates fixed in the code, so a vacancy paid in pounds or francs drifted against the user's minimum; the reference rates of the European Central Bank are now fetched once a week, stored, and used unless the settings name a rate, with the built-in ones when offline. The rest goes to the command-line adapter for opencode, which did not tell the model the shape of the answer, so a structured task through it succeeded by chance: the shape now goes into the prompt, the answer is checked against it and asked again once.

## 2026-11-29 — room for one application module

The backend code budget goes from 24,240 lines to 24,300. About 35 lines go to moving the application policy out of the command wiring into a module of its own (which form a vacancy gets, closed, unreadable and e-mail applications, a pasted form, Retry), where the wiring only wires; about 5 to keeping a second paid drafting call from starting while one for the same vacancy is queued; the shared company key saves about 5; the rest is room for the careers page reached from the employer's home page.

## 2026-11-29 — room for the next collection time and kept skill lines

The backend code budget goes from 24,200 lines to 24,240. About 18 lines go to two small changes the user sees: the server states when the next collection runs (none while paused, with automatic collection off, or offline), so the status line stops promising a run that will not come; and a skill named in several requirement lines keeps all of them, so no requirement line disappears from the vacancy page. The rest is room for the careers-page link to a job on any hiring system.

## 2026-11-29 — room for one list of host roles

The backend code budget goes from 24,180 lines to 24,200. The lines go to one list of host roles: `sites.yaml` now says which hosts are applicant tracking systems and which are aggregators, `source.Role` answers by domain suffix, and analysis reads the origin of an address from it instead of its own list of employer hosts, which is removed. The lines are spent on the role field and its validation, `source.Role` and the fingerprint of the roles that moves the worker versions.

## 2026-11-29 — room for caps from required requirements

The backend code budget goes from 24,150 lines to 24,180. A vacancy whose required requirements are mostly unmet, or of which none is checked, scored as a strong fit because the other criteria carried it; two caps now hold the score down and say why. The lines are spent on the caps, their reasons, and one table of verdict values shared with the requirements criterion.

## 2026-11-29 — room for answering a pasted form in a job of its own

The backend code budget goes from 24,120 lines to 24,150. Answering a pasted form was queued as the same job as reading the employer's form, so whichever came first swallowed the other; it is now a kind of work of its own. The lines are spent on its registration, its run (answer the stored form only when it is the pasted one) and the retry that picks the right kind for the stored form.

## 2026-11-29 — room for topics of facts

The backend code budget goes from 23,950 lines to 24,120, and the frontend code budget from 7,850 to 7,880. The profile's Facts and answers tab groups facts by topic with a short statement each, and saved answers by what their question asks, as its design shows; a model writes those in the background, as a kind of work the user can give a stronger model. The lines are spent on that kind of work, its task and reply, the columns that keep topics and statements, and the job that classifies what is new when the tab is opened.

## 2026-11-29 — more room for applying by e-mail

The backend code budget goes from 23,850 lines to 23,950. Paste took 168 lines instead of the 65 planned, because finding the questions and storing the corrected list are two steps the user confirms between, and a stored form is answered again without reading the site only when the user retries; applying by e-mail took 93 instead of 60, because the address the user types must survive every later search and the e-mail form must give way to a readable form found later. Both are delivered as the specification describes, and the reviews found no simplification of this size.

## 2026-11-29 — room for pasting a form and applying by e-mail

The backend code budget goes from 23,700 lines to 23,850 and the frontend budget from 7,700 lines to 7,850. The specification describes Paste on the Application page, and a vacancy whose only way to apply is an e-mail address now gets a drafted subject and letter the user sends from their own mail program. The backend lines are spent on reading the questions of a pasted form from its text with one model call when code finds none, and on the address the user types and the letter drafted as two fields of the form; the frontend lines on the paste field and the e-mail step of the Application page. Both are delivered capabilities of the application that the owner asked for, and no simplification of this size was at hand.

## 2026-11-29 — room for the employer search steps and the saved answers

The backend code budget goes from 23,600 lines to 23,700. The third and fourth steps of the employer search took 168 lines instead of the 100 planned: a search error is now returned so the search is retried instead of being recorded as "no page", the board and the web search cut titles by one rule that also drops the "Job Application for" prefix applicant tracking pages carry, and the careers page scan keeps an application e-mail address on the company's own domain. The rest is for keeping one saved answer per question and vacancy on the profile's Answers column.

## 2026-11-29 — room for the facts page and the employer search steps

The backend code budget goes from 23,420 lines to 23,600. The web search providers took 209 lines instead of the 110 planned, because the specification promises the quota left where a provider reports it and three providers rather than one, so the room raised for both parts of web search was spent on the first. The new lines are for the profile's facts page (each fact's own wording and the vacancies its requirement came from, matched the way requirements are decided) and for the third and fourth steps of the employer search, the application e-mail address a careers page may show instead of the job, and the stored quota refusal.

## 2026-11-29 — the backend gets room for web search

The backend code budget goes from 23,200 lines to 23,420, counted the way `scripts/budget.sh` counts. The specification already describes web search as the third and fourth steps of the employer search and Settings › Web search, but only its interface was built, so a vacancy from a job site that hides the employer's page could not be applied to. The lines are spent on the three providers the specification names behind one interface, the provider setting and its key, the two search steps with the choice among results and the scan of a careers page, and the stored quota refusal shown on the vacancy and in the status bar. The backend sits at its limit and no simplification of this size was at hand.

## 2026-11-28 — the backend gets room for country lists read as anywhere

The backend code budget goes from 23,000 lines to 23,200, counted the way `scripts/budget.sh` counts. Aggregators state a role open everywhere as a list of every country, which the vacancy page showed as a work authorization in nearly two hundred countries. The lines are spent on reading a list of every country as worldwide, showing a list that misses a few countries as "Anywhere except" them while Fit still judges the real list, naming the user's own authorization on a matched restricted role, and "Any" for a time zone that spans every band. The rest of the room is for the next fixes of the vacancy page the owner is reviewing; the change was accepted instead of trimming because the backend sits at its limit after the company block and no simplification of the same size was at hand.

## 2026-11-28 — the backend gets room for the company block of the vacancy page

The backend code budget goes from 22,900 lines to 23,000, counted the way `scripts/budget.sh` counts. Vacancy page redesign approved by the owner: company block. The lines are spent on the two lists the vacancy view gives about the vacancy's company, the company's other open roles and the profile's past decisions on its roles (one query each, and the view fields).

## 2026-11-28 — the frontend gets room for Auto-fill and the vacancy header

The frontend budget goes from 7,500 lines to 7,700, counted the way the web client's `scripts/budget.sh` counts. Measured with the change: 7,531. The lines are spent on the vacancy header and the three application steps the owner's designer drew (Not for me with its reasons, the ⋯ menu, Prepare application, the steps strip, about 70 after the outcome dialog they replace was removed) and on Auto-fill from step 2 (finding the Sifty extension, matching the form's site against the extension's list, the button and its states, about 110). About 50 lines remain for the fixes of the next acceptance. The rise is taken under the owner's standing permission of 2026-11-24.

## 2026-11-28 — the frontend gets room for answer cards and Sifty's assumptions

The frontend budget goes from 7,200 lines to 7,500, counted the way the web client's `scripts/budget.sh` counts. Measured with the change: 7,348. The lines are spent on the final design of the Application tab: each open answer as a card with its comment box, quick instructions, the model's reply or question, versions, the basis behind "Based on N facts", the character or word count and in-place editing; the other answers as rows of "Sifty's assumptions" with Confirm all; the facts told to Sifty with Delete; and the Rewriting model picker. The answer conversation they replace, about 140 lines, is removed. About 150 lines remain for the vacancy header the owner's designer is drawing. The rise is taken under the owner's standing permission of 2026-11-24.

## 2026-11-28 — the backend gets room for forms read from the page and for Paste

The backend code budget goes from 22,550 lines to 22,900, counted the way `scripts/budget.sh` counts. Measured on this day: 22,523. The 350 lines are spent on the rest of the reading stage `behaviour/application.md` already describes: reading a form from the page's HTML (a decode that exposes a page's fields to a template, used first for Lever, whose questions sit as data in the page), the general HTML template for a form written in the page (Teamtailor, an employer's own site), and Paste, which reads a copied form with the same templates and by lines before one model call. The rise is taken under the owner's standing permission of 2026-11-24.

## 2026-11-28 — the backend gets room for finding employer pages and for hiding another company's name

The backend code budget goes from 22,450 lines to 22,550, counted the way `scripts/budget.sh` counts. Measured on this day: 22,289 on the main branch, with 84 lines on the way for the user's own words. The 100 lines are spent on two changes. The first finds the employer's page where it was missed: an Ashby board whose posting data no longer names the organization, a title that differs only after its head, a Greenhouse job on an employer's own careers page without a board token, and a brand that hires through its parent's board (a small data file maps the brand to the board), plus a closed posting shown as closed instead of unreadable. The second hides, in what the model receives, the name of the company a saved answer or the user's words were written for when the form belongs to another company, so that name cannot reach a new answer. The rise is taken under the owner's standing permission of 2026-11-24.

## 2026-11-28 — the backend gets room for the user's own words

The backend code budget goes from 22,300 lines to 22,450, counted the way `scripts/budget.sh` counts. Measured on this day: 22,289. The 150 lines are spent on keeping what the user tells the model in an answer conversation as the user's raw words: a table beside Questions & Answers, its store, two routes to list and delete them, and passing them to drafting and to the conversation as context. Conversations are deleted with their form, so the words need their own store to make every later draft start from more of what is true about the user. The rise is taken under the owner's standing permission of 2026-11-24.

## 2026-11-28 — the frontend budget corrected for a miscount

The frontend budget goes from 6,900 lines to 7,200. The entry below measured 6,383 lines on the web client's main branch before the Application tab and the API key lines were merged into it; after those merges main measured 6,775, already over the 6,600 of that day, so the merge went over the budget, which the process does not allow. With the answer conversation (235 lines) the client measures 7,010. The 7,200 lines hold that figure and the planned room for keeping a finished answer's facts, about 50, plus about 140 of margin for the fixes the stage's acceptance will bring. It was accepted instead of making the client smaller for the same reason as the entry below: the profile editors, where the estimate expected lines to be recovered, are not being changed in this stage.

## 2026-11-28 — the frontend gets room for the answer conversation

The frontend budget goes from 6,600 lines to 6,900, counted the way the web client's `scripts/budget.sh` counts. Measured on this day: 6,383 after the Application tab and the API key lines. The 300 lines are spent on the second stage of `behaviour/application.md` in the web client: the Application tab in two columns with a conversation with the model about the answers, Discuss on each question and taking a proposed version into the answer, about 250, and room for keeping a finished answer's facts, about 50. The rise is made with the second stage's skeleton under the standing permission recorded on 2026-11-24. It was accepted instead of making the client smaller because the profile editors, where the estimate expected lines to be recovered, are not being changed in this stage.

## 2026-11-28 — the backend gets room for drafted answers

The backend code budget goes from 21,800 lines to 22,300, counted the way `scripts/budget.sh` counts. Measured on this day: 21,745. The first stage of `behaviour/application.md` answers only the fields the code knows from My data, and those are the fields a browser already fills; the questions an application is judged by ("why this company", "describe your experience with X") stay empty, because the drafting call did not fit the previous figure. The 500 lines are spent on the second stage: the drafting call with its evidence checks, about 250; a sponsorship or work authorization question about the country the candidate lives in, answered from the location and authorizations in My data, about 30; keeping a finished answer so later drafts start from it, about 150; room for the drafting call to ask the candidate for a missing fact instead of writing filler, about 70. The rise is made with the second stage's skeleton under the standing permission recorded on 2026-11-24. It was accepted instead of making other code smaller because the whole-system reviews of 2026-11-27 and 2026-11-28 found about 90 lines that could go without changing behaviour, and the classification of unknown labels, about 70 lines planned under the previous figure, is dropped from the stage because it served fields a browser fills.

## 2026-11-28 — the backend gets room for the first stage of applications

The backend code budget goes from 20,000 lines to 21,800, counted the way `scripts/budget.sh` counts. Measured on this day: 19,814. The 1,800 lines are spent on the first stage of `behaviour/application.md`, which until now had interfaces only: finding the employer's page from the listing's link, the public boards and a web search, about 300; the Brave and Tavily web search clients with their daily limit, about 150; reading forms from the public data of Greenhouse, Ashby and Workable, from a page's HTML and from a pasted form, about 500; answers from My data, the classification of unknown labels and the drafting call, about 500; the stored forms and fields with their routes, about 200; the jobs and settings that wire them, about 150. The rise is made with the stage's skeleton, so each card of the stage is measured against its own planned size and the stage as a whole against this figure. It was accepted instead of making other code smaller because the reductions the whole-system review of 2026-11-27 proposed, about 130 lines of code and the 279 lines the measure stopped counting, are far below what the stage needs.

## 2026-11-27 — test fakes and a development tool leave the backend count

The backend code measure stops counting `internal/models/fake.go` and `internal/fetch/fetchtest` (127 lines), which only tests use and which live outside `_test.go` files because tests of several packages share them, and `cmd/uncomment` (152 lines), a development tool that `layers.txt` already marks as outside the application. The budget stays 20,000 lines; the measure drops by 279. The owner decided it the same day, after a whole-system review found only about 35 lines that could go without changing behaviour: the budget limits the size of the application, and these lines are not part of it. The API generator in `cmd/sifty` stays counted, because it is built into the application.

## 2026-11-27 — budgets recorded late

The owner raised the frontend budget from 6,200 to 6,600 lines (goal lists per criterion) and the backend budget from 18,500 to 20,000 lines (vacancy analysis by code), both on 2026-11-27; `scripts/budget.sh` carried the new figures but this table and log did not, and are brought in line here.

## 2026-11-24 — the frontend gets room for the Monitor logs page

The frontend budget goes from 6,000 lines to 6,200, counted the way `scripts/budget.sh` counts. The 200 lines are spent on Settings › Monitor › Logs in the web client: the list of failed jobs and the list of the last warnings and errors of the log with their attributes, which `GET /api/logs` serves. The owner decided the rise the same day. It was accepted instead of making the client smaller because the page reads one new endpoint and shows two lists, and its lines are not taken from another capability; the estimate of the frontend (foundation 700 to 900) rises by the same 200, so the gap to the budget stays at about 450 lines, to be recovered in the profile editors. The backend budget is untouched.

## 2026-11-24 — the process grows to hold the release and rollback commands

The size of the process, which is `docs/PROCESS.md`, `AGENTS.md` and the scripts behind `make release`, `make rollback` and `make budget`, goes from 255 lines to 424 as `wc -l` counts them (from 190 to 337 counted the way `scripts/budget.sh` counts, without blank lines). `docs/PROCESS.md` and `AGENTS.md` keep their length; the 169 new lines are `scripts/release.sh` (144) and `scripts/rollback.sh` (25), which carry the release steps `docs/PROCESS.md` already described and that the coordinator did by hand: the refusals, the version, the build, the wait for collection, the switch with its way back and the restored database copy and its refusal to restore over a build that still holds the data folder, the changelog move, the tag and the five kept builds, and the return to the previous build, which asks for confirmation when it would discard data written since the release. The owner gave a standing permission the same day to raise any budget as long as this log records when, what, why and what the lines are spent on, and that permission covers this rise; the code budgets are untouched. The lines were accepted instead of a shorter command because the steps they hold are the ones the coordinator was performing by hand on the owner's live data folder, where a forgotten step costs a stopped application or a lost database.

## 2026-11-24 — the first line of the log

No budget has changed. The table stands as it was first written: backend code at most 18,500 lines, frontend code at most 6,000, and beside them the measures of data size, model calls per kind of work, and list speed. Measured on this day: backend code 15,271 lines, frontend code 5,746.
