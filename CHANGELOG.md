# Changelog

All notable changes to MediaWiki MCP Server are documented here.

## [Unreleased]

### Added
- **Agents can report a missing tool, if you have turned analytics on.** With `MEDIAWIKI_ANALYTICS=1`, the server lists one extra tool, `get_more_tools`, for when no other tool fits the request. The server instructions ask agents to call it even when they can work around the gap. A call sends the agent's description of what was missing to PostHog. **This is new for anyone who already set the variable:** the description is free text, so it can mention a page title, a wiki address or a person, which no event could before. Email addresses and phone numbers are removed first. Without the variable nothing changes. See "Usage analytics" in the README.
- **A failed call says what kind of failure it was, if you have turned analytics on.** With `MEDIAWIKI_ANALYTICS=1`, a failed tool call now also sends `error_code`, such as `NOT_FOUND_PAGE`, `AUTH_PERMISSION_DENIED`, `API_SERVER_ERROR` or `NETWORK_TIMEOUT`, and the matching PostHog error type. Before, every failure looked the same. The code always comes from a fixed list. Error text is still never sent, and neither is an error code the wiki or one of its extensions made up. What the tools answer has not changed.

### Fixed
- **`mediawiki_check_links` keeps to its `timeout` when a host name does not resolve.** The limit started only after the name was looked up, so a link whose name servers do not answer took 30 seconds whatever limit was set. It now counts from the start of each link's check, and such a link is reported as broken once the limit is reached.
- A link or file download that redirects to a host name that does not resolve now says so. A download reported a private network instead.
- **`mediawiki_get_images` lists images whose details it cannot fetch.** When the second request, for links and sizes, failed, those images were left out, so a page could look as if it had none. They are now listed by title only.

### Security
- **The link checker judges a redirect by where it leads.** It checked the address the redirect came from instead, so a public page could redirect `mediawiki_check_links` towards a private network and only the check at connection time stopped it. That second check blocked private addresses all along, so none could be reached. The link checker and the file download now share one redirect check.

## [1.37.0] - 2026-12-21

### Added
- **Opt-in usage analytics.** Nothing is sent unless you set `MEDIAWIKI_ANALYTICS=1`. With it on, each tool call sends the tool name, timing, success or failure, result count, client and server version, and a random install ID to PostHog (EU region). Search terms, page titles, wiki addresses, results, page text and error text are never sent. `MEDIAWIKI_NO_ANALYTICS=1` or `DO_NOT_TRACK=1` always wins. See "Usage analytics" in the README.

### Fixed
- **The Docker image reports its version.** `/health` and the MCP handshake said `dev` in every image; they now give the release version.

### Security
- `golang.org/x/net` 0.63.0 to 0.64.0, which fixes GO-2026-7052 (excessive CPU use in `ReverseProxy` when forwarding many trailers).

