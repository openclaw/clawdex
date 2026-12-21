# Git Sync

Your contacts data repo is just a Git repo. Clawdex doesn't run a sync
daemon, doesn't talk to a clawdex.sh server, and doesn't store anything
about you remotely. Backup and multi-device sync are 100% Git.

Contacts stay local by default. For backup and multi-device sync, use a
*private* GitHub repo:

```text
https://github.com/your-account/backup-clawdex.git
```

Set a remote after initialization with this command.

```bash
clawdex config set git.remote https://github.com/your-account/backup-clawdex.git
```

## `clawdex git` commands

All four commands run *inside the data repo*, not the clawdex source repo.
Clawdex clears repository-local Git variables inherited from hooks,
including `GIT_DIR`, `GIT_WORK_TREE` and command-line Git configuration.

Status, commit and its preview require the archive’s own Git checkout.

### Status

```bash
clawdex git status
```

Runs `git -C <repo> status --short --branch`. Git failures return a nonzero
exit code. Use this before committing to see what an import or edit changed.

### Commit

```bash
clawdex git commit
clawdex git commit -m "sync: import google contacts"
```

Stages everything modified under the data repo and commits with the
provided message. The default message is
`sync: update clawdex contacts`. Returns whether a commit was actually
created — if there were no changes, `committed: false`.

### Pull

```bash
clawdex git pull
```

Pulls from the configured remote on the configured branch using fast-forward-only
updates. Unpublished local commits are preserved. If local and remote history
have diverged, the command fails without resetting the local branch; reconcile
the histories with Git before retrying. When reusing an inherited origin,
configure `remote.origin.fetch` to track the backup branch. Without a
fetch refspec Git can download HEAD and leave the tracking branch stale.

### Push

```bash
clawdex git push
```

Pushes the configured branch. `config set git.remote URL` changes the app
settings only. Use `clawdex init DIR --remote URL` to update an existing
origin explicitly. Its preview shows the selected settings. Clawdex checks
the resulting Git URLs when it applies the change and restores the previous
origin if those checks fail.

Keep `origin` as a single remote. A Git remote group named `origin` can
send a push to several repositories, so Clawdex refuses to use that group.

If the initialized archive has no origin, the first push adds it and sets
the upstream. A failed first push removes that new origin. Clearing the
app setting leaves existing Git remotes alone. A push never retargets an
existing origin. If Git rejects a push, inspect both branches and reconcile
them before retrying. Local history stays intact.
When you select a different archive with `--repo` or `CLAWDEX_REPO`, Git
uses that archive’s own origin.

If `git.remote` is set, Clawdex checks for multiple `remote.origin.url` values
and conflicting or additional `remote.origin.pushurl` values before applying
the remote or pushing. For an origin defined entirely outside the archive,
remove empty URL entries so Git versions agree on the destination.
Clawdex rejects conflicting push rewrites unless a matching explicit push
URL overrides them. Normal `insteadOf` rewrites
work for both fetch and push. Linked worktrees share a Git remote,
so you cannot set a separate backup on a
linked worktree of your default archive. Check `git remote get-url --push --all origin`
in the archive before choosing a destination.

## Choosing a remote

Anything Git-hostable works:

- **Private GitHub repo** — recommended; integrates with GitHub Mobile if
  you want to read your notes on a phone.
- **Self-hosted** — Forgejo, Gitea, sourcehut, a bare repo over SSH.
- **Local-only** — leave `git.remote` unset and omit the Git `origin` remote.
  If `origin` exists, Clawdex can pull from it or push to it even when
  `git.remote` is empty.

Whatever you pick, **the remote should be private**. The data is plain
markdown — names, phone numbers, emails, conversation snippets. Treat it
like a journal.

## Multi-device

The flow on a second machine is the same as on the first:

```bash
brew install openclaw/tap/clawdex
git clone https://github.com/your-account/backup-clawdex.git ~/.clawdex/contacts
clawdex config set repo_path ~/.clawdex/contacts
clawdex config set git.remote https://github.com/your-account/backup-clawdex.git
clawdex git pull
clawdex doctor
```

Day-to-day:

```bash
clawdex git pull
# ... edit, import, add notes ...
clawdex git commit -m "sync: ..."
clawdex git push
```

Conflicts are normal Git conflicts. Markdown frontmatter merges
predictably; if a frontmatter merge ends up malformed, run
[`clawdex doctor --repair`](doctor.md) to salvage it.

## Encryption

vanilla `clawdex git` does **not** encrypt the repo. The data lives as
plaintext markdown both locally and on the remote. If you need encryption
at rest:

- Use a private remote you trust.
- Or layer `git-crypt` / `age` over the data repo manually.
- Or back up encrypted snapshots out-of-band, alongside Git.

## Related pages

- [Quickstart](quickstart.md), [Config](config.md)
- [Markdown Storage](markdown-storage.md)
