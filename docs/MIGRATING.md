# Moving a machine to the repository's release and deploy

This is for a machine that released or deployed Sifty with its own private procedure. From now on the scripts in this repository are the only way to release and deploy, and a `git pull` of main brings every change to them.

## What changed

- The main branch is protected on GitHub. A change reaches it only through a pull request whose checks pass (`make check` and the match of the pinned web client with `api/openapi.yaml`). Nobody pushes to main.
- `make release` tags the current `origin/main`, pushes only the tag and makes the GitHub release with its notes. It no longer commits to main.
- `make release` then deploys with `scripts/deploy.sh`; `make rollback` returns to the previous build. A private copy of these steps is no longer used: delete it, so the two cannot drift apart.
- Only one person or session releases at a time.

## What to put on the machine

1. `git pull` on main in the checkout that releases.
2. Copy `release.local.example` to `release.local` and `deploy.local.example` to `deploy.local` and fill them in. Git ignores both, and nothing machine-specific goes anywhere else.
   - `release.local`: `releases_dir`, the folder that keeps the release builds and extensions; `repo_dir`, this checkout.
   - `deploy.local`: `host`, the ssh alias of the server machine; `dir`, the folder of Sifty there; `port`; `site`, the www name. The `backup_*` and `pull_dir` keys are needed only to render the files in `deploy/`, as `deploy/owner-steps.md` says.
3. Log in with `gh auth login`, so the release can push the tag and make the GitHub release.
4. Check the setup without changing anything: a script that misses a key stops and names it and its `.example` file.
