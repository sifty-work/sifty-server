# Changelog

Notable changes of Sifty, newest first. Versions follow `MAJOR.MINOR.PATCH`. From 0.44.2 on, the notes of each release are on its GitHub release, made from its tag; this file keeps the earlier ones.

## 0.44.1

No notable changes

## 0.44.0

- New: The signed-out page opens on the sign-in form; "Sign up" shows the two plans, your own AI key at €4.99 a month, whose "Create account" opens later, and All inclusive at €10 a week with its waitlist; a session that ends while the page is open returns to the sign-in form.
- Web client 0.61.1.

## 0.43.6

No notable changes

## 0.43.5

No notable changes

## 0.43.4

- The Shortlist check marks a requirement as met only when the user's data directly states the whole requirement; a related skill, a similar domain or a job title no longer counts, so fewer requirements show a check and more stay open for I have it or I don't. A check that decides nothing is no longer asked a second time. Stored checks run again once.

## 0.43.3

- Duties listed under a second requirements heading (for example "Requirements" after "Qualifications") that open with "Maintain", "Own", "Coordinate", "Partner with", "Serve as", "Work with" and similar verbs no longer show as Required, when duties fill most of that section.

## 0.43.2

- Web client 0.60.2.
- On the phone, toasts no longer cover an open sheet, text fields no longer make the browser zoom in, long links wrap, the swipe back to Inbox says "Restore", and a search profile's page names its profile at the top.
- A requirement that ends in "is an asset", "is valuable" or "is (highly) desired", or a list item that starts with "We would value", is Nice to have; in a longer line only that sentence moves, and the rest stays Required ("Fluency in English. French is an asset."). A language named in such a sentence is preferred, and the other languages of the line stay required.
- New skills in the skills vocabulary: InfiniBand, RoCE, Dynatrace (an observability tool), Power Apps, Power Automate, WebLogic, Appium (a test framework), BrowserStack and Apex (only beside other skills or technology words; Apex Clearing is not Apex); HTML5 and CSS3 read as HTML and CSS.
- Pay lines ("Salary: $…", "Compensation: …", pay and equity grades, the hiring range and where you land in it), "Flexible time off" and the closing duty disclaimer are no longer shown as requirements.
- More section headings are known: "Company Description", "Core Values" and "Where You Belong" end a requirements section, so company text under them is no longer shown as requirements; "Essential Functions" and "The impact you'll create" are duties; "Professional Skills" opens requirements; "Useful experience" and "You ideally have" open Nice to have.

## 0.43.1

- Web client 0.60.1.
- When the browser extension cannot fill a page, Sifty shows the reason Chrome gave; when the extension folder was updated without pressing ⟳ on the extensions page, Sifty asks to reload the extension; Settings › Browser extension shows the extension's version and state.

## 0.43.0

- Web client 0.60.0.
- The sign-in page opens on the waitlist; "Have an invitation? Sign in" shows the sign-in form.
- The field of vacancy cards behind the sign-in page stays filled as it drifts, without a gap or a pause.
- Fit reads "PM" as a role word in every title part ("Technical PM, ML Engineer" now matches a "PM" target role), and the role suggestions in Profile › Search offer PM titles the same way.
- New: on the sign-in page of the site, "Join the waitlist" takes an e-mail address for the paid plan without making an account; administrators see and delete the addresses in Settings › Administration › Waitlist.
- Requirement lines that name certifications (PMP, CISSP, CISM, Security+, CEH, ITIL), Adobe tools (Photoshop, Illustrator, InDesign, After Effects, Premiere Pro, shown as Adobe Creative Suite), Canva, Cinema 4D, accounting tools (QuickBooks, Xero), CAD tools (AutoCAD, SolidWorks, Revit, LabVIEW), marketing tools (Braze, Webflow, Zapier, GA4 as Google Analytics, SharePoint), SOX, ISO 9001, Unreal Engine, AI and machine-learning skills (Prompt engineering, Computer vision, NLP, Reinforcement learning, Hugging Face, CUDA, Keras, SageMaker, Vertex AI), Design systems, observability and delivery tools (CloudWatch, New Relic, PagerDuty, LaunchDarkly, CircleCI, Bitbucket, Puppet), product analytics (Mixpanel, Amplitude), data tools (Hadoop, Cassandra, Power Query, Alteryx, KNIME), Flutter, Perl or Daml now show these skills and count them in Fit.
- A sub-heading between two lists ("Security Clearance", "Physical Demands", "Company Description") is no longer shown as a Required requirement, and lines under plus headings such as "Highly Desirable", "Good-to-Have Qualifications", "Desired" or "Advantages" are shown as Nice to have.
- A title that names several roles ("SWE, Tech Lead, ML Engineer, Product Manager") now matches a one-word target role in any of its roles, not only in the first one.
- A requirements section that lists the role's duties ("Design and build …", "Lead …", "Support …") no longer shows those duties under Required; requirement lines and a capability among them stay.

## 0.42.0

- Pressing "Continue & fill form" or "Fill the form" on the Application page moves the vacancy to Applied at once; "I haven't applied yet" takes such a mark back and erases its application date, unless a Submit was reported.
- A form read from an applicant tracking system more than a day ago is read again when its Application page is opened; the answers already given stay, a question that was added gets a draft, and a failed check says why and keeps the stored form.

## 0.41.0

- A data-protection notice to applicants ("your personal data will be stored by a provider located in …") no longer gives the vacancy a place.

## 0.40.0

- When asked to revise an answer, Sifty carries out an instruction about the text instead of asking a question back.
- A fact the profile holds roughly, such as "20+ years", is used as written.
- Facts about the user written in Russian in the first person ("Я", "Мой", "Мне", "У меня") are kept in the revised answer.
- A reply to Sifty's question is sent together with the request it answers.
- Other requirements no longer lists the benefits after a "Compensation & Perks" heading, a data-protection notice to applicants, a job board's anti-spam note or a notice about how hiring decisions are made.

## 0.39.0

- The answers under a requirement are in black; only their ✓ and ✕ are in colour.
- While an answer is revised, the user's message shows above Sifty's line, Sifty's question fades in, and the typed text stays in the box when the call fails.

## 0.38.0

- On a phone Sifty opens in its own layout: tabs at the bottom, swipes between vacancies, Settings as a list and Profile in a sheet.
- On a phone, Profile opens a sheet: switch the search profile, open its page, create a new one, or open Files and Facts and answers.
- On a phone, Settings is one list that ends with your account: Change password, your sign-in providers and Sign out.
- A requirement answered from your data shows the quote above "✓ I have it" and "✕ I don’t", which are now green and red, the one that agrees with the answer brighter.

## 0.37.0

- On a phone, Undo after a "Not for me" swipe puts the vacancy back in Shortlist.

## 0.36.0

- The sign-in page fits a phone's width with 16 px at each side, and its spacing and the darkening behind the form follow the design.
- A vacancy no longer on the site is marked in the list in the olive the logo starts with, and on its page in bright red; Show delisted stands level with the Published choices.

## 0.35.0

- A vacancy its source no longer lists shows its publication line in dark red with "No longer on the site", a paler overview and a disabled Select, and Inbox and Shortlist hide it unless the switch "Show delisted" is on; Archive's Applied and Dismissed switch stands in the list's toolbar.
- The sign-in page shows the form over a slowly drifting field of invented vacancy cards, with the provider buttons above it.
- A vacancy its job board no longer lists is left out of Inbox and Shortlist and their counts, and cannot be selected from Inbox; the hidden vacancies come back to view with the web release that has the switch, and until then the pinned client lists none of them.
- The vacancy page no longer shows the pay converted to the user's currency beside the vacancy's own sum, and the band tile's `converted` field is gone from the API; Fit still compares the converted sum.
- A vacancy that its job board stopped listing for two collection runs in a row is marked as no longer listed in the list and in the vacancy; the web client shows the mark in a later release.
- Lists and counts open faster while your profile and the collected vacancies are unchanged.
- After Shortlist, Dismiss or another decision, the next vacancy opens at once while the decision is saved; a failed save shows its message and returns to the vacancy.
- The site sends its data compressed, so lists and vacancies arrive faster over a slow connection.
- Going from one vacancy to another no longer flashes "No roles": the previous vacancy stays, dimmed, until the next one is shown.
- A site that refuses one page (a vacancy, an application form, a page you link, an employer page found by the search) no longer stops its whole source for a day: only that page is "Blocked by site", and a vacancy is asked again after 7 days; a refused list, feed or board, or a bot check, still pauses the site for 24 hours.
- While a target role is typed in the profile, the titles of collected roles are offered with their counts.
- A one-word target role matches a title by its head word: "Product Designer" no longer matches the target "Product" alone, and "Senior Engineer" no longer matches "Senior".
- A form question about "eligibility to work" is drafted from your work authorizations, like "eligible to work".

## 0.34.0

- "Eligibility to work in <country>" in a vacancy text now restricts its place, like "eligible to work in".
- The number of waiting access requests is on the Settings button, which opens them; the menu under the login no longer has an Accounts item.
- Each row of Settings › Administration › Accounts names its "Mac Mini model" switch.

## 0.33.0

- Continue with Google or GitHub on the sign-in form and Request access, and Connect or Disconnect them from the menu under the login.

## 0.32.0

