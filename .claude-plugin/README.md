# MediaWiki Plugin for Claude Code

Skills for searching, reading, auditing, and publishing to MediaWiki wikis. Powered by the [`wiki` CLI](../cmd/wiki/) that ships with this repository.

## Status

One skill ships: `wiki-publish`. The other three are planned. See [`MULTI-SURFACE-DISTRIBUTION.md`](../MULTI-SURFACE-DISTRIBUTION.md) for the design and roadmap.

## Install

```
/plugin marketplace add olgasafonova/mediawiki-mcp-server
/plugin install mediawiki
```

The plugin assumes the `wiki` CLI is installed and on `PATH`. Install it from the latest GitHub release or build from source:

```bash
go install github.com/olgasafonova/mediawiki-mcp-server/cmd/wiki@latest
```

The CLI reads the same environment variables as the MCP server: `MEDIAWIKI_URL`, `MEDIAWIKI_USERNAME`, `MEDIAWIKI_PASSWORD`. See [SETUP.md](../SETUP.md) for setup.

## Skills

| Skill | Status | What it does | When it triggers |
|-------|--------|--------------|------------------|
| `wiki-publish` | Shipped | Convert markdown to wikitext and publish | "publish docs", "push to wiki" |
| `wiki-audit` | Planned | Run wiki health audit and interpret findings | "wiki health check", "audit wiki" |
| `wiki-lint` | Planned | Terminology and translation checks on a page | "lint this page", "check translations" |
| `wiki-research` | Planned | Search, read, and cross-reference workflow | "what does the wiki say", "search wiki for" |

Each planned skill is tracked as a separate bead in the `mediawiki-mcp-server` project.
