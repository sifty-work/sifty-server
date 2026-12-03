# Moving a machine to the repository's release and deploy

This is for a machine that released or deployed Sifty with its own private procedure. From now on the scripts in this repository are the only way to release and deploy, and a `git pull` of main brings every change to them.

## What the machine needs

Go (the version in `go.mod`), Node and npm, python3, git, the GitHub CLI `gh`, ssh and scp, curl, shasum, tar, zip and unzip, and rsync.

## What changed

- The main branch is protected on GitHub. A change reaches it only through a pull request whose checks pass (`make check` and the match of the pinned web client with `api/openapi.yaml`). Nobody pushes to main, administrators included.
- `make release` tags the current `origin/main`, pushes only the tag and makes the GitHub release with its notes. It no longer commits to main.
- `make release` then deploys with `scripts/deploy.sh`; `make rollback` returns to the previous build.
- One release at a time, by the session the owner told to release. This is a convention, not a lock; `make release` refuses anyway when the checkout is not at `origin/main` or the tag exists.

## Steps

1. Compare the private copy of the old procedure with `scripts/release.sh`, `scripts/deploy.sh` and `scripts/switch.sh`. Bring any step they lack to the coordinator as a card, then delete the private copy, so the two cannot drift apart.
2. In the checkout that releases, drop a release commit the old procedure made and never pushed: `git status` and `git log origin/main..main` must show nothing; if they show such a commit, `git reset --hard origin/main`. Then `git pull` on main.
3. Copy `release.local.example` to `release.local` and `deploy.local.example` to `deploy.local` and fill them in. Git ignores both, and nothing machine-specific goes anywhere else.
   - `release.local`: `releases_dir`, the folder that keeps the release builds and extensions; `repo_dir`, this checkout; `extension_dir`, optional, the absolute folder (no `~`) Chrome loads the extension from, holding nothing but the extension, refreshed by each release (by default `~/Library/Application Support/Sifty Extension`).
   - `deploy.local`: `host`, the ssh alias of the server machine; `dir`, the folder of Sifty there; `port`; `site`, the www name. The `backup_*` and `pull_dir` keys are needed only to render the files in `deploy/`, as `deploy/owner-steps.md` says.
4. Give `host` an entry in `~/.ssh/config` with its user and key, so the scripts can connect without a prompt. Check it: `ssh -o BatchMode=yes <host> true` returns without asking anything.
5. Sign in to GitHub: `gh auth login`; check it with `gh auth status`.

A script that misses a key stops before it changes anything and names the key and its `.example` file.

## Checking the result

- `bash scripts/release.sh notes <version>` prints the notes the next release would have, without changing anything.
- After a release, `ssh <host> curl -fs http://127.0.0.1:<port>/api/version` shows the version that runs.

## Feature flags

A feature the user can see ships behind a flag that is off by default. Each flag's default and expiry date are in the code. The value for everyone and the accounts it is also on for are kept in the database and changed in Settings › Administration › Features. A `features:` map in `sifty.yaml` on the server wins over both and locks the switch there.

## Staging

`make staging [REF=<commit>]` runs a build of main, or of the commit given, on a fresh copy of the live data next to the live service, on the name `staging_site` and port `staging_port` of `deploy.local`; `make staging-stop` stops it and removes the copy. Its one-time setup on the server machine is in `deploy/owner-steps.md`, and `make staging` lists what of it is missing.
