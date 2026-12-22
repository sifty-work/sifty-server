# Inbox, search and the vacancy page

What the user gets: for the chosen profile, the vacancies that fit its search, in four lists (Inbox, Shortlist, Applied, Dismissed) that all search and filter the same way; one decision per vacancy and profile made from the keyboard; and a vacancy page that shows how the vacancy fits, what it asks and its full text.

## Layout

- On a phone the layout, the lists, the vacancy page and the decisions follow `phone.md`; what it does not name works as here.
- The header carries the stage tabs "Inbox N", "Shortlist N" and "Archive N", the profile switcher (a target icon in the profile's colour, the profile's name and ▾), the user's menu (a person icon, the login and ▾) and the Settings button. Archive counts Applied and Dismissed together. The counts also carry how many Inbox roles were first collected since local midnight of the server's clock.
- The Sifty logo in the header animates while jobs are collected or a model works; hovering it names what runs, and a click plays one sweep.
- A status bar along the bottom of every page shows collection, messages, analysis and model work (see `application.md`).
- Archive has two tabs, Applied and Dismissed, as a switch at the right of the list's toolbar, in the row with Filters, where Inbox and Shortlist have the sort.
- Opening a profile or Settings replaces the working area. Changing the stage clears the selected vacancy, the held Unread row, the error and the notice; Archive opens on Applied.
- Changing the profile reloads the list for that profile.
- The list width is changed by dragging its edge within limits; a double click resets it; the width is remembered in the browser.
- When the server does not answer, a banner reads "Sifty server is not responding. Retrying…".
- A list that cannot be loaded shows an error, not an empty list: when the server answers with an error, the list and the detail area show its sentence; Saved answers and the blacklisted words of a profile say that they could not be loaded.
- An action the user asked for that fails shows a message over the page, at the bottom right, that stays until it is closed with its cross or Escape, or the action is tried again; a new failure of the same action replaces it, so messages never stack up. An action whose result shows in place (a decision, a skill answer, a saved field) shows no message when it succeeds; the exception is "Not for me" on a Shortlist vacancy page, whose message offers Undo (see "Stages and decisions"). A value a field refuses, and a page or list that cannot load, are said in place, not over the page. A background load or refresh that fails stays silent.
- While a local model loads, a strip reads "Loading model <name> · m:ss", or "Model load failed: …".

## Which vacancies a profile sees

- **Expired vacancies** (past their `expires_at` date) are left out of Inbox, Shortlist and Dismissed and their counters. Applied is not affected: a vacancy the user applied to is shown even if its listing has since expired.
- **A vacancy its source no longer lists** (see `collection.md`) is left out of Inbox and Shortlist and their counters, with "New today" and the counts beside the Sources filter, unless the request includes it (`includeUnlisted`); Dismissed and Applied show and count it. In Inbox it cannot be selected: its "Select" action is disabled with the note "This role is no longer on the site, so it cannot be selected.", and a decision to Shortlist is refused with that sentence; Undo and Restore are not refused. Nothing queues a Shortlist check or an employer search for it by itself (moving it into Shortlist, opening its page, the search at start-up, the checks after a profile change); "Retry" and the employer-site search the user asks for still run. The switch "Show delisted" beside Published includes it.
- **Whose vacancies.** Inbox, its search, its counters, "New today", the company block and the Holding line show a vacancy to an account only when one of the account's own sources lists it, or when it was collected before sources belonged to accounts and is not listed only by sources the account has removed. A source switched off still counts; removing a source takes out of Inbox the vacancies no other own source of the account lists, and a vacancy the account decided stays in its stage. Vacancies another account's sources found are not shown.
- **Inbox** shows the vacancies with no decision in this profile that fit its search:
  - **Target roles and keywords.** When the profile has both, a vacancy fits when a target role is in its title and a keyword is in its title, tags or text. When it has only one of the two, only that one applies. A profile with neither sees an empty Inbox. Terms match whole words and phrases, ignoring case and punctuation. The last word of a term also matches its English plural ("Engineer" finds "Engineers", "Branch" finds "Branches") and, when it is a plural, its singular ("Smart contracts" finds "smart contract"); the other words of a term stay as written, and a term never matches inside another word ("Lead" does not find "Leadership"). Forms follow plain English spelling ("es" only after s, x, z, ch or sh; a plural is cut back to its singular only when the singular is at least four letters); a last word of two letters or fewer, or written with a capital after its first letter ("CSS", "AWS", "iOS"), takes no forms.
  - **All of these.** Every term listed under "All of these" must be in the vacancy's title, tags or text. Terms match as in the line above.
