# Sifty browser extension: privacy

The Sifty browser extension collects nothing for its author. It has no server of its own, no analytics, no third parties and no advertising, and it does not sell or share anything.

## What it reads

When you press the extension's button, or Auto-fill or Submit application in Sifty, it reads the fields of the open application form and the page's text. It sends them only to the Sifty server on your own computer (`127.0.0.1` or `localhost`, at an address you list in the extension's options).

## What it receives and does with it

It receives from that Sifty server the answers prepared for the form and, on Submit application, the CV you marked in Sifty. It puts them into the form in your browser.

## What leaves your computer

The extension itself sends nothing to anyone but the Sifty server on your computer. The form, with the answers and the CV, goes to the employer only when you press Submit application in Sifty; the extension then presses the form's submit button in your browser, once. Auto-fill and the toolbar button never submit a form, attach a file or tick a consent box.

## What it stores

It stores in your browser only the Sifty addresses you listed and, for each form you submitted through Sifty, the form's address with the time and outcome of the press, so that a form is not sent twice by accident; until the browser closes it also keeps which tab it is working in. It stores no answers, no CV and no page text.

## Remote code

The extension runs only the code in its package. It loads no code from the network.

## Contact

Questions and reports: https://github.com/sifty-works/sifty-server/issues
