# clawdex

![clawdex banner](docs/assets/readme-banner.jpg)

Clawdex stores contacts and notes as Markdown in a separate Git repository.
Your files stay local unless you push them to a remote you control.

## Setup

Official macOS binaries require macOS 13 Ventura or newer.

Install from Homebrew:

```bash
brew install openclaw/tap/clawdex
```

Or build locally:

```bash
GOTOOLCHAIN=go1.27.5+auto go install github.com/openclaw/clawdex/cmd/clawdex@latest
```

```bash
clawdex init ~/.clawdex/contacts
```

For Git backup, create a private repository and pass its URL during initialization.

```bash
clawdex init ~/.clawdex/contacts --remote https://github.com/your-account/backup-clawdex.git
```

`init` creates a data repo:

```text
clawdex.toml
people/
index/
.clawdex/repairs/
```

Config is stored at `~/.clawdex/config.toml` by default. `--repo DIR` or
`CLAWDEX_REPO=DIR` overrides the configured contacts repo for one run. Omit optional selectors
to use defaults. Blank paths, accounts, filters and dates are rejected.
For vCard export, choose either `--all` or `--person QUERY`.

## Examples

```bash
clawdex person add "Sally O'Malley" --email sally@example.com --tag friend
clawdex note add sally --kind dm --source whatsapp --text "Follow up about dinner"
clawdex person list
clawdex person show sally
clawdex person avatar set sally ~/Pictures/sally.jpg
clawdex person avatar show sally --path
clawdex timeline sally
clawdex search dinner
clawdex export vcard --all --include-avatars -o contacts.vcf
clawdex git status
clawdex git commit -m "sync: update contacts"
clawdex git push  # requires a configured remote
```

## Imports And Sync Safety

Apple and Google imports write only to the local markdown data repo.

```bash
clawdex import apple --dry-run
clawdex import apple --avatars
clawdex import google --account you@example.com --dry-run
clawdex import google --account you@example.com --avatars --dry-run
clawdex import birdclaw --min-messages 4 --dry-run
clawdex import discrawl --min-messages 4 --dry-run
```

Apple direct import uses macOS `Contacts.framework` through a temporary Swift
helper. macOS grants Contacts access to that helper/toolchain identity, not to a
stable `clawdex` identity, so permission continuity is not guaranteed. Use
`--input` for deterministic imports. Linux builds still support markdown,
notes, search, Git, Google via `gog`, and vCard export.

Avatar imports are opt-in with `--avatars`. Apple reads thumbnails from
Contacts.framework. Google uses `gog contacts raw --person-fields photos`,
fetches the selected photo URL bytes, then stores thumbnails as local files
under each person directory and records only metadata in `person.md`. Manual
avatars are not overwritten by Apple/Google imports.

Birdclaw and Discrawl DM imports read local archives only. They import DM
conversations with more than `--min-messages` messages, add source-specific
tags, and store stable pointers under `accounts.x` or `accounts.discord`.

`sync apple` and `sync google` are preview-only placeholders for now. Remote
address-book writes need a conflict report before they become active. Notes stay
local-only and are never written to Apple or Google.

## Markdown Repair

People and note files use YAML frontmatter plus a Markdown body. `clawdex`
parses strictly first, then does best-effort repair when frontmatter is damaged:

- salvage known scalar keys such as `id`, `name`, `created_at`, and note fields
- infer missing IDs and timestamps
- preserve the Markdown body
- copy the original file under `.clawdex/repairs/`
- append damaged metadata to the body under `Recovered metadata`
- warn about missing or stale avatar files and repair avatar metadata when the
  image still exists

Preview repairs:

```bash
clawdex doctor --repair --dry-run
```

Apply repairs:

```bash
clawdex doctor --repair
```

## Storage

```text
people/
  sally-o-malley/
    person.md
    avatars/
      avatar.jpg
    notes/
      2026-05-08T09-15-00Z-dm.md
    attachments/
index/
  emails.json
  phones.json
  handles.json
```

The `index/*.json` files are derived and rebuildable. Markdown is canonical.

## Development

With [Crabbox configured for Boat](https://github.com/openclaw/crabbox/blob/main/docs/providers/ascii-box.md),
run the Go tests, build the CLI, and check its version on one small Boat box
(2 vCPUs and 4 GB of RAM):

```bash
crabbox job run check-linux
```

Use a runner with Go available. The job releases the lease after the check.
CI also covers race detection, coverage, Windows, and release snapshots.

## Releases

Official releases use the shared OpenClaw Go CLI workflow. It freezes a green
protected-branch commit, verifies its fleet-signed annotated version tag, builds the six
native archives, and signs and notarizes Darwin binaries as
`org.openclaw.clawdex` with the OpenClaw Foundation identity. Independent
macOS verifiers and a separate non-Darwin rebuild check the staged artifacts
before publication. The workflow verifies the published bytes, updates
`openclaw/tap`, and opens an Unreleased closeout PR.

Release checklist: [`docs/RELEASING.md`](docs/RELEASING.md).