- **Shortlist, Applied and Dismissed** show every vacancy the profile decided that way, whether or not it still fits the search, so a decision never disappears when the search changes or a vacancy's text is removed.
- **The blacklist** hides a matching vacancy in every list (see below).
- Counters count the same sets.

## Blacklist

Each account has one blacklist, managed in Settings › Blacklist: one row for each entry, with its value and under it its kind and scope ("company · All profiles"), and a remove icon; under the rows, a two-way choice "Word" or "Company", the value field and "Add". With no entries the page says "The blacklist is empty."

- An entry is a **word** or a **company**, and it applies to **all profiles** or to **one profile**.
- A word matches as a case-insensitive substring of the title or the company. A company matches the exact company name after normalisation. A company entry also matches a vacancy whose apply address points to that company's Greenhouse board.
- A matching vacancy is hidden everywhere: in every list, in counters and in search. When every account's blacklist has a matching entry for all its profiles, the vacancy's assessment and the fetching of its page stop as well (see `collection.md`).
- While a word is typed, the form shows "Would hide N roles".
- "Block company" on a vacancy adds the company to the blacklist for all profiles. It is offered only when the role names an employer, which a role stored before employers became required may not.
- The "Except" field on a profile page shows and edits the blacklisted words of that profile in the same blacklist.
- Removing an entry shows the hidden vacancies again at once.

## The list

**A row shows:**

- the company;
- in Applied, ◷ "Listing expired" when the vacancy is past its expiry date; ✓ "Shortlisted" for a vacancy shortlisted from Inbox in this session;
- in every list, Fit (see `assessment.md`);
- the title;
- the location: as stored when it has no more than three entries separated by " · ", otherwise the first two and "+N more" ("Remote · AD +188 more"), with the full text on hover when shortened; a list of every country of the reference list shows as "Anywhere", and one that leaves out one to five of them as "Anywhere except Poland, Chile"; "Location unstated" when empty;
- in Applied, "· Applied <date>"; in the other lists, "Applied <date> from <profile>" when the user applied to this vacancy from any profile (a deleted profile is named by its last name);
- the publication line: "Published <date> · <age>", "Source date … (unverified)" or "Publication date not reported"; for a vacancy its source no longer lists it ends with " · No longer on the site" and the whole line is olive, the yellow the logo's word starts with.

**Read and unread.** An unread row is bold. Opening it marks it read for all profiles. With the Unread filter on, the row stays visible until the user selects another one ("Opening marks a role read. It stays here until you choose another role."). The exception is "Not for me" in Shortlist: the vacancy leaves the list once the server has saved the decision.

**Decisions in this session.** A vacancy shortlisted or dismissed from Inbox stays in the list until reload, shown as decided, and can be undone. Under the list: "N dismissed this session — they disappear next time." The selection moves to the next undecided vacancy, wrapping around. It moves at once, while the decision is saved; when saving fails, the server's reason shows, or "Could not save decision" when there is none, an open dialog closes, and the vacancy is no longer shown as decided and is selected again.

**When a vacancy leaves the open list** — moved to another stage, deleted, or hidden by blocking its company — the selection moves to the next vacancy below it, or to the one above when it was the last. After a decision it moves at once and the list reloads once the decision is saved; a failed save shows its message and selects the vacancy again.

**The working area always shows a vacancy while the list holds one.** On start, and whenever the list changes stage, profile, query or filters and no vacancy is open, the first vacancy of the list opens by itself; opening it this way does not mark it read, since the user did not choose it. While the next vacancy loads, the previous one stays in the working area, dimmed after a moment, and its buttons and action keys do nothing until the next one is shown. When the list holds nothing, the working area reads "No roles" and "This stage has no visible roles. Change stage or filters, or collect jobs in Sources."; while the list is loading, and while the server does not answer, it shows nothing.

