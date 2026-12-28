# Changelog

## Unreleased

- Speed up contact imports by reusing email and phone matches within each batch. Shared values still match the first person and stay out of crawler attribution.

## 0.5.1 - 2026-12-22

**Highlights:** With an empty archive path, Clawdex could read or change contacts in your configured repository. With both `--person` and `--all`, it could export everyone’s contact data. Clawdex now rejects both requests.

- Reject blank archive, account, input, query and date selectors before reading or writing contacts. Refuse to export everyone when both `--person` and `--all` are supplied.
- Keep installation commands and release tables within the mobile documentation page.
- Wait seven days before Dependabot proposes routine GitHub Actions updates.

## 0.5.0 - 2026-12-21

**Highlights:** Clawdex stops pushes to conflicting backup destinations, preserves local commits after a rejected push, and includes Go 1.27.5 security fixes.

- Stop before pushing if an explicit Git push URL could send contacts to a different backup destination than the one configured in Clawdex.
- Keep local history intact when a push is rejected. Push no longer retries through an automatic rebase.
- Replace settings atomically so a failed write cannot truncate the previous configuration.
- Use the configured backup when pushing an initialized archive for the first time. Remove a newly added origin if the push fails.
- Clear the saved Git remote when switching archives with `init DIR` or `config set repo_path`. Keep the selected archive’s existing backup metadata.
- Keep a contact’s original ID and recovered metadata when an import repairs damaged Markdown and updates the same contact. Stop repair if conflicting IDs cannot be distinguished.
- Prevent text and email queries containing digits from selecting an unrelated contact by phone when adding notes or editing people.
- Honor `--repo` and `CLAWDEX_REPO` in `init` and its preview when no directory is supplied.
- Reject invalid archive markers before initialization and check older relative archive paths against their saved backups before syncing.
- Ignore Git paths inherited from hooks and refuse to use a parent checkout for an incomplete archive.
- Preserve spaces in archive names and save absolute paths so changing the working directory cannot redirect an archive.
- Update CrawlKit to 0.19.1 and preserve symlink traversal in home-relative paths.
- Refresh Kong to 1.17.0, YAML to 3.0.6 and x/sys to 0.51.0. Update CI tools.
- Refresh the documentation viewer to Marked 18.4.2, highlight.js 11.13.0 and DOMPurify 3.5.2.
- Update CrawlKit to v0.17.3 for consistency with the crawler family.
- Run Linux Go tests and the CLI build and smoke check on one small Boat box in the `check-linux` Crabbox job.
- Check for Go module updates weekly and give new releases a seven-day cooldown before opening routine update pull requests.
- Batch main CodeQL analysis weekly while preserving PR and manual scans.

### Security

- Build with Go 1.27.5 to fix reachable standard-library vulnerabilities while retaining the Go 1.27.0 minimum.

## 0.4.2 - 2026-10-23

**Highlights:** Preserve concurrent contact and note writes, and keep distinct same-name imported contacts separate.

- Fixed concurrent note, person, and imported-person creation silently overwriting records, including on filesystems without hard links; damaged empty contacts remain repairable. Thanks @parth-garg01.
- Fixed Apple, Google, X, and Discord imports merging distinct same-name source contacts; name-only matching now respects existing source identities. Thanks @parth-garg01.
- Update CrawlKit to 0.17.2, aligning its declared toolchain with Go 1.27.3 while retaining the Go 1.27.0 minimum.

## 0.4.1 - 2026-10-20

**Highlights:** Rebuild with Go 1.27.3 to fix the reachable crypto/x509 certificate-validation vulnerability.

### Security

- Build with Go 1.27.3 to fix the reachable crypto/x509 certificate-validation vulnerability GO-2026-6809 while retaining the Go 1.27.0 minimum.

## 0.4.0 - 2026-10-20

**Highlights:** Patched Go security fixes, refreshed dependencies, and verified release-tag signatures; macOS 13 or newer is now required.

- Require macOS 13 Ventura or newer for official binaries, matching the Go 1.27 runtime minimum. macOS 12 users can keep using 0.3.1.
- Build with Go 1.27.2 to fix standard-library vulnerabilities while retaining the Go 1.27.0 minimum, update golangci-lint for the patched toolchain, and enable release-pipeline dry runs without publishing.
- Update CrawlKit to 0.17.1 and x/sys to 0.49.0 while retaining the Go 1.27.0 minimum and patched Go 1.27.2 build toolchain.
- Require release tags signed by the fleet release key before official builds and publication.

## 0.3.1 - 2026-09-22

**Highlights:** Safer vCard exports and contact-file access, with reliable Windows contact listings.

- Fixed avatar MIME metadata injecting extra vCard properties or corrupting PHOTO data URIs; exports validate media types and safely encode their parameters.
- Rejected symbolic links in person Markdown, repair backups, and generated indexes, preventing outside-file reads and writes while preserving ordinary contact repositories. Thanks @SebTardif.
- Fixed Windows contact listings failing on empty person directories by recognizing missing files consistently. Thanks @SebTardif.

## 0.3.0 - 2026-09-13

**Highlights:** Doctor now repairs damaged notes and keeps custom frontmatter intact; vCard exports and phone search are fixed.

