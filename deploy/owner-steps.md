# Putting Sifty on the server machine

The values below come from `deploy.local` (copy `deploy.local.example`; git ignores it): `host` (the ssh alias of the VPS), `dir` (the folder of Sifty on the VPS), `port`, `site` (the www name), `key` (the path of the tunnel key on the Mac Mini), `pub` (the tunnel's public key line), `backup_key` (the path of the backup key on the Mac Mini), `backup_pub` (the backup key's public line) and `pull_dir` (the folder on the Mac Mini that keeps the pulled archives, outside any repository). `<bare>` is `site` without its `www.`. Commands marked "repository" run in the main checkout of sifty-server; the others run where they say. Render a template with `bash scripts/deploy.sh render deploy/<file>`.

## The owner's steps

1. The backup archive. On the Mac Mini, with the application running or stopped:
   `sifty backup --data-dir <data folder> --out ~/sifty-backup.tar.gz`
   The archive holds no key: the keys live in the server's credential store, outside the data folder, and `sifty.yaml` refuses plain keys. Check it before sending, the command prints nothing when the archive is clean:
   `tar -tzf ~/sifty-backup.tar.gz | grep -iE 'secrets|\.env|\.pem|id_'`
   Send it to the VPS:
   `scp ~/sifty-backup.tar.gz <host>:~/`
2. The tunnel key, on the Mac Mini. The command writes the key to a file and prints only the fingerprint; no one reads the private key, and no agent session is given the file:
   `ssh-keygen -q -t ed25519 -N '' -C sifty-tunnel -f ~/.ssh/sifty-tunnel && chmod 600 ~/.ssh/sifty-tunnel`
   Put the one line of `~/.ssh/sifty-tunnel.pub` into `deploy.local` as `pub=` and the absolute path `~/.ssh/sifty-tunnel` as `key=`. Send only the public line to the coordinator.
3. Allow the key on the VPS, restricted to the one forward (repository):
   `bash scripts/deploy.sh render deploy/authorized_keys.line | ssh <host> 'cat >> ~/.ssh/authorized_keys'`
4. The tunnel agent on the Mac Mini (repository). Ollama listens on `127.0.0.1:11434` there:
   `bash scripts/deploy.sh render deploy/tunnel.plist > ~/Library/LaunchAgents/local.sifty.tunnel.plist`
   `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.sifty.tunnel.plist`
   Check from the Mac Mini that the VPS sees Ollama: `ssh <host> curl -s http://127.0.0.1:11434/api/tags`
5. The account, before the release that requires sign-in. On the Mac Mini, for the instance on 8080, and on the VPS for the site (the command asks for the password twice, at least 12 characters):
   `sifty account add --data-dir <data folder> <login>`
   `ssh -t <host> '<dir>/current/sifty account add --data-dir <dir>/data <login>'`
   Run the second one after the first install below; until the release with sign-in exists the command does not exist.
6. The backup key and the agent that pulls the archive, on the Mac Mini. The command writes the key to a file and prints only the fingerprint; no one reads the private key, and no agent session is given the file:
   `ssh-keygen -q -t ed25519 -N '' -C sifty-backup -f ~/.ssh/sifty-backup && chmod 600 ~/.ssh/sifty-backup`
   Put the one line of `~/.ssh/sifty-backup.pub` into `deploy.local` as `backup_pub=`, the absolute path `~/.ssh/sifty-backup` as `backup_key=` and the absolute path of the folder for the archives as `pull_dir=`. Send only the public line to the coordinator.
   Allow the key on the VPS; it can only read the newest archive (repository):
   `bash scripts/deploy.sh render deploy/backup-key.line | ssh <host> 'cat >> ~/.ssh/authorized_keys'`
   Install the agent, which pulls at 09:00 every day (repository):
   `bash scripts/deploy.sh render deploy/backup-pull.plist > ~/Library/LaunchAgents/local.sifty.backup.plist`
   `launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.sifty.backup.plist`
   After the coordinator has run the first backup on the VPS, pull once and check that an archive lists the database:
   `launchctl kickstart gui/$(id -u)/local.sifty.backup`
   `tar -tzf "$(ls -1 <pull_dir>/sifty-*.tar.gz | sort | tail -n 1)" | grep -x sifty.db`
