# Publishing the Sifty extension

1. Developer account: chrome.google.com/webstore/devconsole with the Google account that will be the public publisher; two-step verification on; accept the developer agreement; pay the one-time US$5 registration fee; verify the contact e-mail; set the publisher name; declare trader or non-trader status (EU).
2. New item: upload `sifty-extension-<version>.zip` as a draft; from the dashboard's Package tab copy the item id and the public key ("View public key") and send both to the Sifty developers; the next release carries the key, and from it on Sifty accepts only the store copy.
3. Store listing: paste the texts of `listing.md`; upload the icon, the screenshots and the promo tile from this folder; Privacy tab: single purpose, the permission justifications, "no remote code", the data-use certification, the privacy policy URL.
4. Distribution: visibility Unlisted (only people with the link); regions all.
5. Submit for review. Review takes from days to a few weeks; broad host permissions may get an in-depth review. A rejection names the policy; it is fixed and resubmitted.
6. After approval: install the store version from the Unlisted link first; only then update Sifty to the release that carries the store key (from that release the copy installed today stops working). Before removing the old unpacked copy, note which forms were already submitted (step 3 of their Application page says so): the store copy does not know those presses and would not refuse a second submit for them. Remove the old copy and check that Sifty finds the store copy.
7. Every later release: upload the new zip (its version is raised by the release) and submit it.
