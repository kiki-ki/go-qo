# AGENTS.md

Read [README.md](README.md) first. `make help` lists the commands. Run `make check` and `make test` before committing.

## Design

- **Work with other programs.** Write only query results to stdout, and warnings and errors to stderr. Treat the output formats and flags as a public interface.
- **KISS and YAGNI.** Remove before adding. Build nothing for a case that does not exist yet.
- **SSOT.** Write each value, rule and explanation once. Derive it or link to it elsewhere.
- **Data over control flow.** When states or branches get complicated, rethink the data structure before adding logic.
- **Structure over comments.** Use names, types and tests. Comment only on what they cannot show.

## Architecture

Data flows from stdin or files through `input.Loader`, `parser`, `db.DB`, `ui` or `cli`, and `output.Printer` to stdout.

- `cmd/root.go`: Cobra entry point. Runs the CLI when `-q` is given, and the TUI otherwise
- `internal/input`: Reads stdin and files, resolves each file's format from its extension unless `-i` is set, and names the tables. Stdin becomes `tmp`, and a file its sanitized name, with `_2`, `_3`, ... on collision
- `internal/parser`: Converts bytes to `ParsedData`, which holds columns and rows
- `internal/db`: In-memory SQLite. Uses `modernc.org/sqlite` so that the build needs no CGO
- `internal/ui`: Bubble Tea TUI. `TableState` implements horizontal scrolling by column
- `internal/cli`: Runs a query and prints its result
- `internal/output`: Formats `*sql.Rows`

The TUI opens `/dev/tty` directly, so it renders even when stdin is a pipe. On Esc it passes the final query to `cli.Run()`, so its result can be piped to the next command.

## Releases

[release-please](https://github.com/googleapis/release-please) keeps a release PR open while there are changes to release. Merging it publishes the release and updates the Homebrew tap. Do not push tags or edit `CHANGELOG.md` by hand.

Pull requests are squash merged, so the PR title becomes the commit that decides the next version:

- `fix`: patch
- `feat`: minor
- `!` after the type, for a breaking change: major
- `chore`, `ci`, `docs`, `test` and the like: no release

Renovate uses `chore(deps)`. To release a dependency update, such as a security fix, title its PR `fix(deps): ...`.

## Language

English for everything: code, comments, messages, documents, commits and pull requests.