- Requests for access and the administrator's pages: Request access under the sign-in form, Settings › Administration with Requests and Accounts, the count of waiting requests on the menu under the login, setting a new password after a temporary one, and Change password in that menu.

## 0.31.0

- Each account has its own application forms, answers and their versions, read marks and background drafting; another account's vacancy page, lists and extension never show them.
- Submit application no longer ticks an optional consent box that comes right after a required field: a single checkbox is required only when its own text, its question heading or its own attribute says so.
- After Submit application attaches your CV and ticks the required consent box, the panel lists them as filled and the page marks them "Sifty" instead of asking you to do it.

## 0.30.2

No notable changes

## 0.30.1

No notable changes

## 0.30.0

- Auto-fill and Submit application now choose every answer in a search field that allows several values, such as a list of spoken languages, and read such a field as filled once its values are shown.
- On the Application page, step 3 shows "Not yet ▾" with a menu ("The posting is closed", "I changed my mind", "I applied outside Sifty") instead of an "Applied" button, and a vacancy moves to Applied by itself when the extension reports your Submit pressed.

## 0.29.0

- The browser extension works with https://www.sifty.work through the browser's own sign-in, and carries the Chrome Web Store id.
- The browser extension's panel, field marks and options page take the Sifty look.

## 0.28.0

- The login in the header is now a menu with "Sign out", and the profile switcher shows a target icon, so a search profile and the account no longer look alike.

## 0.27.0

- Sifty now opens with a sign-in form (login and password) until the browser holds a session; before the first sign-in make an account with `sifty account add <login>` on the machine that holds the data (the password twice, at least 12 characters; the form names the command while no account exists). The header shows your login beside Settings with a "Sign out" button, and when the server cannot be reached every place now says "Sifty is not reachable right now. Try again in a minute."

## 0.26.0

- A list of skills whose names are also ordinary words, such as "Spark or Flink" or "Excel, SAS", is now read as skills, while two-letter names like "TS" in "Active TS/SAP clearance" are still not.
- A list item such as "Bonus:" or "Preferred:" now opens the Nice to have part of a vacancy, and "Required:" beside it opens Required, so the items after each get the right level. Vacancies are read again by code once.
- A vacancy's requirement list now stops at the closing text of its section (pay range, benefits, equal opportunity, how to apply), so those paragraphs no longer show up as requirements; vacancies are read again once.
- German nice-to-have wording makes a requirement line nice to have like the English markers: a line that opens with "idealerweise" or "von vorteil", or ends with "von Vorteil", "wünschenswert" or "willkommen", or says "kein Muss" or "keine Voraussetzung" ("Zertifikate wie PMP sind ein Plus, aber kein Muss"); a marker inside a line leaves it required, as in English. HL7, Selenium, NGINX, VMware and Intune are recognised as skills, and Selenium counts as close to the other test frameworks. Vacancies are read again by code once.
- The page's "N to confirm", the disabled "Submit application" and the extension's own stop now agree on which answers wait for a confirmation: a card is a long-text question or an answer longer than 12 words now, and a shortened drafted answer becomes a row that waits for Confirm.
- The extension has an icon, in the toolbar and on its card, and a shorter description; each release also writes `sifty-extension-<version>.zip` for the Chrome Web Store, and a `store` folder with its listing texts, the publishing steps, the icon, the screenshots and the promo tile, and the extension's privacy page is in `docs/extension-privacy.md`.

## 0.25.0

- The extension's options hold a list of Sifty addresses on this computer, one per line: a Sifty page on any listed address can fill and submit through the extension and gets its answers, the CV and the outcome from that address, and a page on an unlisted local address says the extension is set to another address and what to add.
- "Submit application" on the Application page: when the extension can fill the form, it fills that one vacancy's form, attaches the CV marked in Profile › Files, ticks the required boxes Sifty recognises as consent and presses the form's submit control once, only when every required field has a value and no assumption waits for you; Auto-fill and the extension's button still only fill, and a form already pressed needs a second, confirmed press.
- A required line that names an extra as "a plus" inside it is cut: "Strong Go; exposure to Rust a plus" is the required "Strong Go" and the nice-to-have "exposure to Rust a plus", "Bachelor's degree (MBA a plus)" keeps the degree required and makes the MBA nice to have, and "is a plus, not mandatory" is nice to have (any line saying "not mandatory" or "not a must" is now nice to have, like "not required"); such extras no longer count among the required requirements or toward the limit they set on Fit. Vacancies are read again by code once.
- Pay just below your minimum reads as close: within 10% the Money fact shows ≈ and "close to your minimum (−6%)", further below it says by how much ("50% below your minimum of EUR 90,000 a year"); Fit itself is unchanged.
- In Profile › Files one PDF can be marked as your CV.
- The extension opens the form page of Ashby, Lever and Workable postings in the same window, waits for the form to appear, brings the vacancy's prepared answers to a form page, and picks the matching suggestion in search fields such as Ashby's location.
- An employer search now stops after 30 seconds, or 120 seconds when you asked for it, and then offers "search for employer site" instead of staying "searching…".
- A field of My data the drafting model names is used only when the question names it ("employer", "job title", "email" and the like), so a slip no longer puts your employer into "Education history" or a motivation question; such a question is left for you.
- A tool you lack counts as close when you hold another of its kind: a vacancy asking for MySQL is ≈ (half met) for a user with PostgreSQL, GCP for a user with AWS, also when you marked the asked one as not had; 17 families of tools (clouds, databases, warehouses, frameworks, message brokers, infrastructure as code, CI/CD, observability, AI coding tools, LLM APIs, vector stores, BI, test frameworks, orchestrators, CRM, blockchains), and none of programming languages.
- A closed posting's Application page says it can't be applied to, offers Remove from Shortlist and Open employer site, and no longer offers Continue or Apply directly.
- The Shortlist checks of vacancies in Shortlist that are missing or out of date now run in the background after Fit is recomputed (after an analysis, a change of goals, My data or evidence documents, and at start), once Fit has been quiet for at least two minutes (checked every five minutes) so a run of edits costs one round of checks, so they are ready when a vacancy is opened; this costs the model calls at once instead of at the next opening, within the daily limit, and a failed check still waits for Retry.
- Failing required requirements no longer set Fit to exactly 40: like a place outside your work authorizations, Fit is 15 + 25 × how well everything matches, the requirements included, so hundreds of vacancies no longer share the number 40; and neither this rule nor the one for a place outside your work authorizations raises a vacancy any more: one whose other criteria average below 15 keeps that number instead of 15–19.
- The Application page's first step applies in one press: its button fills the form with the extension, opens the employer's form or opens the mail (or copies the e-mail when it is too long for a mail link), then step 3 is current; step 2 shows only after a failed fill, with the reason.
- A vacancy outside your work authorizations (remote only in other countries, or onsite where you may not work and would not move) no longer sits at 15 or at exactly 40: Fit is 15 + 25 × how well the rest matches, so 40 when everything else matches and lower as skills, pay or role fall short, whatever the source of the place; it is no longer placed last in Best fit, and it drops to 15 only when another must breaks too, such as a missing required language.
- A company name loses a trailing address or accelerator tag ("Hedge (YC)", "ParadeDB (YC S23, https://paradedb.com)", "Snout https://snout.com/" are "Hedge", "ParadeDB", "Snout"), so a company exclusion matches the name from every month; other parentheses such as "Acme (Europe)" stay, and vacancies already stored are renamed at the next collection that lists them.

## 0.24.0