7. Sign-in with Google and GitHub (after the release that has it). Google: in Google Cloud Console make a project, configure the OAuth consent screen (external, the scopes `openid` and `email` only, the app's name Sifty), then Publish app so it is In production (a new app starts in Testing, where only listed test users can sign in; with only these two scopes no Google verification is needed), and create an OAuth client of type Web application with the authorised redirect URI `https://<site>/api/oauth/google/callback`. GitHub: Settings › Developer settings › OAuth Apps › New OAuth App, homepage `https://<site>`, callback `https://<site>/api/oauth/github/callback`, then generate a client secret. Put the four values into the server's credential store, one at a time, typing each at the prompt so it is never shown or kept in the shell's history: `systemd-ask-password -n "<NAME>:" | sudo systemd-creds encrypt --name=sifty.<NAME> - /etc/credstore.encrypted/sifty.<NAME>` for `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GITHUB_CLIENT_ID` and `GITHUB_CLIENT_SECRET` (the unit's `ImportCredential=sifty.*` hands them to the service, which drops the `sifty.` prefix), and restart: `ssh <host> 'sudo systemctl restart sifty'`. The sign-in page then shows the two buttons; to link your own account, sign in with your password and use Connect in the menu under your login.

## The coordinator's first install on the VPS

Before the first step: `ssh <host> 'sudo -n true'` must succeed (`make deploy` stops and starts the service through `sudo` without a terminal), and the release to deploy must be one whose `sifty serve` knows `--site` (the service file passes it; an older build would fail at start and be restarted every five seconds).

1. Both names in DNS point to the VPS. One certificate for both names; no package is installed and no other site's file is changed (certbot and its nginx plugin answer the challenge themselves):
   `ssh <host> 'sudo certbot certonly --nginx -d <bare> -d <site>'`
2. The folders and the data from the archive:
   `ssh <host> 'mkdir -p <dir>/releases <dir>/data && tar -xzf ~/sifty-backup.tar.gz -C <dir>/data'`
