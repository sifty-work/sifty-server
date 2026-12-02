# Sifty on a phone

What the user gets: on a phone the same Sifty as on a computer, laid out for one hand: four tabs at the bottom, one screen at a time, decisions by a swipe, and an icon on the home screen. Everything this document does not name works as `inbox.md`, `profiles.md`, `application.md` and `settings-and-data.md` describe.

## When the phone layout applies

- Below 768 px of window width, and when the main pointer is a touch screen and the window is under 500 px high (a phone turned on its side). A computer, a tablet and a touch laptop in a low window keep the computer's layout.
- Turning the phone keeps the list, the open vacancy, the session's decisions and Undo.
- Sifty can be added to the home screen: its icon opens it without the browser's address bar. The bottom tabs stay above the phone's home bar. Nothing works without a connection: Sifty keeps no copy on the phone.

## Frame

- **Top bar.** At the left the wordmark "SIFTY"; while background work runs, its status in place of the wordmark; on a page inside Settings "‹ Settings", on a page opened from Profile "‹ Profile". At the right the Settings gear (a cog), lit while any Settings page is open; on a vacancy, before the gear, its position in the current list, "2 of 171".
- **The position** counts the undecided vacancies of the list as it is filtered, searched and sorted, and changes after each decision. Tapping it does nothing.
- **Tabs** at the bottom of every screen: "Inbox", "Shortlist", "Archive", "Profile", with the counts of Inbox and Shortlist small at the top right of their icons. A list tab opens its list; tapping the active tab on a vacancy returns to its list, and on the list scrolls it to the top. "Profile" opens the Profile sheet over the screen. While Settings is open no tab is lit, and any tab leaves Settings. The tabs hide only while the keyboard is open.
- **Back.** No back buttons on the lists and on a vacancy: the tabs lead back. The phone's back gesture goes from a vacancy to its list, from a page inside Settings to Settings, from Settings to where the user came from, and from a page opened from Profile back to the screen under the sheet.
- **Toasts** stand above the tabs; while a sheet is open, at the top under the top bar across the width, so they cover no row of the sheet.
- **Text fields** are 16 px, so the phone's browser does not zoom the page when one is focused.

## Status of background work

- While collection runs or a job works, the wordmark gives way to a dot and two lines (fading in 200 ms), in the words the computer already uses: "Collecting…" / "5 of 14 sources" during a collection (`collection.md`), and for a job its label as the computer's Background work names it, with its progress when it has one; the dot pulses green. With several, the one that started first. When nothing runs, the wordmark is back.
- An administrator also sees "Paused" / "Collection and analysis wait until you turn Sifty on" (grey dot, no pulse) while Sifty is paused, and the problems the computer's status bar shows, in its words, with "Open Settings to fix" under them (the dot in the colour of a failure, no pulse). A member sees the status of collection only.
- With reduced motion the dot does not pulse.
- For an administrator, tapping the status opens the **work sheet** from the bottom: one line per running or waiting job, in the words of the computer's Background work, the switch "Pause all background work" (the same pause as the computer's "Sifty" switch), and the last collection ("28 Nov 06:24 · 3,512 seen · 41 new"). Dragging it down or tapping outside closes it. For a member the status opens nothing.
- The phone has no status bar along the bottom.

## Lists (Inbox, Shortlist, Archive)

- A dark list over the whole width. At the top the search field "Search company, role, tech" and "Filters". Inbox and Shortlist have three toggles under them: "Unread", "Best fit" (the sort by Fit; off is the newest first) and "Remote" (the same setting as Remote in Filters, shown in both places). Archive has instead "Applied" and "Dismissed" as a segmented switch, and keeps the computer's order by the date of the decision.
- A row: the company small, the title (bold while unread), the place and work mode small, and the Fit number at the right in the colour of its band, on the phone only (85 and more blue, 75–84 teal, 55–74 amber, 30–54 orange, under 30 red; the computer keeps its grey number, blue when strong). A vacancy no longer on the site shows its mark in the row as on the computer.
- "Filters" opens a sheet from the bottom with the computer's filters; "Done" applies them and closes it.
- Tapping a row opens that vacancy at its place in the current list. The list does not open a vacancy by itself.

## Vacancy