**Empty states:**

- with a query or filters: "No matching roles. Adjust your filters." and a "Reset filters" button;
- Inbox: "Inbox zero. Collect more jobs in Settings → Sources." for every account;
- Shortlist: "Nothing shortlisted yet — press Y in Inbox.";
- Applied: "No applications yet.";
- Dismissed: "No dismissed roles."

**Freshness.** The open list picks up new vacancies within 10 seconds. After a decision only that vacancy is reloaded. A reload never undoes on screen a decision the user has just made.

## Search, filters and sort

- **Search** ("Search company, role, tech", key `/`) finds a case-insensitive substring in the title, company, tags and text; in the text, punctuation counts as a space. A vacancy whose text was removed is found by its title, company and tags only. A query shorter than 3 characters matches title, company and tags only.
- **Filters**, in a panel with a count of active filters:
  - Fit: Strong 75+, Partial 55–74, Weak, Not scored, without counts; a dimmed result counts as Not scored;
  - Published: All, 7 days or 30 days, by the vacancy's publication date; a vacancy with no publication date passes every choice; beside it, in Inbox and Shortlist, the switch "Show delisted", off by default, which includes vacancies their source no longer lists (Archive always shows them);
  - Role: Remote (remote, anywhere or telecommute in the location); Leadership title (CTO, Head, Director, Manager, Lead, not "lead generation");
  - Sources: one checkbox per source of the account's own with its count; another account's sources are not offered;
  - Unread (not in Archive);
  - "Showing N / M roles" and "Reset filters", which clears filters, query and Unread and sets the sort to Best fit.
- Search and filters work the same in all four lists, Dismissed included.
- **Sort** Best fit or Newest, as defined in `assessment.md`, in Inbox and Shortlist. Applied and Dismissed are sorted by the date of the decision, newest first.
- The query, the filters and the sort are remembered in the browser.
- **The list arrives in windows.** A request names a window with `limit`, a whole number from 1 to 200 (100 when left out), and `offset`, a whole number from 0 (0 when left out); the rows are that part of the chosen order, so the next window continues where the last one ended. A `limit` or an `offset` that is not a whole number in range is refused with a sentence and nothing is listed. An `offset` past the end gives no rows and is not an error.
- **`matching`** is the number of roles the query and the filters select, counted whole and the same for every window; `total` stays the number of roles in the stage, which the stage tabs show. The stage counts, the counts beside the Sources filter and the empty text are counted over the whole selection, never over the window, so moving to another window changes none of them.

## Stages and decisions

A vacancy has one stage per profile: Inbox (no decision yet), Shortlist, Applied or Dismissed.