- Collection reads a vacancy on jobs.gem.com through Gem's public job post instead of its script page, so it has its full description, and the place the post names ("Córdoba, Argentina") replaces the listed one; a post Gem does not hold leaves the vacancy without text.
- A vacancy page that a script fills (Zipline) no longer keeps its empty markup as the text: the description is read from the Greenhouse board that Greenhouse's embed address names for the job, and vacancies already stored with a text of no words are read again at the next collection.
- A description that arrived with its HTML escaped, with tags left without their "<", or with "•" items in one paragraph is read as blocks and lines, so its requirement section shows and no markup stays in its lines; vacancies already collected are read the same way and analysed again, and their pages show as headings the section titles recognised today.
- Settings › Monitor › Background work shows the last collection as its time, the postings seen and the vacancies stored as new ("28 Nov 06:24 · 3,512 seen · 41 new").
- The status of the last collection run also gives how many postings its sources listed (`seen`) and how many vacancies it stored as new (`newCount`).
- A vacancy whose own page cannot be read (for example a Cloudflare challenge) but whose address carries a Greenhouse `gh_jid` takes its description and place from that job on the Greenhouse board named by the host, and its employer page is found there too.
- Collection takes a Getro vacancy page's own description, places and work mode instead of the board's shell, matches a vacancy page's JSON-LD item by its title ignoring punctuation and entities ("Designer, Growth" is "Designer Growth"), and treats "N/A", "LOCATION" or "TBD" as no place so the vacancy page's place fills it.
- 32 more skills are recognised in requirement lines, so a vacancy that asks for them is compared with My data: Pulumi, Slurm, vLLM, FSDP, Megatron-LM, SGLang, SwiftUI, Three.js, AWS CloudTrail, Amazon GuardDuty, AWS KMS, OSCP, AML, KYC, KYB, multi-party computation (MPC), zero-knowledge proofs, DEX, AMM, real-world assets, ERC token standards, STIG, jQuery, Fivetran, SOAP, Jest, Erlang, Microsoft 365, Debezium, Airbyte, Marketo and DATEV.
- Closing notes are no longer listed as requirements: how pay is set ("Starting pay is determined by…", "the range provided"), E-Verify, criminal histories, personal information, relocation eligibility, office locations, "Multiple Positions Available" and the unfilled "Physical demands—the physical demands of the job" template. "Desired skills", "Great to have", "Strong plus", "Especially valuable" and "Experience that helps" open Nice to have.
- A site location such as "Los Angeles · CA · US" or "Chicago · IL · United States" no longer adds Canada or Israel, and "United States · Georgia" no longer adds the country Georgia.
- A place the text names without a restriction ("Based in South America") no longer drops the countries of the vacancy's location field that it does not cover ("Mexico" stays), so their work authorization and relocation are checked; a restriction ("must be based in Brazil") and a field that lists more than five countries still give way to the text.
- More stated places are read: a place in the title ("Solutions Architect, UK", "Account Executive (Chicago)", "Protocol Engineer NYC") when nothing else gives one, also over an aggregator's "Anywhere in the World"; the place line under a title the site reshaped; "Location San Francisco Workplace type Hybrid", "On-site at Lausanne office", "commute to our London office" and "based in Miami FL". Kosovo is a place, and East Asia and South Asia are regions you can choose.
- The Sifty switch in the status bar and in Settings › Background work, and the Models settings, now change together at once instead of up to 30 seconds apart.
- Settings: Exclusions, Web search, Logs and the Settings file are laid out in titled bands like the other sections: exclusions and failed jobs are rows with a remove icon or a time, the web search providers are rows with a choice, and the log is a list of lines.
- With Relocation set to To these places, an onsite or hybrid vacancy, or one that states no work mode, that names no place at all is at most 40 (Weak) with the reason "Onsite in a place not stated", unless it offers visa sponsorship.
- On the Application page, the line under the title counts only the answers filled from My data; drafted answers still to confirm are counted in "N to confirm".
- More place labels are read: "Czechia", "Türkiye" and "Côte d’Ivoire"; "US-NYC", "IN-Bengaluru", "US-SF-HQ" and "NYC-Privy"; "Bethesda MD" and "Cambridge UK"; "South San Francisco HQ"; and "Beaverton, OR", whose state code was taken for "or". A city Sifty does not know beside a known country ("Fremont · California · United States") no longer makes the vacancy's places unknown, so its work authorization and relocation can be checked.
- Settings: Models and Background work are laid out in titled bands, with a row for each provider and kind of work, Limits as switches and a field, and the pause switch, now in Background work with the last collection.
- Settings: the Sources and Vacancy page sections are laid out in titled bands, the sites are a list with a switch and a remove icon, a switched-off site shows "Paused", the vacancy page facts use a two-way choice, and the "Facts" item is named "Vacancy page".
- Shortlist checks run one at a time and the check of the vacancy you opened last goes first, so paging through Shortlist no longer leaves the vacancy in front of you waiting behind earlier ones.
- On the Application page, when the extension can fill the form, step 1's button is "Continue & fill form": it fills the form at once, without a second press on the Fill the form step; a fill that fails shows its reason on that step.
- The Application page lists the answers filled from My data beside the open questions, so they are shown as rows of "Sifty's assumptions" and counted with the rest.
- A requirement is Nice to have only when the marker qualifies the whole line (it opens or closes it, such as "Bonus: …", "Rust is a plus" or "Kubernetes (nice to have)"); "plus" used as "and", or a preferred tool named inside a required line, no longer moves the line, and its years now count in the key facts.
- On the Application page, an answered question whose type, required flag or options changed on the employer's form is marked "Question requirements changed" and needs your confirmation again; the mark goes when you change the answer or mark it ready.
- The headings "Standout Qualities", "Soft skills and experience to screen for" and "What the role involves day to day" are recognised, so their items are listed as Nice to have, Required and role duties instead of under the wrong list.
- A short sentence in bold, such as "Visa sponsorship is not available for this role.", is no longer taken for a heading, so its facts are read again (a visa refusal was lost, and "Benefits listed above are for full-time employees." wrongly turned the text after it into an offer).
- On the Application page, an answer kept after its question left the employer's form is marked "removed"; the mark goes when the question comes back. Answers already left without their question get the mark at the next read of their form.
- An onsite or hybrid vacancy, or one that states no work mode, in a country outside Can work in and outside your relocation places is at most 40 (Weak) unless it offers visa sponsorship; Relocation Anywhere covers every country. The Work authorization fact of such a vacancy shows its places (or your authorization that covers them) instead of "Not checked".
- An answer you marked ready is kept when its question disappears from the employer's form on a later read, like an answer you wrote yourself.
- Paste is refused, before any model call, for a form already read from an applicant tracking system, whose pasted questions nothing would answer.
- A vacancy in "San Francisco, CA" or "Boston, MA" is in the United States (it was read as Canada or Morocco), and a vacancy naming only a known city ("NYC", "Toronto", "Bengaluru") is in that city's country, so Location, Remote restriction and Time zone can compare it.
- The API description now states what the document and photo routes answer (the new document as JSON, the text of a document as plain text, the original file and the photo as files), and the text of a document can be read in any state while it has text.
- A settings file that is not valid is refused with the line and the reason, such as "Line 3: did not find expected key.", so it can be fixed in Settings › Advanced; a value from the file is never quoted.
- The Visa fact no longer reads application-form questions about sponsorship or a Visa payment card as an offer, and reads "Visa sponsorship or transfer is not available", "will not be provided" and "ineligible for visa sponsorship" as no sponsorship.
- A heading is no longer placed at an earlier line that holds the same words, so text before a requirements heading, such as a sentence about requirements gathering, is not read as requirements.
- When the settings file on disk cannot be read, a change in a Settings form is refused with a sentence that points to Settings › Advanced instead of failing with an internal error.
- Settings › Advanced shows the settings file in a text editor with Save and Revert; a text that is not valid is refused with the reason and not written, and a saved text is backed up and used at once without a restart.
- The Ollama adapter no longer sends a context size with each request, which Ollama ignored in that place; the context size is the Ollama server's own setting, so set the provider's context in Settings no larger than it, and a longer prompt is still refused.
- A call to an Ollama model now ends at the provider's timeout from Settings (10 minutes when not set) instead of up to 12 minutes later, and a reply longer than 16,384 tokens fails that piece of work instead of being used cut short.
- The same role from two boards is one Inbox row even when one board adds a work mode to the title, such as "- Remote, Worldwide" or "(Remote)"; a Hybrid or On-site tail still keeps the titles apart.
- We Work Remotely vacancies now state a remote work mode, so a remote goal matches them in Fit; a site entry in `sites.yaml` can say `remote: true` for a site that lists only remote jobs.
- South America, Central America, Southeast Asia, the Middle East and Africa are regions you can choose in Can work in, in relocation places and in location goals, and a vacancy that names one of them gets its countries.
- The profile's Money and place section is two sections, Money (salary, day rate, payment) and Place (where you live, relocation, where you can work, time zones), each with its own editor and Save; relocation and time zones now have rows of their own.
- The Search section of a profile shows, beside each role, word and All of these term, how many vacancies it finds, and under the section how many collected roles match no profile's search (`GET /api/profiles/{id}/reach`).
- Fit is at most 40 (Weak) when most required requirements are not met or name things My data never mentions, judged with a public list of common English words.
- Fit counts a skill from the vocabulary that My data does not hold as not met; its chip stays unknown until you answer it.
- Relocation in the profile is No, To these places (countries and regions chosen like Can work in) or Anywhere, and the Shortlist check is told it in words ("willing to relocate to: Canada, North America"); Can work in refuses a place that is not a country or region of the vocabulary.
- The Paste the form panel has a link, "Open the employer’s page ↗", that opens the employer's page (else the listing's apply address or the original listing) in a new tab, and the daily limit of background calls in Settings is labelled as covering models and web searches.
- Company names ending in sas are recognised without the suffix in answers about another company, and names ending in llp or nv in the search for an employer's page, as the other suffixes already were.
- A model run through opencode is told the shape of the answer a task needs; an answer of another shape is asked again once and then refused, so a wrong shape is never stored as a result.
- Salaries in other currencies are converted with the European Central Bank's reference rates, refreshed weekly; the built-in rates serve until the first refresh and offline, and a rate you write in the settings file that differs from the built-in one still wins.
- "Collect jobs" and the collection asked for when Sifty opens work in a browser with a content blocker such as uBlock Origin, which blocked the old collection address (`POST /api/collect` is now `POST /api/collection/start`).
- Automatic web searches for an employer's page now count in the daily limit of background calls and wait at it (or while background work is paused); "Search again" is never held.
- The employer search takes a link with the job's title on the company's careers page as the employer page on any host except an aggregator or the listing's own site, and when the search finds only the company's home page it looks at the careers page that page links to.
- The profile's currency menus offer every currency Sifty converts (USD, EUR, GBP, CAD, AUD, CHF, JPY), not only EUR and USD.
- A skill named in several requirement lines keeps all of them, so no requirement line disappears from the vacancy page.
- The status line's next collection time comes from the server and is absent while collection is paused, automatic collection is off, or Sifty is offline.
- Vacancies on Gem and every other hiring system are read as the employer's own, and an aggregator's posting stays the aggregator's even when it takes applications on its own site: one list of host roles in the site descriptions decides.

