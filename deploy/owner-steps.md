# Putting Sifty on the server machine

The values below come from `deploy.local` (copy `deploy.local.example`; git ignores it): `host` (the ssh alias of the VPS), `dir` (the folder of Sifty on the VPS), `port`, `site` (the www name), `backup_key` (the path of the backup key on the Mac Mini), `backup_pub` (the backup key's public line), `pull_dir` (the folder on the Mac Mini that keeps the pulled archives, outside any repository), `backup_recipient` (the age public key that encrypts each archive) and `backup_age_key` (the absolute path of the age private key on the Mac Mini). `<bare>` is `site` without its `www.`. Commands marked "repository" run in the main checkout of sifty-server; the others run where they say. Render a template with `bash scripts/deploy.sh render deploy/<file>`.

## The owner's steps

1. The age encryption key and the SSH backup key, and the agent that pulls the archive, on the Mac Mini.

   Install age:
   `brew install age`

   Generate the age key (prints only the public key line; the private key stays in the file):
   `mkdir -p ~/.config/sifty && age-keygen -o ~/.config/sifty/backup-age.key && chmod 600 ~/.config/sifty/backup-age.key`

   Put the printed `Public key: age1…` value into `deploy.local` as `backup_recipient=` and the absolute path `~/.config/sifty/backup-age.key` as `backup_age_key=`. Send only the public key line to the coordinator. Keep a second copy of the entire one-line private key in the owner's password manager (entry "Sifty backup key") or printed with physical documents; never give the private key to any agent, message or repository.

   Risk: losing both copies makes every archive unreadable (14 days on the VPS, 7 on the Mac Mini); the live database is unaffected. Making a new key makes the next archive readable again.

   Generate the SSH backup key (prints only the fingerprint; no agent session is given the file):
   `ssh-keygen -q -t ed25519 -N '' -C sifty-backup -f ~/.ssh/sifty-backup && chmod 600 ~/.ssh/sifty-backup`
   Put the one line of `~/.ssh/sifty-backup.pub` into `deploy.local` as `backup_pub=`, the absolute path `~/.ssh/sifty-backup` as `backup_key=` and the absolute path of the folder for the archives as `pull_dir=`. Send only the public line to the coordinator.

   After the coordinator has run the first backup on the VPS, pull once and check that an archive decrypts and lists the database:
   `launchctl kickstart gui/$(id -u)/local.sifty.backup`
   `age -d -i <backup_age_key> "$(ls -1 <pull_dir>/sifty-*.tar.gz.age | sort | tail -n 1)" | tar -tzf - | grep -x sifty.db`
   Then check the second copy of the age key: put it in a temporary file, run the same command with `-i <temporary file>` (it must print `sifty.db`), and delete the temporary file.
2. Sign-in with Google and GitHub (after the release that has it). Google: in Google Cloud Console make a project, configure the OAuth consent screen (external, the scopes `openid` and `email` only, the app's name Sifty), then Publish app so it is In production (a new app starts in Testing, where only listed test users can sign in; with only these two scopes no Google verification is needed), and create an OAuth client of type Web application with the authorised redirect URI `https://<site>/api/oauth/google/callback`. GitHub: Settings › Developer settings › OAuth Apps › New OAuth App, homepage `https://<site>`, callback `https://<site>/api/oauth/github/callback`, then generate a client secret. Put the four values into the server's credential store, one at a time, typing each at the prompt so it is never shown or kept in the shell's history: `systemd-ask-password -n "<NAME>:" | sudo systemd-creds encrypt --name=sifty.<NAME> - /etc/credstore.encrypted/sifty.<NAME>` for `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GITHUB_CLIENT_ID` and `GITHUB_CLIENT_SECRET` (the unit's `ImportCredential=sifty.*` hands them to the service, which drops the `sifty.` prefix), and restart: `ssh -t <host> 'sudo systemctl restart sifty'`. The sign-in page then shows the two buttons; to link your own account, sign in with your password and use Connect in the menu under your login.
3. Mail, after the release that has `sifty mail test`. The credential stays in the server's credential store and is never shown. Steps:

   **a. The provider account.** Create an account with a transactional mail provider. Add `<site>` as a sending domain and follow the provider's steps to verify it.

   **b. The DNS records.** At the domain registrar, keeping the existing MX record unchanged:
   - **SPF:** edit the existing TXT record at `@` to add the provider's `include:` before `-all`, for example `v=spf1 mx include:<provider-spf-value> ra=postmaster -all`. There must be one SPF record, not two.
   - **DKIM:** add the TXT record the provider shows, with its selector as host (without `.<site>` at the end if the registrar adds it automatically) and the long value pasted whole.
   - **DMARC:** unchanged.

   **c. MAIL_URL into the credential store** (one terminal per step; nothing is shown, nothing stays in history):
   `ssh -t <host> 'systemd-ask-password -n "MAIL_URL:" | sudo systemd-creds encrypt --name=sifty.MAIL_URL - /etc/credstore.encrypted/sifty.MAIL_URL'`
   At the prompt, paste: `smtps://<user>:<password>@<smtp-host>:465?from=<sender-address>`
   If `<user>` or `<password>` contains `/`, `?`, `#`, or `%`, percent-encode that character (`%2F`, `%3F`, `%23`, `%25`).
   Then restart: `ssh -t <host> 'sudo systemctl restart sifty'`

   **d. The test:**
   `ssh -t <host> 'sudo systemd-run --pipe --wait --quiet --uid=sifty -p ImportCredential=sifty.MAIL_URL <dir>/current/sifty mail test <address>'`
   It prints "Mail sent." or the error with the password masked. In Gmail, "Show original" should show SPF, DKIM and DMARC as PASS.

4. The account, before the release that requires sign-in. After the first install below; until the release with sign-in exists the command does not exist (the command asks for the password twice, at least 12 characters):
   `ssh -t <host> 'sudo -u sifty <dir>/current/sifty account add --data-dir <dir>/data <login>'`

## The coordinator's first install on the VPS

This first install makes an empty instance. To move an existing one, unpack its archive into `<dir>/data` as described in "How to restore" before the first deploy, leaving secrets.env out. The archive brings its own sifty.yaml; after unpacking, check it for local-model references: `ssh <host> 'sudo -u sifty grep -nE "cli-claude|cli-opencode|127.0.0.1:11434" <dir>/data/sifty.yaml'` must print nothing. If it prints anything, replace that providers/work block with the one written in step 2.

Before the first step: `ssh <host> true` must succeed. Ubuntu's sudo asks for a password throughout; each `ssh -t` command prompts for it once. The release to deploy must be one whose `sifty serve` knows `--site`.

1. The certificate. Once both names in DNS point to the VPS (skip if /etc/letsencrypt already holds the certificate from an old box):
   `ssh -t <host> 'sudo certbot certonly --nginx -d <bare> -d <site>'`
   Install age before the units are installed:
   `ssh -t <host> 'sudo apt install age'`

2. Render all configuration files locally, write the install script, and copy everything to the VPS (repository). The scp does not need a terminal:
   ```
   mkdir -p /tmp/sifty-install
   bash scripts/deploy.sh render deploy/sifty.service        > /tmp/sifty-install/sifty.service
   bash scripts/deploy.sh render deploy/sifty-backup.service > /tmp/sifty-install/sifty-backup.service
   bash scripts/deploy.sh render deploy/sifty-backup.timer   > /tmp/sifty-install/sifty-backup.timer
   bash scripts/deploy.sh render deploy/sudoers-sifty        > /tmp/sifty-install/sudoers-sifty
   visudo -cf /tmp/sifty-install/sudoers-sifty
   bash scripts/deploy.sh render deploy/nginx-site.conf      > /tmp/sifty-install/<bare>.conf
   cat > /tmp/sifty-install/sifty.yaml << 'EOF'
   providers:
     main:
       type: openai
       model: <model-name>
       endpoint: https://api.openai.com/v1
       cost: paid
       key_env: <PROVIDER>_API_KEY
   work:
     reading: main
   EOF
   cat > /tmp/sifty-install/logrotate-sifty << 'EOF'
   <dir>/data/logs/sifty.log {
       daily
       rotate 14
       copytruncate
       missingok
       notifempty
       su sifty sifty
   }
   EOF
   cat > /tmp/sifty-install/journald-retention.conf << 'EOF'
   [Journal]
   MaxRetentionSec=14day
   EOF
   cat > /tmp/sifty-install/install.sh << 'EOF'
   set -e
   sudo useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin sifty
   sudo usermod -aG sifty ubuntu
   sudo install -d -o ubuntu -g ubuntu -m 755 <dir> <dir>/releases
   sudo install -d -o sifty -g sifty -m 700 <dir>/data
   sudo install -d -o sifty -g sifty -m 750 <dir>/backups
   sudo install -m 644 ~/sifty-install/sifty.service /etc/systemd/system/sifty.service
   sudo install -m 644 ~/sifty-install/sifty-backup.service /etc/systemd/system/sifty-backup.service
   sudo install -m 644 ~/sifty-install/sifty-backup.timer /etc/systemd/system/sifty-backup.timer
   sudo install -m 644 ~/sifty-install/<bare>.conf /etc/nginx/sites-available/<bare>.conf
   sudo systemd-analyze verify /etc/systemd/system/sifty-backup.service /etc/systemd/system/sifty-backup.timer
   sudo systemctl daemon-reload
   sudo systemctl enable sifty
   sudo install -m 0440 -o root -g root ~/sifty-install/sudoers-sifty /etc/sudoers.d/sifty-deploy
   sudo -u sifty tee <dir>/data/sifty.yaml < ~/sifty-install/sifty.yaml
   sudo install -m 644 ~/sifty-install/logrotate-sifty /etc/logrotate.d/sifty
   sudo mkdir -p /etc/systemd/journald.conf.d
   sudo install -m 644 ~/sifty-install/journald-retention.conf /etc/systemd/journald.conf.d/retention.conf
   sudo systemctl restart systemd-journald
   rm -rf ~/sifty-install
   EOF
   ssh <host> 'mkdir -p ~/sifty-install'
   scp /tmp/sifty-install/* <host>:~/sifty-install/
   rm -rf /tmp/sifty-install
   ```
   The administrator turns on paid bulk work and sets a daily model limit in Settings when wanted.

3. The keys into the credential store. Keep one `ssh -t` per key so each has its own terminal:
   ```
   ssh -t <host> 'systemd-ask-password -n "GOOGLE_CLIENT_ID:" | sudo systemd-creds encrypt --name=sifty.GOOGLE_CLIENT_ID - /etc/credstore.encrypted/sifty.GOOGLE_CLIENT_ID'
   ssh -t <host> 'systemd-ask-password -n "GOOGLE_CLIENT_SECRET:" | sudo systemd-creds encrypt --name=sifty.GOOGLE_CLIENT_SECRET - /etc/credstore.encrypted/sifty.GOOGLE_CLIENT_SECRET'
   ssh -t <host> 'systemd-ask-password -n "GITHUB_CLIENT_ID:" | sudo systemd-creds encrypt --name=sifty.GITHUB_CLIENT_ID - /etc/credstore.encrypted/sifty.GITHUB_CLIENT_ID'
   ssh -t <host> 'systemd-ask-password -n "GITHUB_CLIENT_SECRET:" | sudo systemd-creds encrypt --name=sifty.GITHUB_CLIENT_SECRET - /etc/credstore.encrypted/sifty.GITHUB_CLIENT_SECRET'
   ```
   If a paid provider serves shared model work, add its key the same way:
   `ssh -t <host> 'systemd-ask-password -n "<PROVIDER>_API_KEY:" | sudo systemd-creds encrypt --name=sifty.<PROVIDER>_API_KEY - /etc/credstore.encrypted/sifty.<PROVIDER>_API_KEY'`

4. The install session. Substitute `<dir>` and `<bare>` with their actual values in `install.sh` before it was copied in step 2:
   `ssh -t <host> 'bash ~/sifty-install/install.sh'`
   sudo prompts for the ubuntu password once; the script removes `~/sifty-install` on its last line. Log out and back in so ubuntu picks up the sifty group, then confirm: `ssh <host> 'id'` shows `sifty` in the groups. Check that no key reached the settings file: `ssh <host> 'sudo -u sifty grep -i key <dir>/data/sifty.yaml'` prints nothing.

5. The first deploy (repository, on main at its tag):
   `make deploy`
   It prints the builds kept and that the release runs. Then verify the unit with its binary in place (expected to print nothing):
   `ssh -t <host> 'sudo systemd-analyze verify /etc/systemd/system/sifty.service'`

6. One deliberate failed deploy, before the site is enabled. Build a wrapper make that replaces the binary with a script that makes a database copy, adds a table and exits 1 (repository; substitute `<dir>` throughout with the actual path before pasting):
   ```
   git tag -a v9.9.9 -m probe
   mkdir -p /tmp/sifty-break
   cat > /tmp/sifty-break/make << 'WRAPPER'
   #!/bin/bash
   /usr/bin/make "$@"
   rc=$?
   for a in "$@"; do
     case "$a" in
       BINARY=*)
         b="${a#BINARY=}"
         cat > "$b" << 'PROBE'
   #!/bin/bash
   mkdir -p <dir>/data/backups
   cp -n <dir>/data/sifty.db <dir>/data/backups/sifty-20000101T000000Z-v0.db
   python3 -c "import sqlite3; c=sqlite3.connect('<dir>/data/sifty.db'); c.execute('CREATE TABLE IF NOT EXISTS restore_probe (id INTEGER PRIMARY KEY)'); c.commit()"
   exit 1
   PROBE
         chmod +x "$b"
         ;;
     esac
   done
   exit $rc
   WRAPPER
   chmod +x /tmp/sifty-break/make
   PATH=/tmp/sifty-break:$PATH make deploy
   ```
   Expected output includes "Restored the database copy <dir>/data/backups/sifty-20000101T000000Z-v0.db, made at 2000-01-01 00:00:00 UTC." and ends with "Deploy 9.9.9 failed: the new build did not answer; the previous build <version> runs again."
   Then check that the previous build answers and the restore_probe table is gone (read as sifty through sudo -u sifty):
   ```
   ssh <host> 'curl -s http://127.0.0.1:<port>/api/version'
   ssh <host> "sudo -u sifty python3 -c 'import sqlite3; c=sqlite3.connect(\"file:<dir>/data/sifty.db?mode=ro\", uri=True); print(c.execute(\"select count(*) from sqlite_master where name=?\", (\"restore_probe\",)).fetchone()[0])'"
   ```
   The second command prints 0. Clean up: `git tag -d v9.9.9 && rm -rf /tmp/sifty-break`

7. The nginx site, using the file installed in step 4. Test before enabling and remove the symlink if the test fails:
   `ssh -t <host> 'sudo ln -s /etc/nginx/sites-available/<bare>.conf /etc/nginx/sites-enabled/<bare>.conf && { sudo nginx -t || { sudo rm /etc/nginx/sites-enabled/<bare>.conf; exit 1; }; } && sudo systemctl reload nginx'`

8. Check the site from outside:
   - `curl -sI https://<site>/api/version` answers 200 with `Strict-Transport-Security`, `X-Content-Type-Options: nosniff` and `Content-Security-Policy: frame-ancestors 'none'`
   - `curl -sI http://<bare>/` and `curl -sI https://<bare>/` answer 301 to `https://<site>/`
   - After `ssh -t <host> 'sudo systemctl stop sifty'` the site answers "Sifty is not reachable right now. Try again in a minute."; start it again with `ssh -t <host> 'sudo systemctl start sifty'`

9. The daily backup, once the site runs. The units are already installed; enable the timer and run the service once:
   `ssh -t <host> 'sudo systemctl enable --now sifty-backup.timer && sudo systemctl start sifty-backup.service'`
   Check on the VPS: `ssh <host> 'ls -l <dir>/backups'` shows an archive `sifty-*.tar.gz.age` owned by sifty:sifty with mode 0640 and `latest.tar.gz.age` pointing at it. Check that the archive has the age header: `ssh <host> 'head -1 <dir>/backups/latest.tar.gz.age'` prints `age-encryption.org/v1`. Check the timer: `ssh <host> 'systemctl list-timers sifty-backup.timer'` shows the next run at 03:30 UTC. Allow the backup key on the VPS; it can only read the newest archive (repository):
   `bash scripts/deploy.sh render deploy/backup-key.line | ssh <host> 'cat >> ~/.ssh/authorized_keys'`
   If `authorized_keys` already holds a line for this backup key, replace that line instead of adding a second one: sshd uses the first line that matches the key.
   Install the agent, which pulls at 09:00 every day (repository):
   ```
   bash scripts/deploy.sh render deploy/backup-pull.plist > ~/Library/LaunchAgents/local.sifty.backup.plist
   launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.sifty.backup.plist
   ```
   The backup key line must be in `authorized_keys` before the agent's first pull. After the first pull, check that the archive decrypts and lists the database on the Mac Mini:
   `age -d -i <backup_age_key> "$(ls -1 <pull_dir>/sifty-*.tar.gz.age | sort | tail -n 1)" | tar -tzf - | grep -x sifty.db`

10. On the Mac Mini: `fdesetup status` says "FileVault is On." — FileVault protects the pulled archives at rest.

## How to restore

The archives are age-encrypted files in `<dir>/backups` on the VPS (the newest as `latest.tar.gz.age`, 14 days kept) and in `pull_dir` on the Mac Mini (7 kept). The private key to decrypt them is on the Mac Mini at `backup_age_key`. The `backups` folder inside the data folder holds copies of the settings and the database made by Sifty itself; it is not the archive folder. Enter the keys again if the restored instance needs them; the plain archive is never written to disk.

1. Stop the service: `ssh -t <host> 'sudo systemctl stop sifty'`
2. Move the data folder aside and make a fresh one:
   ```
   ssh -t <host> 'sudo mv <dir>/data <dir>/data.old'
   ssh -t <host> 'sudo install -d -o sifty -g sifty -m 700 <dir>/data'
   ```
3. Unpack the archive into the empty folder from the Mac Mini's copy (the plain archive is never written to disk):
   `age -d -i <backup_age_key> <pull_dir>/<archive> | ssh <host> 'sudo -u sifty tar -xzf - -C <dir>/data'`
   To use the VPS copy instead, stream it through the Mac Mini:
   `ssh <host> 'cat <dir>/backups/latest.tar.gz.age' | age -d -i <backup_age_key> | ssh <host> 'sudo -u sifty tar -xzf - -C <dir>/data'`
4. Start the service and check the version: `ssh -t <host> 'sudo systemctl start sifty' && ssh <host> 'curl -s http://127.0.0.1:<port>/api/version'`
5. When the site works as before, remove the old folder: `ssh -t <host> 'sudo rm -rf <dir>/data.old'`

## The staging stand, once

`make staging` runs a build of main on a fresh copy of the live data, next to the live service and never touching it: its own unit `sifty-staging`, folder `<dir>/staging`, port `staging_port` and name `staging_site` (both in `deploy.local`). It runs offline and with no credentials, so it collects nothing, calls no model, sends no mail and offers no Google or GitHub sign-in. It stops by itself after 24 hours; every stop, by itself or by `make staging-stop`, removes its copy of the data. `make staging` lists whatever of the steps below is missing.

1. DNS: an A (and AAAA) record of `staging_site` to the VPS.
2. The files, rendered locally and copied (repository):
   `for f in sifty-staging.service nginx-staging.conf sudoers-sifty; do bash scripts/deploy.sh render deploy/$f > /tmp/$f; done && scp /tmp/sifty-staging.service /tmp/nginx-staging.conf /tmp/sudoers-sifty <host>:/tmp/`
3. On the VPS (`ssh -t <host>`), substituting `<dir>` and `<staging_site>`:
   ```
   sudo install -d -o ubuntu -g sifty -m 0750 <dir>/staging
   sudo install -d -o sifty -g sifty -m 0700 <dir>/staging/data
   sudo install -m 0644 /tmp/sifty-staging.service /etc/systemd/system/sifty-staging.service && sudo systemctl daemon-reload
   sudo visudo -cf /tmp/sudoers-sifty && sudo install -m 0440 /tmp/sudoers-sifty /etc/sudoers.d/sifty
   sudo certbot certonly --nginx -d <staging_site>
   sudo htpasswd -c /etc/nginx/sifty-staging.htpasswd <a name of your choice>
   sudo install -m 0644 /tmp/nginx-staging.conf /etc/nginx/sites-available/sifty-staging && sudo ln -sf ../sites-available/sifty-staging /etc/nginx/sites-enabled/ && sudo nginx -t && sudo systemctl reload nginx
   ```
   The unit is not enabled: it starts only through `make staging`.
