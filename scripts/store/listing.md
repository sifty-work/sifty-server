# Chrome Web Store listing

## Name

Sifty

## Short description

Fills job application forms with the answers Sifty prepared for you, and submits one only when you press Submit application.

## Detailed description

Sifty (https://www.sifty.work) is a job search service: it gathers job postings, sorts them for you and drafts the answers for your applications. This extension is its hand in the browser: it fills the application form of a job posting with the answers Sifty prepared for that vacancy, and, only when you press Submit application in Sifty, sends the form.

What it does:

- Reads the form on the page you opened and asks Sifty for the answers: your own data, your saved questions and answers, and the answers Sifty drafted for this vacancy.
- Fills the fields and marks each one, so you can see what came from where and what is left for you.
- When you press Auto-fill or Submit application in Sifty, opens the posting's form page on a supported job board and fills it there.
- On Submit application, attaches the CV you marked in Sifty and presses the form's submit button once, only when every required field has a value and no answer is still waiting for your confirmation.

Supported job boards: Greenhouse, Ashby, Gem, Workable and Lever.

Privacy: the extension talks only to Sifty: https://www.sifty.work, where you are signed in, or Sifty on your own computer if you run it there. What it sends is kept with your account and used only to prepare your applications; it has no analytics and loads no remote code. The form, with your answers and your CV, goes to the employer only when you press Submit application in Sifty.

What it never does without your press:

- It never submits a form on its own: not on Auto-fill, not with the toolbar button.
- It never attaches a file and never ticks a consent box on Auto-fill or with the toolbar button; those are left to you.
- It never acts on a page you did not open or ask it to open.

To use it, sign in to your Sifty account at https://www.sifty.work in the same browser. If you run Sifty on your own computer instead, add its address (http://127.0.0.1 or http://localhost with its port) in the extension's options.

## Category

Productivity

## Single purpose

Fill and, on the user's press, submit job application forms with answers from the user's Sifty account

## Permission justifications

- `activeTab`: reads the form of the page the user opened when the user presses the toolbar button.
- `scripting`: runs the fill script in that tab, or in the tab Sifty opened at the user's request.
- `storage`: keeps the list of Sifty addresses, the time of each Submit application press (so a form is not sent twice by accident), and the user's answers to Equal Employment Opportunity fields (gender, race, ethnicity, disability, veteran status), which are stored only in the extension and are never sent to the server.
- `https://www.sifty.work/*`: talks to Sifty at its site, under the user's signed-in account, for the answers, the CV and the outcome.
- `http://127.0.0.1/*` and `http://localhost/*`: talks the same way to Sifty run on the user's own computer, when the user added its address in the options; nothing leaves the computer through these.
- Host permissions `https://boards.greenhouse.io/*`, `https://job-boards.greenhouse.io/*`, `https://boards.eu.greenhouse.io/*`, `https://job-boards.eu.greenhouse.io/*`, `https://jobs.ashbyhq.com/*`, `https://jobs.gem.com/*`, `https://apply.workable.com/*` and `https://jobs.lever.co/*`: the application systems (Greenhouse, Ashby, Gem, Workable, Lever) whose forms Sifty reads; the extension opens and fills their application page when the user presses Auto-fill or Submit application in Sifty.
- `externally_connectable` (`https://www.sifty.work/*`, `http://127.0.0.1/*`, `http://localhost/*`): only Sifty's pages, on its site or on the user's own computer, can ask the extension to open, fill or submit.

## Remote code

No. The extension runs only the code in its package.

## Data use

Personally identifiable information and website content (the form's fields, the page's text and the CV) pass only between the open form and Sifty, at its site under the user's account or on the user's own computer, for the single purpose. They are not sold, not used or transferred for purposes unrelated to the single purpose, and not used to determine creditworthiness or for lending.

## Privacy policy URL

https://www.sifty.work/privacy.html