### Changed
- Dependency bumps (#174): `github.com/modelcontextprotocol/go-sdk` 1.9.0 to 1.9.1, which accepts integer arguments written as `3.0` or `1e2` again, and `golang.org/x/text` 0.44.0 to 0.45.0.

## [1.36.3] - 2026-12-10

### Fixed
- **Tool annotations state `false` instead of omitting it.** `destructiveHint` and `openWorldHint` were sent only when true, and an omitted hint means true under the MCP spec, so a false value could never reach a client. Every tool now sends `openWorldHint`, and every write tool sends `destructiveHint`, with the real value. The advertised values are unchanged today (every tool is open-world and every write tool is destructive); the fix stops a future additive or local tool from being mislabelled.
- **`mediawiki_manage_categories` is marked idempotent.** Categories are a set: repeating a call finds nothing to add or remove and makes no edit.

### Changed
- Dependency bumps: `github.com/modelcontextprotocol/go-sdk` 1.8.0 to 1.9.0 (#163), `golang.org/x/text` (#157), and the go-dependencies group, which moves OpenTelemetry from 1.47 to 1.48 (#169).

## [1.36.2] - 2026-11-14

### Fixed
- **Search finds words in page bodies on wikis without CirrusSearch** (#151, thanks @jamespo). The search request did not set `srwhat`, and without it MediaWiki's built-in database search backends fall back to a title-only search. `mediawiki_search`, `mediawiki_search_and_read` and the similarity lookups therefore missed words that appear only in page text, even though `Special:Search` on the same wiki found them. The request now sends `srwhat=text`. CirrusSearch already treats `text` as its default, so wikis that use it see no change.

### Security
- **The Docker image carries current CA certificates** (#152). The eMudhra intermediate CA keys leaked on 19-10-2026, and Alpine published `ca-certificates` 20261020-r0 the next day. An image keeps the certificates it was built with, and the build cache was reusing the certificate install step across builds. That step now runs on every build, and the runtime base moves from `alpine:3.20`, which is past end of life, to `alpine:3.24`.

## [1.36.1] - 2026-11-07

### Fixed
- **Bot-password login no longer fails with `NeedToken` on wikis that reject a POSTed login token** (#145, thanks @kaush). Some MediaWiki installations hand out a login token for a POSTed `meta=tokens` query and then reject that same token at `action=login`, so a correct bot password still failed. The login token is now requested with GET, which is how the MediaWiki API docs fetch it. The `action=login` call that carries the credentials stays a POST with the password in the body, and a test fails if `lgpassword` ever appears in a URL. All other API calls are unchanged. Verified live against the Tieto wiki: login, six read tools, and `edit_page`, `find_replace` and `manage_categories` behave exactly as on 1.36.0.
- **The bot-username hint only appears on credential failures.** It used to be appended to every login error, including `NeedToken`, which sent users looking for a username problem they didn't have. It now shows only for `Failed`, `WrongPass` and `WrongBotPass`, and no longer flags usernames already in the `User@BotName` form.

### Changed
- TIETO_SETUP.md points the Tieto setup at `wiki.360online.com` (#144).

## [1.36.0] - 2026-10-15

### Fixed
- **Non-ASCII page titles are no longer mangled by title normalization** (#137, thanks @ilfat12). `normalizePageTitle` capitalized the first letter with `strings.ToUpper(string(title[0]))`, which slices the first *byte* of the string: for a multi-byte UTF-8 title such as `Заглавная страница` that leading byte (`0xD0`) turned into the standalone character `Ð` and left an orphaned continuation byte behind, so the corrupted title reached the API and `mediawiki_get_page`, `mediawiki_get_page_info`, `mediawiki_resolve_title`, `mediawiki_get_page_sections`, `mediawiki_get_page_images`, `mediawiki_get_related_pages` and `mediawiki_get_pages_batch` failed with "no revisions found for page". Capitalization now decodes the first rune (`utf8.DecodeRuneInString`) and uppercases it, which also gives correct Unicode casing for non-ASCII first letters (`école` → `École`, `заглавная страница` → `Заглавная страница`). Pure-ASCII titles and the namespace-prefix path behave exactly as before; `mediawiki_search` and `mediawiki_list_pages` never normalized the title and were never affected.
- **Stale page cache after a successful edit** (#138, thanks @ilfat12). `Client.EditPage` never dropped the per-title caches (`page_content:`, `page:`, `sections:`, `page_info:`), so a read following an edit in the same session returned the pre-edit revision — and the new edit preview diffed against that stale snapshot, reporting phantom changes for content that had just been saved (live-reproduced as `preview → apply → preview` showing "would change" on an unchanged page). A successful edit now invalidates every cached read of the page under both the requested and the normalized title; failed edits (CAPTCHA, conflict) invalidate nothing, since the wiki is unchanged.

### Changed
- **BREAKING: `mediawiki_edit_page` now defaults to a dry run** (#138, thanks @ilfat12). Pass `preview=false` to save. The tool gains the same tri-state `preview` parameter as every other write tool: omitted means preview — the current revision is fetched over the read path (no CSRF token is consumed, nothing is saved) and the result carries `preview=true`, `new_page` for a would-be creation, and a per-line `changes` diff reusing the find/replace `TextChange` shape (`before` alone = removed line, `after` alone = added line, a modified line appears as its removal followed by its addition). Set `preview=false` to apply the edit. Section edits diff against the targeted section's current content, since diffing a section against the whole page would flag every untouched line as changed. **Behavior change for existing callers of `Client.EditPage`**: an omitted flag no longer saves; pass `preview=false` explicitly. All internal callers were audited and keep saving exactly as before — the find/replace and category-commit paths pass an explicit `preview=false` at their commit step, and the `wiki edit`/`publish` CLI submits with `preview=false` because it already has its own `--dry-run` flag at the client boundary. The diff is prefix/suffix-trimmed and LCS-based, with a positional fallback that caps memory on wholesale rewrites of very large pages.

## [1.35.0] - 2026-10-07

### Added
- **Page URL in search results** (#98, thanks @strk). `SearchHit` gains a `url` field built from the wiki's `ArticlePath` via siteinfo, falling back to the universal `index.php?title=` form when siteinfo is unavailable. Siteinfo is cached, so a search costs at most one extra API call. `wiki search` shows a `URL` column, `wiki search-read` prints the URL alongside each other hit, and JSON output carries `url` (omitted when empty).

### Fixed
- **Clearer error when a bot-password login fails because the username lacks the bot name** (#132). The wiki answers that mistake with a generic "The supplied credentials could not be authenticated."; the error now also says to use the full login name from Special:BotPasswords, `WikiUser@BotName` or `name@example.com#BotName`. Shown only when the username has no `#`. TIETO_SETUP.md and SETUP.md troubleshooting updated, plus a Windows SmartScreen entry.

## [1.34.0] - 2026-07-22

### Added
- **Edit conflict detection via `base_timestamp`.** `EditPageArgs` gains a `base_timestamp` field, sent to MediaWiki as `basetimestamp`: when set, an edit is rejected with `editconflict` if the page changed since that revision, instead of silently overwriting the other author's edit. `wiki edit -i` now sets it automatically from the fetched revision — an interactive session lasts minutes, so this is where concurrent overwrites actually bite. On conflict the CLI keeps the buffer and prints recovery steps. The MCP `mediawiki_edit_page` tool exposes the field as an optional parameter.
- **`wiki edit -i` / `--interactive` flag.** Opens the current page content in `$VISUAL` (or `$EDITOR` if `$VISUAL` is unset) and submits the saved buffer as the new content. Replaces the shell idiom `wiki page $P > tmp && vi tmp && wiki edit $P < tmp` (the one @strk reported doing "way too often" in #75). Behavior: empty buffer or unchanged buffer skips the edit; a unified diff of the changes is shown and a `[y/N]` confirmation is required before submitting (declining keeps the buffer); `--dry-run` shows the diff and skips submission, printing a `--file` hint for later submission; submission failure preserves the temp file and prints its path; CAPTCHA retry mirrors the non-interactive flow (max 3 attempts, empty answer gives up). `-i` is mutually exclusive with `--content`, `--file`, piped stdin, `--json`, and `--section` (interactive mode edits the full page). Attaches `/dev/tty` to the child editor so the flow works even when the CLI's own stdin/stdout are piped.

### Changed
- **`wiki page` header is now suppressed when stdout is not a terminal.** `wiki page $P > tmp` previously emitted a `# Title [rev:N timestamp]` header that ended up re-injected into the page on the next `wiki edit $P < tmp`. Now the header is human-only: same `os.ModeCharDevice` idiom the CLI already uses for stdin in `readStdin`. `--quiet` and `--json` keep their existing contracts; interactive reads keep the header. Companion fix to #75.

## [1.33.0] - 2026-07-13

*Stamped retroactively: this release shipped without a CHANGELOG entry.*

### Added
- **`wiki --version` flag** and agent-friendly CLI hardening: typed exit codes fixed, `wiki edit` guarded (#91).

### Changed
- Dependency bumps: anthropic-sdk-go and the go-dependencies group (#88, #89).
- file_health regression fix + refreshed deslop baseline (#87).

## [1.32.1] - 2026-06-26

### Fixed
- **Reported server version no longer drifts from the release tag.** `ServerVersion` was a hand-maintained constant stuck at `1.28.1` through the 1.29–1.32 releases, so the value surfaced in MCP server registration, the `/health` and `/status` endpoints, and startup logs was wrong. It is now a build-time variable injected from the git tag via `-ldflags "-X main.ServerVersion=<version>"` (release workflow and Makefile), defaulting to `dev` for plain `go build`.

## [1.32.0] - 2026-06-25

### Added
- **`mediawiki_upload_file` now accepts base64 `file_data` over MCP.** Agents that already hold a file's bytes can base64-encode them and pass `file_data` directly, instead of standing up a local HTTP server for the `file_url` path (which the SSRF guard correctly blocks for private/internal addresses). The byte-upload path already existed internally for the `wiki` CLI; this exposes it on the MCP tool surface. `file_data` uploads bytes directly and never triggers a server-side fetch, so the allowlist/SSRF gates do not apply to that path. `file_data` and `file_url` are mutually exclusive. Decoded size is capped at 100 MiB by default (matching MediaWiki's default `$wgMaxUploadSize`), adjustable via the new `MEDIAWIKI_MAX_UPLOAD_DATA_BYTES` env var. Resolves #84 (thanks to @vansanper for the report).
- **`wiki` CLI `--verbose` / `-v` flag.** Lowers the logger level from `Warn` to `Debug`, making existing debug/info log lines visible. Also adds new `Debug` log lines showing the API action, URL, and attempt count before each request, plus response status and redacted body preview (token fields like `logintoken`/`csrftoken` are replaced with `[REDACTED]`). Thanks to @strk for the feature.
- **Interactive CAPTCHA prompting for `edit` and `publish` CLI commands.** When a CAPTCHA is required, the CLI now prompts interactively via `/dev/tty` (or stdin as fallback) for the answer and retries the request. Plain-text non-interactive mode (CI/piped stdin) exits with a hint instead of looping infinitely. Thanks to @strk for the implementation.

### Changed
- `make build` and `make install` now also build and install the `wiki` CLI binary via `go install ./cmd/wiki/`. The local build target produces `wiki-cli` to avoid collision with the `wiki/` package directory.

### Fixed
- **Stale session cookies no longer cause login failures.** When a cached session (loaded via `RestoreSession`) has expired cookies, `checkExistingSession()` correctly fails, but the stale cookies remained in the jar. The subsequent login token request ran with those stale cookies, causing "Unable to continue login. Your session most likely timed out." from the wiki. The fix calls `resetCookies()` when `checkExistingSession()` returns false, so the login flow starts with a clean jar. Thanks to @strk for the fix.
- **`wiki edit` no longer reports a false success when an edit is blocked.** The MediaWiki edit API returns `result: "Failure"` inside a `200 OK` body when a CAPTCHA (ConfirmEdit) or AbuseFilter blocks the edit. The CLI previously checked only the new-page flag and printed `Edited <page> (rev: 0)`. It now prints `Failed to edit <page>: <reason>`, and the client surfaces the CAPTCHA type and `info` reason in the message (e.g. `Edit failed: Failure (CAPTCHA: simple)`). The MCP path already exposed `success: false` via structured content; this fixes the human-readable CLI surface. Thanks to @strk for the fix.

## [1.31.0] - 2026-05-14

### Added
- **`wiki stale-pages`** CLI command. Lists pages not edited in N days (default 90) with `--days`, `--category`, `--namespace`, `--limit` filters. Wraps the existing `mediawiki_get_stale_pages` MCP tool so the CLI surface matches MCP coverage.
- **`wiki similar <page>`** CLI command. Finds pages whose content overlaps with a source page; includes a similarity score, common terms, and existing-link indicators. Flags: `--limit`, `--category`, `--min-score`. Wraps the existing `mediawiki_find_similar_pages` MCP tool.
- `wiki` CLI now returns typed exit codes so shell scripts can branch on failure category: `2` usage error, `3` not found (HTTP 404), `5` wiki API error (other 4xx/5xx), `6` auth error (HTTP 401/403), `7` rate limit (HTTP 429), `10` config error. Adapted from the cli-printing-press canonical map; `4` remains reserved for `wiki lint` findings (existing public API), so auth errors use `6` instead of `4`. Plain errors still exit `1`. `wiki.APIError` from the wiki client is auto-classified by status; commands can also return `usageErr`/`notFoundErr`/`authErr`/`apiErr`/`rateLimitErr`/`configErr` directly. Cobra flag-parse errors (unknown flag, missing required arg) auto-wrap to exit `2`.
- **Claude Code plugin scaffold.** New `.claude-plugin/` directory with `marketplace.json`, `plugin.json`, and a first skill `wiki-publish` that shells out to the `wiki publish` CLI. Install via `/plugin marketplace add olgasafonova/mediawiki-mcp-server`. Design rationale and the full surface map are in [`MULTI-SURFACE-DISTRIBUTION.md`](MULTI-SURFACE-DISTRIBUTION.md): the Go module is the shared knowledge layer; MCP server, `wiki` CLI, and this plugin are surfaces over it.

### Changed
- **Breaking (write tools only): `rationale` is now a required parameter on 7 destructive MCP tools** — `mediawiki_edit_page`, `mediawiki_find_replace`, `mediawiki_apply_formatting`, `mediawiki_bulk_replace`, `mediawiki_upload_file`, `mediawiki_move_page`, `mediawiki_manage_categories`. The agent must supply a one-sentence "why" with each write call; the value is logged to the tool audit trail and the `mcp.tool.rationale` OTel span attribute. Rationale is **optional** (recorded when supplied, ignored when omitted) on the 35 read-only tools. Pattern source: Teddy Riker, "Designing for Agents" (Ramp). Read-only integrations require no changes; write integrations must add the `rationale` field.
- `tools/handlers.go` dispatcher refactored from a 41-case method switch + 41-case type switch to a name→closure map; the non-generic dispatcher method is gone, closures call the generic `register[Args, Result]` helper directly via type inference. `logExecution` split into `appendArgAttrs` + `appendResultAttrs`. Code Health 7.64 → 9.53 (Yellow → Green). No public API change.
- `wiki/` package reorganized: monolithic read path consolidated into `wiki/read.go`; helpers extracted across `links.go`, `quality.go`, `search.go`, `write.go` to lift per-file Code Health scores. No public API change.

### Dependencies
- Bumped `golang.org/x/text` (security fix)
- Bumped `github.com/modelcontextprotocol/go-sdk`
- Bumped `github.com/olgasafonova/mcp-servercard-go` to v0.3.0

## [1.30.0] - 2026-05-03

### Fixed (security)
- API client refuses all redirects, closing a 307/308 cross-origin credential leak. The login flow POSTs `lgpassword=<bot-password>` via the API client; without `CheckRedirect`, a wiki (or any proxy in front of it, or a MITM during DNS/TLS bootstrap) returning `307 Location: https://attacker/` would cause Go to re-POST the entire body — including `lgpassword` — to the attacker. The configured wiki URL is the only legitimate target; the MediaWiki API does not redirect under normal operation. (`1f8b2e4`)
- API errors no longer echo the raw response body to MCP callers. Two call sites in `apiRequest` previously wrapped `string(body)` into the error chain, which propagated HTML error pages, MITM proxy responses, and any echoed POST parameters to the LLM client. Replaced with a structured `APIError` type that retains HTTP status and a stable status-text message; the body snippet is preserved on the struct (capped at 256 bytes) for server-side logging only. Restores compliance with hard gate HG-2. (`bef66aa`)
- `mediawiki_upload_file` and `mediawiki_manage_categories` now correctly declare `Destructive: true`. Both mutate wiki state but were annotated `Destructive: false`, so hosts that gate destructive operations on the annotation (Claude Code's allowlist, n8n agent guards, MCP Inspector) silently passed them through. With `IgnoreWarnings: true`, `mediawiki_upload_file` overwrites existing files on the wiki — on wikis that allow SVG, an attacker SVG with inline JS becomes stored XSS-as-the-wiki-origin against every viewer. (`c48289e`)
- `uploadFromURL` (the URL upload path of `mediawiki_upload_file`) now validates the source URL through both `validateFileURL` (blocks private/internal IP destinations — closes wiki-as-SSRF-proxy targeting cloud metadata, RFC1918, link-local, etc.) and a new `MEDIAWIKI_UPLOAD_ALLOWED_DOMAINS` env-var allowlist (fail-closed when unset). The asymmetry where `validateFileURL` was applied to the *download* path but not the *upload* path was the gap. (`c48289e`)

### Changed
- `mediawiki_upload_file` URL upload path now requires the `MEDIAWIKI_UPLOAD_ALLOWED_DOMAINS` environment variable to be set with one or more allowed source hostnames. Without it, all URL uploads are rejected (fail-closed). Comma-separated; supports leading `*.` for subdomain wildcards (`*.cdn.example.com` matches `us.cdn.example.com` but not the apex `cdn.example.com` itself, which must be listed separately if needed). Mirrors the `MIRO_SHARE_ALLOWED_DOMAINS` pattern.

## [1.29.0] - 2026-04-24

### Added
- **`wiki` CLI** — a command-line companion to the MCP server for shell scripts and CI pipelines. Ships from the same repo under `cmd/wiki/`, shares the same API client, auth, and `MEDIAWIKI_*` environment variables. 14 commands: `search`, `page`, `edit`, `replace`, `lint` (exit code 4 on findings, CI-friendly), `audit`, `recent`, `history`, `diff`, `links` (external/backlinks/broken/orphans/batch), `list` (pages/categories/members/users), `publish` (Markdown → wikitext), `config`, `version`. Every command supports `--json` and `--quiet`.
- Release workflow now builds and publishes both `mediawiki-mcp-server` and `wiki` binaries per platform.

## [1.28.1] - 2026-04-04

### Fixed
- Server now starts in inspection mode when `MEDIAWIKI_URL` is not set, allowing MCP registries (Glama, Smithery) to enumerate tool definitions. Tool calls return a clear configuration error instead of crashing at startup.
- `mediawiki_audit` tool was silently failing to register due to a missing type case in the handler dispatch. Now registers correctly.

## [1.28.0] - 2026-04-01

### Added
- **7 new tools** bringing total from 33 to 40:
  - `mediawiki_batch_get_pages` — Fetch content from multiple pages in one API call (max 50)
  - `mediawiki_batch_get_pages_info` — Get metadata for multiple pages at once
  - `mediawiki_search_and_read` — Search + read top results in one call, eliminating the most common two-call pattern
  - `mediawiki_get_page_summary` — Lead section + metadata without loading full page content
  - `mediawiki_move_page` — Move (rename) pages with redirect, talk page, and subpage support
  - `mediawiki_manage_categories` — Add/remove categories without full page edit
  - `mediawiki_get_stale_pages` — Find pages not edited in N days for wiki hygiene

### Changed
- **Go 1.25 required** — minimum Go version bumped from 1.24 to 1.25

### Security
- Upgraded `google.golang.org/grpc` to v1.79.3 (CVE-2026-33186)

### CI/CD
- Added `go.sum` integrity check and `govulncheck` to CI pipeline
- Made `govulncheck` advisory (warn, don't fail) to avoid blocking on upstream advisories
- Bumped `codecov/codecov-action` from 5 to 6
- Bumped Docker actions (login v4, setup-buildx v4, build-push v7, metadata v6)

## [1.27.2] - 2026-03-03

### Fixed
- Suppress pre-initialize `notifications/tools/list_changed` from go-sdk, preventing intermittent connection failures when many MCP servers start simultaneously
- Correct release asset count in MCP Registry publish workflow

## [1.27.0] - 2026-02-27

### Security
- **go-sdk v1.3.1** security patch
- **Regex pattern length limit** - user-provided regex capped at 500 characters to prevent CPU abuse
- Regex validation now runs before page fetch (fail fast, no wasted API calls)
- Added gosec security linter to golangci-lint config

### Added
- **Handler-level audit logging** for all tool calls
- **Cursor marketplace plugin** support
- Improved `use_regex` parameter descriptions to warn about metacharacter behavior

### Fixed
- Suppressed gosec false positives on intentional HTTP calls and type conversions

## [1.26.0] - 2026-02-15

### Added
- **Tieto setup guide** - beginner-friendly `TIETO_SETUP.md` for Public 360 Wiki users
- Clarified that Tieto wiki requires authentication for all operations including reading

### Improved
- **Tool descriptions** - `mediawiki_get_page` now cross-references `mediawiki_resolve_title` for case-sensitivity recovery
- `mediawiki_compare_revisions` now cross-references `mediawiki_compare_topic` for disambiguation

### CI/CD
- Bumped `actions/checkout` from v4 to v6
- Bumped Go dependency group (7 updates)
- Added Claude GitHub Action workflow

## [1.25.1] - 2026-01-05

### Added
- **MCP Registry publishing** - server now listed on official MCP Registry
- `server.json` metadata for registry integration
- GitHub Actions workflow for automatic registry publishing on release
- MCP label in Docker image for OCI validation

## [1.25.0] - 2025-12-29

### Changed
- **Go 1.24+ required** - minimum Go version bumped from 1.23 to 1.24
- Updated OpenTelemetry packages from 1.36.0 to 1.39.0
- Updated Prometheus client from 1.22.0 to 1.23.2
- Updated semconv to v1.37.0 for OTel SDK compatibility

### CI/CD
- Upgraded actions/checkout from v4 to v6
- Upgraded actions/setup-go from v5 to v6
- Upgraded actions/upload-artifact from v4 to v6
- Upgraded codecov/codecov-action from v4 to v5
- Upgraded softprops/action-gh-release from v1 to v2
- Updated golangci-lint to v2.7.2

## [1.24.1] - 2025-12-26

### Fixed
- Bumped version for release

## [1.24.0] - 2025-12-26

### Added
- Docker support with multi-stage build
- Dependabot configuration for automated dependency updates
- Makefile for common development tasks
- QUICKSTART.md guide
- LICENSE file (MIT)

### Changed
- Reorganized CI workflows

## [1.23.0] - 2025-12-26

### Added
- **Circuit breaker** for wiki API resilience (5 failures threshold, 30s reset)
- **Request deduplication** infrastructure for coalescing in-flight requests
- **Enhanced error types** with recovery suggestions (`WikiError`)
- **Cache warming** on startup for improved first-request latency
- `/tools` endpoint for tool discovery (lists all 33 tools by category)
- `/status` endpoint for circuit breaker and dedup monitoring

### Changed
- Updated golangci-lint config to v1 format for CI compatibility

## [1.22.0] - 2025-12-25

### Added
- **Graceful shutdown** with proper resource cleanup
- **Health endpoints**: `/health` (liveness) and `/ready` (wiki connectivity)
- **Request batching** for improved API efficiency
- **Prometheus metrics** at `/metrics` endpoint
- **OpenTelemetry tracing** support

### Changed
- Updated Go version matrix to 1.23 and 1.24 in CI

## [1.21.0] - 2025-12-25

### Added
- Improved test coverage and code quality
- Security scan fixes

## [1.20.0] - 2025-12-19

### Added
- Increased test coverage for wiki package to 40%+
- Comprehensive test suite improvements

## [1.19.0] - 2025-12-19

### Added
- Metadata-driven tool registry for cleaner tool definitions
- Improved tool organization and maintainability

## [1.18.0] - 2025-12-19

### Added
- Audit logging for all write operations
- Track who made changes and when

### Documentation
- Added ARCHITECTURE.md
- Added CONTRIBUTING.md

## [1.17.8] - 2025-12-19

### Security
- Fixed gosec security scan findings
- Added Unicode NFC normalization for input sanitization
- Added fail-closed DNS handling with structured error codes
- Fixed DNS rebinding vulnerability in CheckLinks (SSRF protection)

### Refactored
- Split methods.go into logical modules for better maintainability

## [1.17.3] - 2025-12-18

### Fixed
- Fixed enum struct tag crash on Windows

## [1.17.2] - 2025-12-17

### Fixed
- Fixed unchecked errors and data race in cache
- Fixed unchecked error returns in tests

## [1.16.0] - 2025-12-17

### Added
- `mediawiki_convert_markdown` tool for Markdown to MediaWiki conversion
- Theme support: tieto, neutral, dark
- Options: add_css, reverse_changelog, prettify_checks

## [1.15.0] - 2025-12-16

### Added
- Revision info and undo instructions in edit responses
- Edit operations now return old/new revision IDs and diff URLs

## [1.14.0] - 2025-12-16

### Added
- `mediawiki_find_similar_pages` - Find related content based on term overlap
- `mediawiki_compare_topic` - Compare how topics are described across pages
- Content discovery tools for finding inconsistencies

### Fixed
- Fixed nil slice JSON serialization in content discovery tools

## [1.13.0] - 2025-12-15

### Added
- `aggregate_by` parameter for `get_recent_changes`
- Aggregate by user, page, or change type for compact summaries

## [1.12.0] - 2025-12-14

### Added
- `mediawiki_get_sections` - Get section structure or specific section content
- `mediawiki_get_related` - Find related pages via categories/links
- `mediawiki_get_images` - Get images used on a page
- `mediawiki_upload_file` - Upload files from URL
- `mediawiki_search_in_file` - Search text in PDFs and text files

## [1.11.0] - 2025-12-13

### Added
- HTTP transport mode for ChatGPT, n8n integration
- Bearer token authentication
- CORS origin validation
- Rate limiting (configurable requests per minute)

## [1.10.0] - 2025-12-12

### Added
- Google ADK integration support (Go and Python)
- Streamable HTTP transport

## [1.0.0] - 2025-12-01

### Added
- Initial release
- Core MediaWiki API operations
- Search, read, and edit wiki content
- Link analysis and quality checks
- History and revision tracking
- Claude Desktop, Claude Code, Cursor support
