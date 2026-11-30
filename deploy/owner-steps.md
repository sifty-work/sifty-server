# Putting Sifty on the server machine

The values below come from `deploy.local` (copy `deploy.local.example`; git ignores it): `host` (the ssh alias of the VPS), `dir` (the folder of Sifty on the VPS), `port`, `site` (the www name), `key` (the path of the tunnel key on the Mac Mini) and `pub` (the tunnel's public key line). `<bare>` is `site` without its `www.`. Commands marked "repository" run in the main checkout of sifty-server; the others run where they say. Render a template with `bash scripts/deploy.sh render deploy/<file>`.

## The owner's steps

1. The backup archive. On the Mac Mini, with the application running or stopped:
   `sifty backup --data-dir <data folder> --out ~/sifty-backup.tar.gz`
   The archive holds no key: `secrets.env` is never in it and `sifty.yaml` refuses plain keys. Check it before sending, the command prints nothing when the archive is clean:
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