- One page that scrolls, holding what the computer's page holds (`inbox.md`, `assessment.md`) in this order: the company, the title, the date and place, then the Fit number large with its label ("Partial fit"), the four facts in two columns (Money, Location, Work mode, Contract), "You match" and "Check yourself" as on the computer (Check yourself has no answers there either), the skills, the other requirements with "I have it" and "I don't" (each a tap target at least 40 by 40 px), the Shortlist check when one exists, the company block ("Block company", "Also open here", "Your history"), and the listing text at the very bottom with "Original listing ↗".
- Two square buttons at the bottom right, ↑ and ↓, open the previous and the next undecided vacancy of the current list without deciding; ↑ is off on the first, ↓ on the last (the computer's keys go round from the last to the first). At the end of what is loaded, ↓ loads more first. The page keeps enough room at the bottom that they never cover its last line.
- A screen reader reads the Fit as one phrase ("62, partial fit") and offers the swipes and the arrows as named actions on the vacancy ("Dismiss", "Select", "Not for me", "Restore to Inbox", "Previous", "Next").

### Swipe to decide

| Where | Swipe left | Swipe right |
|---|---|---|
| Inbox | Dismiss | Select (to Shortlist) |
| Shortlist | "Not for me", without a reason | nothing |
| Archive › Dismissed | nothing | "Restore to Inbox" |
| Archive › Applied | nothing | nothing |

- A swipe starts only when the finger moves mostly sideways (under about 30° from the horizontal) and started at least 20 px from the screen's edge; otherwise it is a scroll, or the phone's own back gesture.
- While dragging, the page follows the finger without tilt or shadow. The uncovered side is light grey and shows the decision centred on it: "✕ Dismiss" or "✕ Not for me" with the ✕ in red, "✓ Select" or "✓ Restore" with the ✓ in green, the words in black, fading in until a third of the screen's width.
- Released past a third of the width, or flicked in that direction at 0.5 px/ms or faster, the decision is made: the page leaves the screen in 180 ms, then the next undecided vacancy below it is drawn (the one above when it was the last). Released before, the page springs back in 200 ms and nothing happens. With reduced motion nothing slides: the decision is made and the next vacancy appears at once.
- After a decision a dark toast above the tabs says "Dismissed · <company>", "Selected · <company>", "Not for me · <company>" or "Restored · <company>" with "Undo", for 5 seconds or until the next decision replaces it. Undo reverts that decision and brings its vacancy back on screen; the toast offers Undo for the last decision only.
- As on the computer, a vacancy decided in this session stays in the Inbox list, marked, until the list is loaded again. Opened from the list, it shows the computer's line "Moved to Shortlist" or "Dismissed" with its Undo; a swipe does nothing on it, and the position and the arrows pass it by.
- After the last vacancy of the list: "That’s all for now" with the time of the next collection; the list's tab stays lit.
- **Hint.** On a phone's first vacancies the page shows small grey words at its bottom: "‹ Dismiss" at the left and "Select ›" at the right. Each disappears for good after the first completed swipe that way (Undo does not bring it back); when both are gone, the hint does not show again in this browser.
- On a Shortlist vacancy a black "Apply" button sits at the bottom of the page above the arrows; it opens the vacancy's application as on the computer, at the phone's width, without the extension's hint and Auto-fill, which a phone's browser cannot use.

## Profile sheet

- "Profile" opens a sheet from the bottom over the screen, which dims. Dragging it down, tapping outside or tapping "Profile" again closes it.
- From the top: the photo or initials, the display name and the active profile's headline; the caption "Search profile" with one row per profile (its name; the active one with "✓" and a light fill): tapping a row makes it the active profile, closes the sheet and reloads the lists; a gear at the right of a row opens that profile's page; "+ New profile"; the caption "Shared by all profiles" with "Files" (at the right the number of CVs, "1 CV") and "Facts and answers" (at the right the facts and answers, "28 · 3").
- The profile's page, Files and Facts and answers open as full pages with "‹ Profile" at the top left, holding the computer's forms at the phone's width, without its "Close" and its Files / Profile / Facts switch; the legal name is changed in the name's editor. The profile's page names its profile at its top, above the goals, "Search profile: <name>", with "· active" for the active one, and its goals say "Tap a row to change it". In Files, "Analyze again" stands in line with the row's other buttons. Renaming and deleting a search profile stay on the computer.
- No counts beside the profiles' names; no Settings and no Sign out in the sheet.

## Settings

- One flat list, without group captions: "Sources" (at the right the number of sites), "Exclusions" (the number of entries), "Models", "API keys" (the number of keys set), "Vacancy page". Then, after a gap, "Change password" when the account has a password (the computer's dialog), "Connect <provider>" or "Disconnect <provider>" for each sign-in provider as in the computer's account menu, the account's login, not tappable, and "Sign out" in red, which asks "Sign out of Sifty?" with "Sign out" and "Cancel". The bar has no account menu.
- A member sees "Exclusions" and the account's rows only, as on the computer.
- **Sources:** each source with its on/off switch; adding and changing sources, the collection's interval and its age limit stay on the computer.
- **Models:** which model does what: "Reading", "Shortlist check", "Preparation", "Rewriting" and "Facts", each with a menu of models. A provider without its key shows in the menu as unavailable with "Add key", which opens API keys.
- **API keys:** every key in one place, the model providers' and the web search's: per provider its state ("Works", "Not checked" or "Invalid"), "Check" and "Replace". The computer keeps its keys under Models and Web search.
- **Exclusions** and **Vacancy page** are the computer's pages at the phone's width.
- Monitor (Background work, Logs), Web search (the choice of the search provider), the limits (paid bulk work, precise reading, the daily limit), the settings file and Administration (Requests, Accounts) are on the computer only.

## Not on the phone in this version

The full application on a phone (Apply opens the computer's application at the phone's width), answers to Check yourself, a reason for "Not for me" by a swipe, adding and editing sources, Monitor and Logs, Web search, the limits, the settings file, Administration, working without a connection.