- Repaired damaged and incomplete notes through Doctor and automatic note reads, preserving original backups and honoring dry-run and repair settings.
- Preserved custom person/note frontmatter during writes, persisted missing person identities through repair, and prevented repeated repairs from overwriting earlier backup originals.
- Fixed vCard exports combining all tags into one category and exceeding the 75-octet physical line limit on continuations.
- Fixed phone searches to match normalized numbers and stopped silently omitting unreadable person files from listings and imports.
- Fixed Google imports rejecting empty contact pages, and made Birdclaw/Discrawl source reads consistently read-only with literal database paths so dry runs cannot create missing archives.
- Fixed documentation navigation showing stale pages after rapid tab changes and restored links to section headings.
- Updated the YAML parser to the maintained YAML organization v3 release and refreshed documentation renderer dependencies, preserving Go 1.26.8 and the existing macOS baseline.
- Updated the documentation Markdown renderer to Marked 18.0.13 and CI site/repair tooling to Node 26, preserving Go 1.26.8 and the existing macOS baseline.

## 0.2.3 - 2026-09-11

- **Highlights:** Keep unpublished contacts safe when pulling from a configured backup remote.
- Fixed `git pull` discarding unpublished local commits when `git.remote` is configured; pulls now preserve local history and reject divergence instead of resetting the branch.
- Updated x/sys to 0.48.0, deadcode to 0.50.0, and govulncheck to 1.8.0 while retaining Go 1.26.8 and the existing macOS support baseline.

## 0.2.2 - 2026-09-07

- **Highlights:** Repair damaged contacts reliably on Windows and optionally skip large Apple thumbnails without interrupting contact imports.
- Fixed Windows contact repair backups failing on drive-letter paths; added native Windows CLI coverage for original-file preservation and repeat repairs. Thanks @SebTardif.
- Added `import apple --avatars --max-avatar-bytes N` to skip oversized incoming thumbnails with a warning while preserving existing avatars and continuing contact imports; the default remains unlimited, and dry runs apply the same filter. Thanks @SebTardif.
- Updated the Go 1.26 toolchain to 1.26.8 and gofumpt to 0.12.0 while preserving the existing macOS support baseline.

## 0.2.1 - 2026-09-06

0.2.0 was tagged by a failed automated run but never published as a GitHub Release; its assets and release notes ship as 0.2.1.

- **Highlights:** Import contacts from compatible local crawlers, with safer matching, local-only setup, and more reliable archive maintenance.
- Added `import contacts --from` for compatible crawler exports, including Telecrawl and Wacrawl, with per-source evidence, normalized phone deduplication, idempotent imports, and safeguards against name-only and cross-person joins. Thanks @joshp123.
- Made initialization local-only by default; backup remotes are configured explicitly. Thanks @TeodoroRodrigo.
- Streamed Apple contact export decoding without a total size ceiling, preserving large file and macOS imports and the existing 16 MiB NDJSON record limit. Thanks @SebTardif.
- Enforced the global `--dry-run` no-write contract across initialization, config, people, notes, imports, vCard export, Git helpers, doctor repairs, and automatic repair.
- Hardened avatar storage and vCard avatar reads against symlink escapes, and made avatar and vCard file replacement private and atomic.
- Capped manual avatar reads at 10 MiB while preserving oversized legacy avatar metadata and import protection during Doctor repair. Thanks @SebTardif.
- Fixed vCard export hanging on long salvaged names containing invalid UTF-8 bytes. Thanks @SebTardif.
- Fixed `note add` hanging on inaccessible notes paths and corrected duplicate filename suffixes without limiting note counts. Thanks @SebTardif.
- Stopped Google imports from looping on repeated pagination tokens, with a 500-page safety ceiling that preserves larger terminating imports. Thanks @SebTardif.
- Added a dedicated 20-second HTTP timeout for Google avatar downloads while preserving earlier caller cancellation. Thanks @SebTardif.
- Fixed Unicode-safe search snippets, live Discrawl WAL reads, unexpected person-directory errors, and tagged `go install` version reporting.
- Hardened documentation rendering and third-party asset loading, and preserved metadata in the generated LLM documentation index. Thanks @vincentkoc.
- Updated to Go 1.26.6 to resolve Go standard-library vulnerabilities GO-2026-5856, GO-2026-5026, GO-2026-5972, GO-2026-6090, and GO-2026-6218; refreshed Kong to 1.16.1, CrawlKit to 0.14.7, and x/sys to 0.47.0.
- Updated CI checks and tooling, including Checkout 7.0.1, Setup Go 7.0.0, and Setup Node 7.0.0, while preserving the Go 1.26.6 minimum.
- Simplified signed releases through the shared OpenClaw Go CLI workflow, with automated notarization, artifact verification, and Homebrew updates.
- Made release binaries reproducible across checkout and dependency-cache locations so the independent rebuild gate can verify them before publication.

## 0.1.0 - 2026-05-08

- Initial `clawdex` CLI with markdown-backed people, timestamped notes, search, timeline, Git helpers, vCard export, and repair for damaged frontmatter.
- Added Apple Contacts import on macOS, Google Contacts import through `gog`, Discord DM backfill through Discrawl, and X/Twitter DM backfill through Birdclaw.
- Added local avatar support with manual avatar commands, Apple and Google avatar backfill, avatar repair checks, and optional vCard `PHOTO` export.
- Added CI with lint, tests, 90% coverage enforcement, race tests, dependency checks, secret scanning, and GoReleaser snapshot validation.
- Added GoReleaser config and release workflow that publishes cross-platform binaries and dispatches the Homebrew tap formula updater.
