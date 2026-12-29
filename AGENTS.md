# AGENTS.md

Read [README.md](README.md) first. `make help` lists the commands. Run `make check` and `make test` before committing.

## Design

- **Work with other programs.** Write only query results to stdout. Treat the flags and output formats as a public interface.
- **KISS and YAGNI.** Remove before adding. Build nothing for a case that does not exist yet.
- **SSOT.** Write each value, rule and explanation once. Derive it or link to it elsewhere.
- **Data over control flow.** When states or branches get complicated, rethink the data structure before adding logic.
- **Structure over comments.** Use names, types and tests. Comment only on what they cannot show.

## Architecture

Data flows through `internal/` in this order: `input` → `parser` → `db` → `ui` or `cli` → `output`.

- The TUI opens `/dev/tty` directly, so it renders even when stdin is a pipe.
- On Esc, the TUI passes the final query to `cli.Run()`, so its result can be piped to the next command.
- SQLite is `modernc.org/sqlite`, because releases are built without CGO.

## Releases

Merging the PR that release-please opens publishes a release. Do not push tags or edit `CHANGELOG.md` by hand.

The PR title becomes the squashed commit that decides the version: `fix`, `feat` or a breaking `!`. `chore`, `ci` and `docs` do not release by themselves, and Renovate uses `chore(deps)`. To release a dependency update, title its PR `fix(deps): ...`.

## Language

English for everything in the repository, commits and pull requests.