3. The settings of the VPS. Edit `<dir>/data/sifty.yaml` on the VPS: remove every provider of type `cli-claude` or `cli-opencode`, and set one local Ollama provider for every kind of work (take the model name from the Mac Mini's file):
   ```
   providers:
     mini:
       type: ollama
       model: <model name>
       endpoint: http://127.0.0.1:11434
       cost: local
   work:
     reading: mini
     shortlist_check: mini
     preparation: mini
     rewriting: mini
     facts: mini
   ```
   Check: `ssh <host> "grep -nE 'cli-claude|cli-opencode' <dir>/data/sifty.yaml"` prints nothing.
4. The unit (repository):
   `bash scripts/deploy.sh render deploy/sifty.service | ssh <host> 'sudo tee /etc/systemd/system/sifty.service >/dev/null'`
   `ssh <host> 'sudo systemd-analyze verify /etc/systemd/system/sifty.service'` (it may name the missing binary until the first deploy)
   `ssh <host> 'sudo systemctl daemon-reload && sudo systemctl enable sifty'`
5. The first deploy of the latest release (repository, on main at its tag):
   `make deploy`
   It prints the builds kept and that the release runs. Note the state of the database:
   `ssh <host> "python3 -c 'import sqlite3; c=sqlite3.connect(\"file:<dir>/data/sifty.db?mode=ro\", uri=True); print(c.execute(\"select count(*) from vacancy\").fetchone()[0], c.execute(\"pragma user_version\").fetchone()[0])'"`
6. One deliberate failed deploy, before the site is enabled. A tag that stays on this machine and a `make` that replaces the build by `exit 1` (repository):
   `git tag v9.9.9`
   `mkdir -p /tmp/sifty-break && printf '#!/bin/bash\n/usr/bin/make "$@"; rc=$?\nfor a in "$@"; do case "$a" in BINARY=*) printf "#!/bin/sh\\nexit 1\\n" > "${a#BINARY=}";; esac; done\nexit $rc\n' > /tmp/sifty-break/make && chmod +x /tmp/sifty-break/make`
   `PATH=/tmp/sifty-break:$PATH make deploy`
   Expected: "Deploy 9.9.9 failed: the new build did not answer; the previous build <version> runs again." Then check that the previous build answers and the database is as before step 5:
   `ssh <host> 'curl -s http://127.0.0.1:<port>/api/version'`
   `ssh <host> "python3 -c 'import sqlite3; c=sqlite3.connect(\"file:<dir>/data/sifty.db?mode=ro\", uri=True); print(c.execute(\"select count(*) from vacancy\").fetchone()[0], c.execute(\"pragma user_version\").fetchone()[0])'"`
   Clean up: `git tag -d v9.9.9 && rm -rf /tmp/sifty-break`
7. The site file, tested before nginx reloads, and taken out again when the test fails (repository):
   `bash scripts/deploy.sh render deploy/nginx-site.conf | ssh <host> 'sudo tee /etc/nginx/sites-available/<bare>.conf >/dev/null'`
   `ssh <host> 'sudo ln -s /etc/nginx/sites-available/<bare>.conf /etc/nginx/sites-enabled/<bare>.conf && (sudo nginx -t || (sudo rm /etc/nginx/sites-enabled/<bare>.conf; false)) && sudo systemctl reload nginx'`
8. Check the site from outside: `curl -sI https://<site>/api/version` answers 200 with `Strict-Transport-Security`, `curl -sI http://<bare>/` and `curl -sI https://<bare>/` answer 301 to `https://<site>/`; after `ssh <host> 'sudo systemctl stop sifty'` the site answers "Sifty is not reachable right now. Try again in a minute."; start it again with `sudo systemctl start sifty`.
9. The daily backup, once the site runs (repository). Render the two units, check them, enable the timer and run the service once:
   `bash scripts/deploy.sh render deploy/sifty-backup.service | ssh <host> 'sudo tee /etc/systemd/system/sifty-backup.service >/dev/null'`
   `bash scripts/deploy.sh render deploy/sifty-backup.timer | ssh <host> 'sudo tee /etc/systemd/system/sifty-backup.timer >/dev/null'`
   `ssh <host> 'sudo systemd-analyze verify /etc/systemd/system/sifty-backup.service /etc/systemd/system/sifty-backup.timer'`
   `ssh <host> 'sudo systemctl daemon-reload && sudo systemctl enable --now sifty-backup.timer && sudo systemctl start sifty-backup.service'`
   Check: `ssh <host> 'ls -l <dir>/backups && tar -tzf <dir>/backups/latest.tar.gz | grep -x sifty.db'` shows an archive, `latest.tar.gz` pointing at it, and the database in it; `ssh <host> 'systemctl list-timers sifty-backup.timer'` shows the next run at 03:30 UTC. The key line from the owner's step 6 must be in `authorized_keys` before the agent's first pull.

## How to restore

The archives are in `<dir>/backups` on the VPS (the newest as `latest.tar.gz`, 14 days kept) and in `pull_dir` on the Mac Mini (30 kept). The `backups` folder inside the data folder holds copies of the settings and the database made by Sifty itself; it is not the archive folder. The archive has no `secrets.env`; enter the keys again if the restored instance needs them.

1. Stop the service: `ssh <host> 'sudo systemctl stop sifty'`
2. Move the data folder aside: `ssh <host> 'mv <dir>/data <dir>/data.old && mkdir <dir>/data'`
3. Unpack the archive into the empty folder: `ssh <host> 'tar -xzf <dir>/backups/latest.tar.gz -C <dir>/data'`. To restore from the Mac Mini's copy instead, `scp <pull_dir>/<archive> <host>:~/restore.tar.gz` and unpack that file.
4. Start the service and check the version: `ssh <host> 'sudo systemctl start sifty && curl -s http://127.0.0.1:<port>/api/version'`
5. When the site works as before, remove the old folder: `ssh <host> 'rm -rf <dir>/data.old'`