## 0.23.0

- Browser extension: Auto-fill in Sifty opens the employer's page of the Application tab's step 2 in a new tab and fills the form there, as the extension's button does, for Greenhouse, Ashby, Gem, Workable and Lever pages; other pages keep the button. The extension takes requests only from the Sifty address set in its options, and `GET /api/status` gives its id (`extension_id`). After updating, reload the unpacked extension in chrome://extensions.

- Applications: the application form of a shortlisted vacancy on Gem (`jobs.gem.com/{board}/{id}`) is read from Gem's public form data: the standard fields (first and last name, e-mail, LinkedIn, phone, location, resume, cover letter) with fixed labels and their required marks, and the employer's questions with their text, required marks, kinds and options. A consent question ("Privacy Notice & Consent") is left to you like any consent box. A posting Gem no longer has shows "This posting is closed".

- Applications: the application form of a shortlisted vacancy on Lever (`jobs.lever.co/{company}/{id}`) is read from the posting's apply page: the employer's own questions with their text, required marks, kinds and options, the standard fields (resume, name, e-mail, phone, location, current company, and every link the company asks for, labelled by its name on the page) and the demographic selects, which are answered only from what the owner filled in My data; the page's hidden technical fields are skipped. A form template may now read an HTML page (`format: html`). A form whose address the site answers "not found" for, when the posting's own page is not found either (a Lever posting that was taken down, and the same on any other system), now shows "This posting is closed" with "Apply directly" instead of "could not be read"; a blocked request, or a form address missing while the posting's page is there, still shows as unreadable.

- Server: on shutdown the job runner waits for its running jobs (at most 5 seconds, with a warning in the log after that) before the database is closed.

- Applications: the application form of a shortlisted vacancy on Workable (`apply.workable.com/j/{code}` or `apply.workable.com/{account}/j/{code}`) is read from Workable's public form data: labels, required marks, kinds and dropdown options; an optional repeated group (work history) is skipped.

- Applications: in what drafting and revising an answer receive, a saved answer or the owner's words written for another company have that company's name replaced by "[another company]", and the prompts say its specifics are not facts about this employer; stored text is unchanged. A drafted value holding a placeholder ("[another company]" or a bracket of four or more words) is cleared. A question the owner's data cannot answer is left empty with a note saying what to add ("Add: …"), without asking the model again.

- Applications: the employer's page is found where it was missed: an Ashby board whose posting data no longer names the organization is matched by its board name; a Greenhouse job on an employer's own careers page (`gh_jid`) without a board token is looked up on the board named by the site and accepted only when that board holds the job; a brand that hires through its parent's board (a small embedded list) is matched by an exact title that names the brand. A closed Ashby posting now shows "This posting is closed" with "Apply directly" instead of "could not be read"; an error answer still shows as unreadable.

- Settings: a fourth kind of model work, Rewriting (`work: {rewriting: <provider>}`, `PATCH /api/models`), is used for the rewrite of one answer; while none is set the Preparation provider is used.

- Applications: each answer shows what the vacancy asks that its question touches and which facts the answer rests on (`asks` and `sources` of a field, kept with each version, replacing `evidence`), can be marked ready (`POST …/fields/{field}/ready`, cleared by any new answer), and shows the word limit its question states (`limit`) and the generic phrases of its text (`generic`).