| Stage | Actions |
|---|---|
| Inbox | "Select Y", "Dismiss N". After a decision in this session: "Moved to Shortlist" or "Dismissed — hidden after this session", with Undo. With `dismiss_reasons_v1`: "Select Y" first; then "Dismiss N", which dismisses at once with no reasons; then the line "What didn't fit? It helps Sifty tune recommendations for this profile." and the reason checkboxes "Title", "Seniority", "Skills", "Other details", "Terms", "Company" and "Can't find the listing", always shown. "Skills" and "Other details" are followed by how many of their items match out of all of them, for example "Skills (2 of 7 match)" and "Other details (3 of 12 match)": for Skills the vacancy's skill chips (see "Skills" in assessment.md), matching those the vacancy page draws as ✓ or as covered (a chip of alternatives met by another of them); for Other details its rows, matching those the vacancy page shows ✓, the Shortlist check's ✓ included; with no parentheses when there is nothing to count. Sifty never ticks or predicts Other details; only the user does. A reason Sifty predicts is ticked when the vacancy opens and shows its why in grey beside the label; the user may untick it and tick others. Then one button, "Not for me", which dismisses with the boxes ticked now, which may be none. Opening another vacancy sets the ticks again from that vacancy's prediction. The outcome stored with the reasons is accepted when at least one reason was predicted and the ticks are exactly the predicted ones, adjusted when at least one was predicted and the ticks differ, and own when none was predicted. |
| Shortlist | "Apply →" (opens the Application page), "Not for me N" (asks one reason: "Not interested", "I don't qualify" or "Closed or outdated", stored as the codes `not_interested`, `not_qualified` and `closed`; or "Already applied", which is no reason but the move to Applied; a reason of any other text is refused, and an earlier free-text reason is shown as it was written, while the earlier "Vacancy is closed" and "Vacancy is stale" now read "Closed or outdated" and "Not suitable" stays shown as "Not suitable"). With `dismiss_reasons_v1`: "Apply →" first, then the same line, the same checkboxes with "Closed or outdated" before "Can't find the listing", the same ticks and whys, and the one button "Not for me". N presses "Not for me". "I've applied" stays the way to Applied. "Open employer site ↗" is on the Application page, where "Continue & fill form" and "Fill the form" do not move the vacancy, which moves to Applied only by a Submit the extension reports pressed or by "I've applied" (see `application.md`). |
| Applied | "Applied <date>", Undo (back to Shortlist); while the move was made by a fill press of an earlier version and no Submit press has been reported, also "Apply →" (opens the Application page) |
| Dismissed | "Dismissed — <reason>", "Restore to Inbox" (the reason is cleared) |

"Block company" is a link in the company block of the vacancy page, in every stage that has a company. The page has no Delete role.