- Applications: an answer of a prepared form can be revised in place with the model chosen for preparation. `POST /api/vacancies/{id}/application/fields/{field}/revise` takes a message (a quick instruction or what is wrong), the answer on screen and its revision, and makes one call with the context drafting uses (vacancy, accepted data, evidence, Questions & Answers, the owner's words, without contacts or names), the one question and no history; the answer is rewritten and saved as Sifty's version, with a one-sentence note on what changed, or the model asks one question and nothing changes. A fact about the owner that the message states is kept as an entry of the owner's own words (`said`, with the company of the form); an instruction about the text and the message itself are not kept. Drafting and revising receive the entries as "THE CANDIDATE'S OWN WORDS", newest first, scrubbed of contacts and names, up to 6,000 characters; Profile › Questions & Answers lists them under "What you told Sifty" with Delete; `GET /api/said`, `DELETE /api/said/{id}`; deleting the vacancy or the form keeps them. Each answer keeps its last 5 versions (`versions` and `version` of a field in the application view) and `POST …/fields/{field}/version` makes one of them the answer again with the source it had. Saving an open question's answer as the owner's own also saves it in Questions & Answers with the company it was written for, and an answer that names one company is not pasted into another company's form.

- Applications: the questions code cannot answer from My data are drafted by the model chosen for preparation, in one call per form (a second call only for questions it left empty): it receives the vacancy, the candidate's accepted data, evidence documents and Questions & Answers with contacts and names removed, writes concrete answers from the candidate's facts and says in a note what fact would make an answer stronger; a question that does not ask about the candidate is marked and not drafted; a field that asks for a stored value (an unusual label for e-mail, LinkedIn, current employer) is named by the model and filled by code, so the model never sees the value. A work authorization or sponsorship question about the country the candidate lives in is answered from the location and authorizations in My data. The Application tab lists only these questions; simple fields are left to the browser and the extension. A marketing opt-in ("email me about future job openings") is left to the owner as consent. Drafted answers and the owner's edits are kept when the form is prepared again.

- Applications: the prepared form keeps an answer per field from My data and Questions & Answers (contacts, links, name, current company and title, notice, salary, languages, work authorization by the same rule as Fit, and sensitive questions only from what the owner filled in); `PATCH /api/vacancies/{id}/application/fields/{field}` saves the owner's edit, which nothing overwrites. The browser extension now gets these answers: on a page of a shortlisted vacancy it stores the page's form with that vacancy, on any other page it fills from My data and stores nothing. File fields, consent and submit stay with the owner.
- Applications: the application form of a shortlisted vacancy on Greenhouse or Ashby is read from the system's public data, without a browser or a model, after the employer's page is looked for; `GET /api/vacancies/{id}/application` gives its questions (label, kind, required, options) or what to do instead ("Paste the form", "Apply directly", "Retry preparation"). Form templates are data (`forms.yaml`), overridable in `<data>/vocab/forms.yaml`.
- Applications: when a vacancy enters Shortlist, Sifty looks for the employer's own page: from the listing's link (following redirects, a Greenhouse job behind an employer's careers page) and then the public boards of Greenhouse, Lever and Ashby by the company's name. Apply opens the employer's page when one was found and says so ("via employer site"); "search for employer site" searches again by hand. Already shortlisted vacancies are searched once at startup.
- Browser extension (`extension/`, loaded unpacked in Chrome): on the owner's press it reads the application form of the open page and fills it with the answers Sifty prepared; it never submits, never touches file fields, consent boxes or fields the page already filled. The server accepts the extension's fixed origin on its two routes only; the routes answer once answers are wired.
- API keys: a provider's key can be entered, replaced and removed through the server (`/api/secrets`); it is kept in `secrets.env` readable by the owner only, never returned, masked in logs from the moment it is saved, and takes effect without a restart. A key set in the environment is shown and cannot be changed here.
- Applications (planned): forms are read by a template per application system from its public data (Greenhouse, Ashby and others) and filled in the owner's browser by the Sifty extension on the owner's press; Sifty never submits. The employer's page is looked for once per shortlisted vacancy from the listing's link, the public boards and a web search. The backend code budget rises from 20,000 to 21,800 lines for this stage.

## 0.22.0

- Key facts: Location reads each place of a list on its own ("Canada Only, Poland, and Bulgaria", "SF, NYC, SEA"), a "City, CA" is never Canada, and places come from "geo-locked" country lists, a city line under the title and "attend our London office"; a company's "Headquarters:" line counts only when nothing else states a place or work mode. Work mode: office days inside a hybrid sentence, a denied office demand, onboarding in person and a "hybrid role across…" no longer add onsite or hybrid, and "in person from the office" is onsite. Languages: Italian and Chinese names, "Languages:" lines in any section, and "German required, French is a plus" reads French as preferred. Stored postings are read again.
- Analysis: an edit of any vocabulary or phrase list the analysis reads now re-reads stored postings by itself (locally, with no model call), so no posting keeps facts from an older list.
- Skills: about forty more skills are recognised (F#, Redux, Dagster, pytest, Maven, ServiceNow, Qdrant, FinOps and others), a skill glued to the next sentence ("skills.Laravel") is found, and ordinary words no longer count as skills ("react quickly", "payment rails", "airflow management", "SOC" alone, "A/B failover", a company named Twilio in a sentence about careers). Stored postings are read again.

## 0.21.0

- Key facts: Work mode no longer reads "hybrid" from unrelated words ("hybrid financing", "hybrid cloud architectures"), and "Hybrid, 2+ days in office" is hybrid only; Hours no longer comes from "full-time experience", "benefits for full-time employees" or a part-time return after leave; a place under a bare "Location" line, or after a label glued to the previous word, is read; German and Spanish language requirements ("Deutschkenntnisse", "inglés avanzado") are read. Stored postings are read again.
- Skills: more skills are recognised (ISO 27001, DeFi, macOS, iOS, vector databases, Laravel, scikit-learn, CrowdStrike, Jamf, Workday, Consul, Appian); product and company names no longer count as skills ("Unity Catalog" is not Unity, "Azure Key Vault" not Vault, a company called "<Skill> Labs" not the skill); "JavaScript/TypeScript" is met by either.

## 0.20.0

- Requirements: more requirement headings are recognised ("What we expect from you", "You might be a great fit if", "You may be a fit for this role if you have:"), and "Desired", "Good to have", "Bonus Qualifications" and "Preferred Requirements" mark nice-to-haves instead of Required; a heading such as "Skills You Should Have" is no longer split into a heading and a requirement, and "<Product> Education:" inside a company sentence no longer opens a requirements section. Conditions and key facts are read again with the new sections.
- Requirements: a requirements section now ends where the posting moves on. Duties under an unknown heading ("How success is measured"), closing text (equal opportunity, "you will hear from us"), page footers and recruitment scam warnings no longer appear as requirements; a requirements list written as one paragraph per item is still read in full, and company sentences that state an eligibility condition (residence, visa, work authorization) stay. Stored postings are read again.

## 0.19.0

- Status bar: one line in three parts. Left: the "Sifty" switch, which pauses and resumes all background work, and the collection ("Last collection 15:08", "+N in Inbox" since midnight, "Next 18:08"). Middle: the messages, which take turns sliding in from above, with the machine's CPU load when there are none. Right: analysis progress with the time left or "All analyzed", other jobs left, today's model calls against the daily limit, and the model with a panel to choose the provider of each kind of work. "N sources need attention" moved from the header into the bar.
- Pause: the switch (also in Settings › Models) now holds collection on schedule, vacancy analysis, Fit recomputation and model work; "Collect now" still collects.
- Skills a vacancy asks for that your experience names but your profile does not list get a level assumed from how long that experience lasted, shown as "~Proficient" with where it came from; experience that ended over ten years ago gives at most Beginner; your own answer replaces it.
- Failures appear over the bottom right of the page until closed; results show in place without a message. The Overview and Application tabs appear only on the Shortlist stage. The logo animates while a model works, not only while collecting, and plays one sweep when clicked.
- Requirements: when a posting labels its requirements inside a paragraph ("Requirements: …", "Bonus points: …"), the paragraphs after it count as requirements only when they read like one or name a known skill, so closing remarks and application instructions no longer appear as requirements.
- Braintrust: a source added as www.usebraintrust.com or app.usebraintrust.com reads the newest jobs from its public API, each with its description and requirements, location, salary per hour, month or year, and employment type.
- Hacker News "Who is hiring?": the role is read from the header part that names one ("Remote Backend Engineer" stays a role), work mode, employment type and place parts no longer become the role, a header that names no role gives "Open roles"; the two newest threads are read, so last month's postings are corrected on the next collection.

## 0.18.0

- Key facts marks: green ✓ when a value matches your goal, red ✕ when it is against it, a grey ✓ when the vacancy states it but there is nothing to compare it with (no goal, a value in none of your lists, a fact that is no criterion), and ? only when the vacancy does not state it. Work mode is compared by its lists also for restricted remote work.
- Remote work only in a country none of your work authorizations names is now a mismatch of Work authorization (Fit at most 15, last in Best fit), when the profile names at least one authorization; an eligible authorization in one country of the EU/EEA or Switzerland covers the whole zone. Every Fit result is recomputed once.
- Skills: alternatives of one requirement ("C++ or Rust") are separate chips; a chip shows your own level, the level the vacancy asks is in its picker; a skill asked twice shows once; an alternative covered by another skill you have is shown as settled. The columns lose their "N of M" count, and "Mark your skills →" beside the first row of skills opens the first unanswered one.
- Requirement lines: skills listed with "or related", "or similar" and the like stay one requirement met by any of them; "Crypto wallets" is a known skill; "Key experience", "Key qualifications" and similar headings open the requirements; in a vacancy without a requirements heading, company prose ("We're building…", "<Company> operates…") is no longer taken as requirements. Every vacancy is analysed again once.

## 0.17.0

- "Precise reading" is on by default when the model set for Reading is local, and off for a free or paid provider; a choice made in Settings stays. With a local model, every company's domain is now read in the background, newest first.
- The vacancy band: a larger "Fit" label; "N skills to answer" sits at the bottom of the score column; each Skills column has its own title and count ("Skills required (2 of 3)"), and a single column spans the band; no line under the last Key facts row. The Other requirements header shows its count in brackets.

## 0.16.0

- The company's domain is a goal: the Goals table has a Domain row with 22 domains (Infrastructure, DeFi, Exchange, Gambling…) to place in Preferred, Possible, Unwanted or Never. It enters Fit with weight 0.10; a domain in Never caps Fit at 40, not 15, and does not move the vacancy to the end of Best fit, because the domain is read by the model and it is wrong for about one company in ten. A company not read yet counts as not stated. Every result is recomputed once.

## 0.15.0

- The model set for Reading can now read each company's main domain (Exchange, DeFi, Infrastructure, Gambling and 18 more) from its newest vacancy, once per company. It shows as a Domain row in Key facts, marked "Read by the model", and does not change Fit yet. Settings → Models has a "Precise reading" switch, off by default: on, every new vacancy's company is read in the background, newest first, waiting two minutes after you last used a model; off, only the company of a vacancy you open is read. On a paid provider background reading also needs "Allow paid bulk work". A local model takes about 1.5 seconds per company.

## 0.14.0

- Requirement lines no longer take in benefits, pay ranges, equal-opportunity, how-to-apply and hiring-process text: a heading glued to a paragraph ("…on your CV.Benefits & Perks;") or written inside one ("…planning. What We Look For In You 10+ years…") now opens its section, prose after a requirements section's last list is not a requirement, and such lines are never requirements. Headings the analysis did not know ("Minimum requirements", "What you bring", "Must-haves", "Your profile" and about sixty more) are read. Every vacancy is analysed again once.

## 0.13.0

- The vacancy page shows Skills inside the Fit band under Key facts, in two columns, Required and Nice to have, each with "N of M", the skills you lack first, then the unknown ones, then those you have; "N skills to answer" or "All skills answered" stands under the number. Every criterion of Fit is a row of Key facts, with ? and "Not stated" when the vacancy does not state it. The requirement lines that name no skill move to a folded "Other requirements" section with "I have it" and "I don't" buttons.
- What they offer is removed from the vacancy page, with the analysis that read it. Saved Shortlist checks run again once, when their vacancy is next opened.
- The requirement counts ("✓ 1 · ✕ 0 · ? 11") leave the Inbox rows and the page; a row says only that its vacancy is not analysed yet.
- "Fits you" is called "Fit" everywhere.

## 0.12.0

- The Key facts table adds, each only when the vacancy states it, Apply by (the date and the days left, ✕ once it has passed), Contract length, Citizenship or clearance, Relocation and Visa (sponsorship offered or not). They do not change Fits you. Every vacancy is analysed again once.

## 0.11.0

- The Key facts table adds Experience (the years the vacancy asks, ✓ when your years reach them, ✕ when you fall short by more than two), Seniority (from the title) and Company stage (Seed, Series A–E, a raise and valuation, early stage, VC-backed, bootstrapped, profitable or public), each shown only when the vacancy states it. They do not change Fits you. Years are read in more forms ("five years", "5-year"), which also sharpens the level a skill line asks for. Every vacancy is analysed again once.

- A restricted remote vacancy's Work mode card reads "Remote — see Work authorization" instead of "Not stated in the vacancy".

## 0.10.0

- What they ask shows the vacancy's skills as chips in Required and Nice to have. Each chip shows the level the vacancy asks for, read from its words and years ("familiarity" Beginner, "strong" or "3+ years" Proficient, "deep" or "5+ years" Expert), and a mark against your level: ✓ when yours is at or above it, ≈ one level below, ✕ two below or none, ? when you have not stated it. Click a chip to read its line and set your level; it is saved to your skills at once. A line listing alternatives ("Rust, TypeScript or Python") is one chip met by the best of them. Lines without a known skill stay below as other requirements. The counter adds ≈, and a borderline skill counts half in Fits you. Every result is recomputed once.

## 0.9.0

- The skills vocabulary knows about 200 more skills (tools such as Excel, Salesforce, Figma, Databricks, Datadog, Airflow, security standards and blockchain platforms), so more requirement lines are matched against your skills. A requirement naming a skill you have not stated stays ?; state it in your profile.

## 0.8.0

- Work mode, engagement, hours and locations are each four lists in your profile: Preferred, Possible, Unwanted and Never, shown as one Goals table where a value moves by drag or a menu and every change is saved at once. Preferred raises Fits you most, Possible a little less, Unwanted lowers it, and Never caps it at 15 and puts the vacancy last in Best fit; a value in no list has no effect. Your old goals were converted once: chosen work modes became Preferred and the others Never (Unwanted if you were willing to relocate), chosen engagement and hours became Preferred and the others Unwanted, preferred locations became Preferred. Every result is recomputed once.

- The vacancy band shows the number and the tiles, each tile with the list its value fell in, and a "Never" line when a value is in your Never list; the reasons, "scored on" and the requirement counter left the band. A key fact you have a goal for but the vacancy does not state is an ordinary row reading "Not stated". "Copy all skills to search" is a regular button.

## 0.7.0

- The vacancy page shows a Key facts table under the four cards: time zone, required languages, hours and work authorization, each with its mark. A fact the vacancy does not state is listed in one "Not stated" line only when your profile has a goal for it. Location no longer mixes in time zone and work authorization, and Contract no longer mixes in hours.

- Fits you counts a criterion your profile has a goal for but the vacancy does not state as half-way, at half its weight, so a vacancy matching on one or two known criteria no longer scores 100. The tile still shows "?" and the band still says on how many criteria it was scored. Every result is recomputed once.

## 0.6.0

- Every Fits you number has the same size, 100 included. The idle status bar no longer shows "0 in the catalogue": that count was the vacancies collected since the application started, not the catalogue.

## 0.5.0

- The vacancy page shows Fits you as one large number coloured by its bucket, and Money, Location, Work mode and Contract as cards with a green, red or grey mark. The status bar shows a state dot, what runs with a progress bar, why work waits ("paused" or "waiting"), and the waiting kinds with their counts.

## 0.4.0

- Target roles, keywords and "All of these" terms also match the plural of their last word ("Engineer" finds "Engineers") and the singular of a plural term, wherever they select vacancies; a term still never matches inside another word.
- The daily retention run also removes, for good and with the same mark that keeps collection from bringing them back, every vacancy that no profile decided (Shortlist, Applied or Dismissed) and that has no application, when it was published (or, with no publication date, first seen) more than the age limit of Sources ("Do not collect roles published more than N months ago") ago. With no limit set nothing is removed by age; a vacancy decided in any profile stays.
- Vacancies are analysed by code instead of a model: money, work mode, engagement, place, time zone, hours, required languages and the requirement lines (flagged required or preferred by their section) are found in the text and the site's fields, and Fits you, the requirements counter and the Shortlist check use them. No model call is made to read a vacancy; "Reading vacancy text" leaves Settings › Monitor and "Analyzing vacancy" takes its place. Requirement lines no longer list alternatives. Every Shortlist check is marked out of date once and runs again when its vacancy is opened.
- Fits you compares each criterion on its own and scores only what is known ("scored on N of M"). A broken must (work mode, required language, work authorization) scores at most 15, is listed last in Best fit and shows its reason first; at most 40 when only an aggregator's field breaks it. Engagement is a preference; with relocation "yes" an office elsewhere is a mismatch, not a broken must. Requirement lines decided against you lower the number.
- The tiles say only what the vacancy states and show "?" when it does not. Contract needs a statement of the engagement (not "smart contract" or "contractors" in equal-opportunity text), an internship is its own value, and "full-time" no longer means Employment. A place comes from a restriction anywhere in the text ("Remote, US-based", "authorized to work in X"); an aggregator's "Anywhere" or "Remote" is no place, and worldwide needs an explicit statement. Bonuses, allowances, budgets, per-task amounts, backwards ranges and amounts too small for their period are no longer taken as pay, and ranges such as "272 000 zł – 368 000 zł" are read. Work mode reads "in-person 5 days/week", "at least 40% of the time in the office" and "NYC or Remote". Remote with no stated place, or limited only by a time zone, shows ? on the Location tile instead of ✓. Every vacancy is analysed again once.

## 0.3.0

- Web client 0.28.0: a one-line status bar along the bottom of every page shows what runs, with the provider and model of a model job, what waits and why; the collection progress and a failed run's message leave the Inbox header.
- Settings › Monitor › Background work, through `GET /api/work`, names the provider and model that serve a running job that uses a model; waiting counts are computed by one grouped query instead of reading every queued job.
## 0.2.0

- At start, API keys the application holds are scrubbed from the lines already in `logs/sifty.log` and `logs/sifty.log.1`, written before keys were masked; a file with no key is not rewritten. Keys no longer held, such as the key of a removed provider, stay in old lines.
- The recovery notice under the header shows the server's sentence for each recovered file instead of one fixed sentence (web client 0.27.0).
- The notice of a file recovered at start says what happened, in a sentence the status sends as `text` in place of `err` and `broken`: the settings file moved to `.broken-<time>` with the reason and the backup or the defaults used, unknown settings ignored, the site descriptions file moved with the host at fault and the built-in descriptions used. A refused settings file that cannot be moved aside is left as it is instead of being overwritten.
- Removed the one-time import from the previous application.
- A list that cannot be loaded shows an error, not an empty list: the Inbox shows the server's sentence, and Saved answers and the excluded words of a profile say that they could not be loaded (web client 0.26.0).
- Every API key the application holds is replaced by `***` before a line is written to the log file or to the terminal, wherever in the line it stands; before, keys were hidden only when Settings › Monitor › Logs read the file.
- On a profile whose data, or My data, cannot be read, a decision and a permanent deletion are refused before anything is written, and the list and the vacancy page fail instead of showing Fits you as though the profile had no inputs. Before, the decision or the deletion was saved and the answer was still an error.
- Settings › Monitor has a Logs section: the jobs that failed in the last seven days, moved there from Background work, and the latest warnings and errors of the log, with a Refresh button (web client 0.25.0).
- `GET /api/logs` lists the jobs that failed in the last seven days and the last 200 warnings and errors of the log, newest first, with every held API key shown as `***`. The log file is now written as JSON lines, and the number in "see log #N" starts from the start time, so it does not repeat after a restart. The frontend budget rises to 6,200 lines for the Logs page.
- Settings has a Monitor group. Its Background work page shows what runs, what waits and why, and what failed in the last seven days, each with its reason in a sentence (web client 0.24.0).
- `GET /api/work` lists what background work is running, what waits and why (paused, the daily limit, a held provider, a paid provider not allowed, a retry time), and what failed in the last seven days, each with a sentence instead of the Go error, which goes to the log under the job's id. The sentence is made when a job fails, so failures recorded before this version keep their old text until they age out of the seven days. A document analysis whose provider does not answer now says so.
- `sifty backup [--data-dir <folder>] [--out <file>]` writes the database, the settings file, `vocab/sites.yaml` and the documents and photo into one `.tar.gz` archive, while the application runs and without changing the database; it leaves out the secrets file, earlier database copies and logs, and refuses to overwrite an existing file.
- The SQL of My data, profiles, documents, suggestions and Questions & Answers now lives in one repository file of the `candidate` package, and the handlers and services call it; nothing the user sees and nothing in the interface description changes.
- The list, the vacancy page and decisions no longer wait for a collection, a reading or a recompute that is writing: the database keeps four connections instead of one, and a write waits only for another write. A recompute of Fits you after one changed role stops once the changed results are written, where before it read the whole catalogue again.
- The unused Word document reader and the unused `shortlistcheck.Version` are removed; a `.docx` upload is still refused as before. 170 lines removed.
- A profile whose stored data cannot be read no longer shows an empty list: the list answers "Internal error, see log #id" with a log entry. Queuing readings for decided vacancies still queues them for every profile it can read, and then the job fails with the id of each profile it could not read, instead of quietly queuing fewer.

## 0.1.0

- A background model call that fails because of the request itself — a prompt longer than the provider's context, a command-line answer that is not valid JSON or is over the output limit, an answer in which the model tried to call a tool — now fails only that piece of work and no longer marks the provider as not answering; a prompt too long for the provider fails that reading, check or analysis for good with a sentence, where before it held all background work; three such failures in a row hold the provider like one that does not answer, and any success resets the count. When a provider itself does not answer, background work waits five minutes and then tries the provider again by itself, where before it waited until a call of the user or Check succeeded. A call cancelled in flight is recorded and counts against the daily limit, a failed record is logged, and background work waits when the pause switch or today's calls cannot be read, instead of going ahead.
- `make release` builds the application into its own folder, waits until no collection is running, switches the running application to the new build and checks that it answers with the new version, or else switches back and restores the database copy the new build made; then it moves these entries under the new version, tags and pushes it. `make rollback` returns to the previous build and, when that release changed the database layout, restores the copy made before it and says which one. Both read the data folder, the folder of builds and the checkout from an untracked `release.local`.
- Web client 0.23.0: Undo beside a decision taken in this session returns the role to the stage it came from, where before the button did nothing; the Settings screen draws one page shell when the server is not running, instead of a second navigation rail inside the first.
- The Money tile picks its mark after rounding, so a sum just under the next unit is no longer written with the lower one: 999,950 reads "$1M" instead of "$1000k", and 999.5 reads "1k" instead of "1000".
- Web client 0.22.0: the Inbox asks the server for 100 roles at a time and carries "Show more roles" under the list, while the stage counts, the Sources counts and the "Showing N / M roles" line read the whole selection; the Filters panel has no Industries group, a list row and the vacancy page carry no industries, and a profile has no target industries.
- Industries are gone from the application: the Inbox has no Industries filter and no industry counts, a list row and the vacancy page carry no industries, a profile has no target industries and no longer narrows its Inbox by them, `GET /api/industries` is no longer served, and collection no longer derives industries from board tags or from a site's description. A profile that still holds target industries keeps them stored and ignores them. A migration drops the stored industries of every vacancy; vacancies and decisions are kept.
- Saving My data or a profile now stores every field the save names, whatever its value: a list left empty in the editor and sent as "none" is cleared exactly as an empty list is, where before it kept its old entries; a field the save does not name keeps its stored value, and an empty profile name is still ignored. The interface description is unchanged.
- The role list arrives in windows: `GET /api/vacancies` takes `limit`, a whole number from 1 to 200 (100 when left out), and `offset`, a whole number from 0, and returns that part of the chosen order, so a profile with 1,500 roles sends 100 on the first request. A `limit` or an `offset` that is not a whole number in range is refused with a sentence. The answer gains `matching`, the number of roles the filters select, counted whole; `total`, the stage counts, the Sources counts and the empty text are still counted over the whole selection, and an `offset` past the end gives no rows with the counts unchanged.
- A refused setting is told in a sentence about the setting, with no key path or quoting: an unknown provider type, a provider cost, a provider chosen for a kind of model work that is not in the list, a weight, a rate, the port, the interval and a timeout. The age limit is checked by one rule for the Sources screen and for the settings file: a whole number from 1 to 1200, or absent for no limit. A settings file that holds anything else, including an explicit 0 written by hand, is put aside as `sifty.yaml.broken-<time>`, the server starts on the newest valid backup or on the defaults, and the recovered notice shows the same sentence.
- Web client 0.21.0: the Inbox filter reads "Published — All, 7 days, 30 days" in place of "Collected", Newest follows the role's own publication date, and Sources carries the field "Do not collect roles published more than N months ago" beside the collection schedule, which keeps its value when automatic collection is switched on or off.
- Sources carries an age limit, "Do not collect roles published more than N months ago": a whole number of months, empty for no limit. A posting whose listing gives an older publication date is not collected and its page is not requested; a posting with no publication date is always collected. The limit removes nothing already collected, so raising or clearing it brings older roles back the next time a source shows them.
- The Inbox filter "Collected 7 / 30 days" is replaced by "Published — All, 7 days, 30 days", which reads the role's own publication date instead of the day it entered the catalogue; a role with no publication date passes every choice. Newest now sorts by publication date alone, newest first, with undated roles last.
- Web client 0.19.0: the Files tab shows, beside the documents, the facts an analysis proposes — each with its field, its value, the quote behind it and the document it came from — and takes them into My data with Accept or drops them with Reject; a proposal that contradicts a fact already held shows both values and asks which one stands, and the tab button carries the count still to review. The link row of fetched pages now appears only while Contacts and links is being edited.
- Web client 0.18.0: the Files tab of the profile lists documents added as files, as pasted text or as links, each card reading its own state and offering Analyze, Cancel analysis, Retry analysis, its text, its original, "Use as evidence" and delete; fetched pages stand inside Contacts and links with "+ Add link" and "Refresh source", and the tab is laid out in two columns, the right one held for the suggestions still to come.
- Web client 0.17.0: the first role of the list opens by itself, so the working area no longer stands empty with roles in the list; an empty list reads "No roles".
- Web client 0.16.0: when the open role leaves the list — moved to another stage, deleted, or hidden by blocking its company — the next role opens instead of an empty working area.
- Web client 0.15.0: hovering a shortened Location tile in the Fits you band shows the full list of places.
- The Location tile of the Fits you band uses the same short form as a list row, "AD · AE +195 more", instead of listing every place; the full text comes with it for hover, and the verdict and the score are unchanged.
- Web client 0.14.0: hovering a shortened location in a list row shows the full list of places.
- A location that lists more than three places is shown as its first two and "+N more", for example "Remote · AD +196 more", instead of filling the row; the full text comes with it for hover, and filtering still reads all of it.
- Links become documents: "+ Add link" takes an address and makes a document from the text of the page behind it, read at the address as you typed it, with no model call; the same page added again in another spelling (tracking parameters, `www.`, a trailing slash) returns the document you already have, and two adds at the same moment give one document; a private address, a page behind a login or refusing automatic reading, a page that is not found or not loaded, one that is not a web page and one without text each say so and make no document; "Refresh source" reads the page again, writes nothing when its text is unchanged, and when it changed replaces the text so that the next Analyze starts from the beginning of the new text; pasted text and md or txt files say they have no source to read again.
- Suggestions from a document can be answered: Accept writes the fact where it belongs — a skill into My data at level Proficient, a language and a work role into My data, a target role into the active profile — and Reject writes nothing; a suggestion that names a language at a level other than the one held carries the current value beside the proposed one, so keeping the current value is a Reject and using the proposed one is an Accept; a fact already answered is not offered again by a later analysis of the same document, and a fact the profile already holds is not offered at all.
- A document whose analysis was running when the server stopped is set back to "ready" at the next start, with the reason that the analysis was interrupted, and the chunks already read are kept, so Analyze continues from the chunk reached.
- Applicant tracking boards are one module each, with the hosts they own and the shape of a vacancy address on them; a vacancy on a European Greenhouse or European Lever board is now recognised as a board vacancy, so the same vacancy from two sources is matched as one and a company exclusion matches its apply address.
- Documents: a CV or a note arrives as a file (pdf, md or txt, at most 2 MiB) or as pasted text, keeps its extracted text and its original, is listed newest first, can be marked "Use as evidence" and can be deleted with its file; the text of a pdf is read by the `pdftotext` program of poppler when it is installed, and a pdf stored before that is read again by `POST /api/documents/{id}/refresh`; when the program is missing the document says how to install it, and nothing is analysed by a model.
- Web client 0.11.2: the interface description is in step with the server; the client itself is unchanged.
- Web client 0.11.1: the interface description is in step with the server; the client itself is unchanged.
- The budget of the backend code is 18,500 lines instead of 16,000: the capabilities already delivered are 2,294 lines above the estimates they were given, and the estimates of the capabilities still to come were left as they are.
- Web client 0.11.0: Settings has a Models section with the kind of model work and its provider, the providers with their cost and state, and the background work switches, the daily limit and the day's count; a settings file restored from a backup is named under the header.
- Settings › Models has a server side: one address lists the providers with their cost and state, the provider chosen for each kind of model work, the paid-bulk permission, the pause switch, the daily limit of background calls and how many were made today, and changes any of them; the separate pause address is gone.
- Web client 0.10.0: a tile of the Fits you band shows its converted amount on its own line under the value.
- The money of a vacancy is written compactly, "$190–225k a year", and the approximate euro amount, rounded to the nearest thousand, stands on its own beside it instead of inside the same line.
- Web client 0.9.0: the vacancy page shows What they offer beside What they ask, with a tile per benefit the listing names and an "Also offered" list.
- What they offer (server): the vacancy view carries a "Base salary" tile with the band's money value, tiles for equity, health, time off, retirement, learning, equipment, bonus and flexibility read from the listing's own compensation and benefits sections, and the rest of those sections as "Also offered"; when no such section is recognised, or one is found with nothing in it, the block says so.
- Web client 0.8.0: a requirement that names several known skills offers one + per skill and one + for the requirement as a whole; answering for one skill records that skill alone and leaves the other choices in place.
- Web client 0.7.0: the vacancy page lists what the employer asks, grouped Required and Nice to have, with the verdict, alternatives and evidence of each requirement, and + and − on the ones code could not decide.
- What they ask (server): the vacancy view lists requirements in Required and Nice to have with verdict, alternatives and evidence (matched skills, Confirmed by you, or derived years when the requirement states years); `POST /api/me/skills` adds a requirement's skills or statement to My data with + and −, decides it, and recomputes the vacancy at once.
- Web client 0.6.0: the requirements counter beside Fits you in list rows, with the state in the tooltip, and under the bucket in the vacancy band.
- Requirements counter: each requirement of a vacancy is decided by code against your skills, the skills you do not have and Confirmed by you, using an embedded skills vocabulary; Inbox rows and the vacancy band show "✓ 4 · ✕ 1 · ? 6" or the state (Analysing requirements…, Not analysed yet, No requirements stated, Not checked yet). The Requirements criterion of Fits you has weight 0 until it is set.
- Vacancy texts visible in a profile are read by the model in the background, one at a time, in arrival order; a busy, paused or limited model postpones the queue without using up attempts; the call journal names the vacancy.
- A model reader of vacancy texts: requirements with kind, level and alternatives, and the conditions code did not find, each tied to an exact excerpt of the text; the Ollama and OpenAI-compatible adapters send the answer schema, and reading runs without the model's thinking.
- The previous version's model readings are imported and Fits you uses their conditions where code found none; readings are kept per vacancy with the version and reader they belong to.
- Command-line model providers work: the Claude command line and opencode, run with a reduced environment and no tools.
- Web client 0.5.0: Settings no longer has an industries editor.
- Industries come from what sources say: Getro company labels through an embedded table, and the industry of boards devoted to one (web3.career, Cryptocurrency Jobs, Remote3); keyword matching, the industries editor and its background reassignment are removed; a vacancy keeps every industry any source gave it.
- Board platforms state more: a16z and Paradigm records give salary, remote work and locations, and Paradigm lists every vacancy on its board, including those on other sites; Getro gives work mode, salary and locations; Ashby gives workplace type, salary with its period and every location; Lever keeps every location and the salary period.
- Collection reads what sites state: We Work Remotely and Remotive feed fields (employment type, region or country, expiry), JSON-LD salary objects, employment type arrays and applicant location requirements, Hacker News first-line tokens (work mode, employment type, salary); more spellings of employment type, work mode, salary period and dates are understood; Fits you is recomputed.
- Known sites are described in an embedded `sites.yaml` that `<data>/vocab/sites.yaml` can extend or override by host; a broken settings or site file no longer stops the start: it is renamed, the newest backup (or the defaults) is restored, and the recovery is listed in the status; unknown settings keys are ignored and reported.
- Model providers (Ollama, OpenAI-compatible endpoints, command-line tools) with a gate for background work: one call per provider at a time, a pause switch, a daily limit of background calls and a journal of calls; providers and their checks in the status; providers imported from the previous version.
- Sources are read by one module per kind of site with one table of known sites; no visible change.
- The import leaves out vacancies without full text that no profile acted on, without a removal mark, so collection can gather them again.
- Web client 0.4.1: no comments in its sources; interface synced.
- Fits you treats a vacancy that states no engagement as employment; the Contract tile shows "Employment (assumed)".
- No comments in code, migrations, embedded YAML, the Makefile or scripts; `make uncomment` removes them and `make check` refuses them.
- The built-in web client is sifty-web 0.4.0: Fits you on every row, the Best fit / Newest switch, the Fits you filter group and the vacancy band with four tiles.
- Every list row carries Fits you (number, bucket and tooltip, dimmed while out of date, or the reason there is none); Inbox and Shortlist sort by Best fit or Newest; the Fit filter (Strong, Partial, Weak, Not scored) works in all lists; the vacancy page carries the Fits you band with four tiles. Fits you is stored per profile and vacancy and recomputed in the background after collection, after a change of My data or a profile, and at start.
- Fits you is computed by code: the criteria with their weights, the Location rules, the countries-and-regions resolver, buckets and the four tiles; the settings file takes `weights` and `rates`. `sifty import-v1` carries the previous weights and rates, compares Fits you of every vacancy with the previous version in its report and writes `fit-comparison.tsv`; it imports feed texts as full text and keeps the line structure of plain texts.
- A source added while the server runs is named on the vacancy page at once. Start no longer rebuilds the full-text index or reassigns industries; a vacancy seen again unchanged keeps its full-text row; the status reads only each source's last three runs. The Markdown dependency is gone.
- A profile's empty target industries are inherited from the first profile, the one with the lowest id, also after the profile created first was deleted.
- web3.career vacancies carry their company, from the listing row and from their own page; a vacancy page with several JSON-LD items without addresses is matched by a unique title, and a page title "Role at Company" fills an empty company. `sifty import-v1` recovers a missing company from the address of We Work Remotely, Getro and web3.career vacancies.
- The built-in web client is sifty-web 0.3.1: the filter panel no longer offers Hide expired.
- Vacancies past their expiry date are left out of Inbox, Shortlist and Dismissed, their counts and search; Applied still shows them with "Listing expired". The `hideExpired` list parameter is gone.
- The built-in web client is sifty-web 0.3.0: industries as badges in rows and on the vacancy page, Settings → Industries, and the Unread and Filters controls with Collected, Role, Industries and Sources.
- Once a day, and at start, the server removes every vacancy whose expiry date passed more than a day ago and that has no application from any profile; collection keeps it away afterwards, as after "Delete role…". Vacancies with an application stay and show "Listing expired".
- Lists filter by first-seen date (7 or 30 days), hide expired vacancies, keep only remote or leadership roles, keep only chosen sources, and keep only unread vacancies; each response counts the vacancies per industry and per source with the other filters applied, and gives the stage total before the query and filters.
- The built-in web client is sifty-web 0.2.0: the profile page with the switcher, every section in read and edit mode with inheritance, the photo, Questions & Answers and per-profile exclusions.
- The interface description gives a profile's inherited fields as an object of field name to source profile; before, it called it a string.
- Every vacancy carries its industries, matched by the keywords of an editable vocabulary of industries (whole words and phrases in the title, tags and text); `GET/PUT /api/industries` reads and saves the vocabulary, and saving reassigns every vacancy in the background. Lists show each vacancy's industries, filter by industry and count each one. A profile's target industries, own or inherited, keep out of its Inbox the vacancies whose industries are all elsewhere; names not in the vocabulary are ignored. `sifty import-v1` assigns industries to every vacancy and lists, without importing, the previous free-text target industries.
- `sifty import-v1` brings My data, every field of each profile, the active profile, the photo and Questions & Answers; previous free-text fields without a structured value are kept in Other requirements, and the report lists every value folded or dropped. An empty section of a profile is stored as empty, so it is taken from the first profile.
- The server keeps My data and every profile with all their fields, checks them as the profile page does, and fills an empty goal of a profile from the first profile. Profiles can be added, renamed, deleted (not the first) and made active; a list without a profile shows the active one. Word exclusions can belong to one profile. The photo, Questions & Answers and the lists the editors offer (countries, regions, time-zone bands, option labels) are served too. A new database names its first profile "Profile 1".
- Each profile's Inbox shows only the vacancies that fit its search: target roles in the title and keywords in the title, tags or text (both when both are set), every "All of these" term, matched as whole words and phrases; exclusions of one profile hide vacancies in that profile only. `sifty import-v1` brings each profile's name, target roles, keywords, "All of these" terms and except words. In search, punctuation in the text counts as a space.
- A vacancy text keeps every item of a list nested inside another list; before, such items were dropped or ran together.
- The web client moved to its own repository, sifty-works/sifty-web; this repository is now sifty-works/sifty-server. A build embeds a pinned web client release, checked by its checksum, and a release refuses a web client built against another interface description. `GET /api/version` gives the build version and the checksum of the interface description.
- The web client takes its types from the generated interface description and follows the server's actions: the target stage of each decision and the answers of the outcome dialog come from the server.
- The interface between the server and its clients is described in one generated file, `api/openapi.yaml` (OpenAPI 3.1), checked on every build; the vacancy page gives its sources as names with addresses, each action its target stage, dialog and outcome answers, and starting a collection answers with the status instead of a redirect.
- The application looks as before: the black header with the stage tabs, the logo and Settings; the graphite list beside the light vacancy page with its white cards; the primary actions with their key caps, the Apply control with Confirm and Delete below it; the outcome and Delete dialogs; Settings grouped as before, with Source sites shown as cards with switches. Fonts ship with the application.
- Select (Y), Dismiss (N), Move to Inbox, Undo and Restore on the vacancy page; decided Inbox roles stay on screen until reload; Apply (A) opens the employer's page and asks whether the application was submitted; Delete asks before removing a role for good.
- Inbox, Shortlist and Archive (Applied and Dismissed) tabs with their counts; the list sits beside the vacancy page, whose width can be dragged; J and K move through the list, unread roles are bold until opened, and the page shows where the role was found, its status, its actions and the listing text.
- The server answers the vacancy page: where the role was found, the original listing, its status, the actions of its stage with the apply address, and the listing text with its state; an expired listing is marked in the list too.
- `sifty import-v1` also brings the profiles that are not archived, their decisions (saved becomes Shortlist, rejected Dismissed with its reason), the confirmed applications and the read marks, and reports any difference between a vacancy's old status and its first profile's decision.
- The server keeps decisions per profile: Inbox, Shortlist, Applied and Dismissed lists with their counts, moves between them with Undo and Restore, a confirmed application recorded with its date, read marks, and permanent Delete outside Inbox that collection never brings back; merged vacancies keep the strongest decision.
- Cryptocurrency Jobs, Framework Ventures, a16z Frontier and the monthly Hacker News "Who is hiring?" thread are read too; a feed item titled "Role at Company" gives its title and company.
- Collection also skips the page of a vacancy on the Greenhouse board of a blocked company, as the lists already hid it.
- A source whose site does not answer shows "Site not answering"; "Timed out" is kept for a request that ran out of time.
- Settings → Exclusions: words and companies that hide vacancies everywhere, with "Would hide N roles" while typing; "Block company" on an Inbox row. Collection skips the page of an excluded vacancy, and removing an exclusion shows its vacancies at once. The import brings the old stop words and blocked companies.
- A new vacancy found without a description gets its text, company and location from its own page; a page that could not be read is tried again after 7 days, and a site that blocks reading marks the vacancy "Blocked by site".
- Any other site is read too: job postings described on its page, its feed, a Getro board, or links that look like vacancies; We Work Remotely and Remote3 are read through their feeds and web3.career through its vacancy links.
- A site that blocked Sifty is left alone for 24 hours even across a restart.
- Each source on the Sources page shows its last success with vacancies seen and new, or the error of its last run in words, or "No vacancies in 30 days"; sources failing three runs in a row are marked, and the header shows "N sources need attention".
- A role that moves from one applicant tracking system to another (same company and title) stays one vacancy; a board's name taken from its address no longer replaces a known company name.
- Vacancy texts no longer run words together where the source wrapped a space in bold or italics, and keep no empty bold or italic marks.
- Settings → Sources: add, switch off and remove sources, set automatic collection and its interval, and start a collection with "Collect jobs". Collection reads Greenhouse, Lever and Ashby boards and RSS or Atom feeds, shows its progress in the header, and new vacancies appear in the Inbox without reloading the page.
- The Inbox lists the stored vacancies, newest first, with company, title, location and publication date, and searches title, company, tags and text on the server (`/` focuses the search field).
- `sifty import-v1` imports the vacancies, the places they were seen, merged ids, removed addresses, the sources that still had vacancies and the time of the last collection from the previous version.
- The settings file holds the collection switch, the interval (15 minutes to 7 days) and the sources, and keeps its comments when the application changes it.
- `sifty serve` starts on an empty data folder without any setup and refuses a second copy on the same folder; opening it shows an empty Inbox with a hint to add sources; `sifty version` and `sifty config defaults`.