**Undo of "Not for me"** in Shortlist. On the vacancy page the message "Not for me · <company>" with "Undo" shows for 5 seconds at the bottom centre (on a phone, the swipe's message, see `phone.md`); the message also goes when the user switches to another list or, on a computer, opens another page, and none shows if the decision is saved only after that. On the Application page the dismissed vacancy offers "Undo" in place, and still does after "←" back to the vacancy page. Undo puts the vacancy back in Shortlist, also with the Unread filter on. It changes the decision only in the profile it was made in: the page no longer offers it while another profile is active.

**Open employer site** opens the employer's page when the search found one, else the apply address, or the original address when there is none, in a window beside the current one; only http(s) addresses without credentials are opened. It shows where it leads: "via employer site", "search for employer site" or "searching…" (see `application.md`). It moves nothing and asks nothing. Messages:

- no address: "No valid employer or original listing URL is available. The role does not move.";
- window blocked: "The application page was blocked. Allow popups and try again."

**The application is a separate fact.** Moving a vacancy to Applied records that the user applied, on which date and from which profile. Undo in Applied moves the vacancy back to Shortlist and keeps this fact, except when the move to Applied came from a fill press on the Application page in an earlier version (no new ones are made) and no Submit was reported since: then Undo erases that one application, so "Applied <date> from <profile>" goes from every profile and the daily retention sees the vacancy without an application again; an earlier application of the same vacancy stays. Every profile shows "Applied <date> from <profile>" on the row and on the vacancy page.

**Rules the server keeps:**

- moving to the same stage does nothing;
- a reason is accepted only for Dismissed and only from Shortlist; otherwise "the role is no longer awaiting an application decision; reload and try again";
- with `dismiss_reasons_v1`, a dismiss may carry `reasons`, a list of current reason codes for the stage: `title`, `seniority`, `skills`, `other_details`, `terms`, `company` and `not_found` from Inbox and Shortlist, and `closed` from Shortlist only (`requirements`, the reason Skills and Other details replace, is a legacy code);
- `outcome` is `accepted`, `adjusted` or `own` (their meaning is in the Inbox row text above; the web client sets it), and is accepted only with a `reasons` list, which may be empty;
- an unknown code, a legacy code in `reasons`, `closed` from Inbox, `reasons` or an `outcome` on a move that is not a dismiss, an outcome other than the three, and an outcome without a `reasons` list are each refused with a sentence and nothing is stored;
- the single `reason` field keeps working as above for the menu without `dismiss_reasons_v1`: `not_interested`, `not_qualified` and `closed`, from Shortlist only;
- a dismiss shows "Dismissed — " followed by the labels of its `reasons` in the registry's order, joined by ", ", for example "Dismissed — Title, Terms", both on the vacancy page and in the "Your history" lines of the company block; "Dismissed" alone when the list is empty or was not sent; a row that has only the single `reason` shows it as before; an earlier dismissal carrying `requirements` shows "Requirements" in its place in that order;
- Applied is reached only from Shortlist;
- Dismissed goes back to Inbox ("Restore to Inbox") or to Shortlist (Undo of "Not for me"), and the reason is cleared;
- a decision on a vacancy whose stage changed in the meantime is refused with "job N changed while this outcome was being saved; reload and try again";
- every dismiss stores the names of the signals that fired for the vacancy at that moment (see "Marks" on the vacancy page), including a fast "Dismiss" and the phone's swipe, and `[]` when none fired; a dismiss of a vacancy that cannot be scored is still saved, with no signals stored;
- "Not for me" stores the ticked codes, `[]` when none are ticked, and its outcome; a fast "Dismiss" and the swipe store no `reasons` and no `outcome`, so they stay distinguishable from "Not for me" with no ticks;
- nothing stored earlier is altered: the single `reason` column stays and is read when `reasons` is absent.

**Entering Shortlist** starts, in the background, the Shortlist check when the account allows paid bulk work (otherwise the check waits until the vacancy is opened; see `assessment.md`), the search for the employer's site and the preparation of the application (see `application.md`).

**Delete** removes a vacancy for good (administrators only; refused while another account has applied to it; see `collection.md` for how collection keeps it away).

- It is not offered in Inbox: "Dismiss roles in Inbox; permanent Delete is available outside Inbox".
- It is refused while a collection run is in progress ("Collection is running; try again when it ends.") or while a model call for this vacancy is running ("A model is working on this role; try again when it ends.").
- The dialog heading is "Delete &lt;title&gt;?" followed by the company name, then "This permanently deletes this role… Automatic collection will not restore it." and "Keep role" / "Permanently delete".
- It removes the vacancy's decisions, drafts and pending work.

## Keyboard

- J or ↓ and K or ↑ select the next and previous vacancy, wrapping around.
- `/` focuses search. Escape closes the filters and leaves the field.
- Y selects and N dismisses in Inbox; A applies in Shortlist. All three keys work by physical key position, so they also work on a non-Latin keyboard layout.
- Keys do nothing while a profile, Settings or a dialog is open, while a modifier is held, during IME input, or while a text field has focus.
- With `dismiss_reasons_v1`: Digit1–Digit6 toggle Title, Seniority, Skills, Other details, Terms and Company; Digit7 toggles "Can't find the listing" in Inbox and "Closed or outdated" in Shortlist; Digit8 toggles "Can't find the listing" in Shortlist; Enter presses "Not for me"; Escape clears the ticks, and when nothing is ticked it goes on to the message bar. A screen reader names the group "What didn't fit?", reads the count of Skills and Other details as "2 of 7 match" and announces a predicted reason's why as "Sifty suggests: <why>".
- Each reason is a line of its own: the box, the label, the why in grey after the label, and the reason's key at the end of the line. Two lines never run into one. The why is the server's sentence as given. The one "Not for me" button is as wide as "Select", under the panel.

## The vacancy page

Two columns, one when the window is narrow. The Fit assessment in the columns is described in `assessment.md`.

**Left column, from top to bottom:**

1. The company, the title, and a line with "Original listing ↗" ("Listing expired", "No longer on the site" in bright red, and "Applied <date> from <profile>" when they apply). The sources are not named on the page. For a vacancy no longer on the site the rest of the overview is paler and Select is disabled, its note shown on hover.
2. "You match" beside "Check yourself", then Skills.
3. The Shortlist check, when a check exists.
4. "Other details", unfolded, with "N of M answered".
5. Warnings, while the feature `vacancy_warnings` is on for the account, above the description and only when the model that reads the company found one in the text: each is a label, "Possible scam", "Asks for a fee" or "Complaints mentioned", with the words of the text that show it in quotes, at most 3, in the order found. They are signs for the user to check, not a verdict, and they change neither Fit nor the lists.
6. "Listing text", with its state in words: "Full text", "Listing summary only", "Blocked by site", "Not fetched" or "Text removed after 60 days unseen; it returns if the source shows the role again". It shows its first part and "Show full text ↓". The sanitised text is shown with its headings; without text: "A full description has not been retrieved…".

**Right column**, which stays in view while the left one scrolls: the Fit number with its word, the rows Money, Location, Work mode, Contract and Published ("<d Mon[ yyyy]> · <N days> ago", the year only when it is not the current one; "Source date" with "(unverified)" when the date is the source's own; the age is orange when the vacancy is older than two weeks and red when older than a month), the stage's two actions as buttons, then the company block.

**Marks**, with `dismiss_reasons_v1` on, in Inbox and Shortlist only: the dismiss action carries one entry `{code, label, tip, marked, why, count}` for each current reason offered in the vacancy's stage, in the registry's order. `count` is the text in parentheses after Skills and Other details ("2 of 7 match"), absent for the other reasons and when there is nothing to count.

- A reason is marked when one of its signals fired. The signals come from the Fit assessment's failed tiles and criteria, each with a name, a why and a utility (the criterion's share of the weights), plus `company_seen_before` from the profile's decision history.
- Title is marked with "Far from your target roles.", never the vacancy's title in quotes. Terms shows the why of its highest-utility failing signal (Money, Location, Work mode, Contract, Time zone, Hours or Work authorization). Skills is marked by a failing requirements score (below 50) or a failing Languages tile and shows the why of the higher-utility one: for Languages its tile line, for the requirements score "Your skills match few of those asked." A why holds no count; the count is the reason's own. Seniority is marked from the Experience tile and shows its line.
- Company is marked when this profile dismissed the same company with the reason Company at least twice before, with the why "You've passed on N roles from <company> before."; another profile's or another account's dismissals do not count.
- Other details is never marked and has no why. Its tip is "Something under Other details on the vacancy page doesn't fit you."

**The Application page** opens from "Apply →" in Shortlist and starts with "← <title> · <company>", which returns to the overview. The page has no tabs (see `application.md`).

**The company block**, at the bottom of the right column, shows what the profile has with the same company (the company is matched the way a blacklisted company matches it, and a vacancy with no company has no block):

- the company name, and "Block company" as a link;
- "Also open here": the company's other roles in Inbox or Shortlist of this profile that are not expired and still listed, best Fit first, at most 5, each with its title, its Fit number ("Not scored" when it has none), its stage and its location as the list shows it; the role being viewed is never among them;
- "Your history": the company's other roles this profile dismissed or applied to, newest decision first, at most 5, each with its title, "Dismissed — <reasons>" (as above, for example "Dismissed — Title, Terms"; "Dismissed" when the list is empty or absent; an old row shows its single reason as before) or "Applied", and the date of the decision.

A list with no roles is not shown. Roles the blacklist hides do not appear in either list.

Opening a vacancy never makes a network request.

## Not carried over

- Search in the browser over all vacancy texts sent with the list.
- Global search expressions and their unreachable editor, with the collection fallback that used them.
- Four separate ways to hide a vacancy: global stop words, blocked companies hidden only in Inbox, profile except-words kept apart from the rest, and triage rules that were never finished. The one blacklist replaces them.
- Dismissed without search and filters, and the Archive counter that ignored Dismissed.
- The second Fit and the second Assess button on the page, raw JSON dumps, file paths, and the "AI analysis" note.
- The "Candidate facts and corrections" form on the page; Confirmed by you holds these facts (see `profiles.md`).
- The internal text state ("available cleaned html") shown on the page.
- The "By section" and "Original" switch of the listing text.
- The automatic refetch of a vacancy when it is opened.
- The text "Applications are permanently deleted 30 days after…", which was never true.
- Erasing the application date when Applied is undone, except for an application made by a fill press of an earlier version and not confirmed by a reported Submit.
- The Web3 mark and the Web3 / blockchain filter.
- The "AI assessment" filter.
- The full history of stage changes, which the interface never showed.
