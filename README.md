# 🥢 qo

<a href="https://terminaltrove.com/qo/">
  <img src="https://cdn.terminaltrove.com/media/badges/tool_of_the_week/svg/terminal_trove_tool_of_the_week_green_on_black_bg.svg" height="40" alt="Terminal Trove Tool of The Week">
</a>

[![GitHub release](https://img.shields.io/github/v/release/kiki-ki/go-qo)](https://github.com/kiki-ki/go-qo/releases)
[![CI](https://github.com/kiki-ki/go-qo/actions/workflows/ci.yml/badge.svg)](https://github.com/kiki-ki/go-qo/actions/workflows/ci.yml)
[![Coverage](https://raw.githubusercontent.com/kiki-ki/go-qo/badges/coverage.svg)](https://octocov.dev/kiki-ki/go-qo)
[![License](https://img.shields.io/github/license/kiki-ki/go-qo)](https://github.com/kiki-ki/go-qo/blob/main/LICENSE)

> qo [cue-oh] *noun.*

1. TUI tool for querying JSON, CSV using SQL.
2. **"query"** what you need, and get it **"out"** to the pipeline.

<div align="center">
  <img src="doc/demo/demo.gif" width="640" alt="qo demo: Querying CSV and JSON files with SQL in the TUI">
</div>

## Why qo?

* **Muscle Memory**: Use the SQL syntax you've known for years.
* **Pipeline Native**: Reads from `stdin`, writes to `stdout`.
* **Interactive**: Don't guess the query. Edit it across lines, then press Enter to preview the results.

## Install

macOS and Linux (amd64/arm64) are supported.

**Homebrew (macOS)**

```bash
brew install kiki-ki/tap/qo
```

**Nix**

```bash
nix profile install github:kiki-ki/nur#qo
```

**Shell (Binary)**

```bash
curl -sfL https://raw.githubusercontent.com/kiki-ki/go-qo/main/install.sh | sh
```

**Git (Source)**

```bash
# The binary will be located at ./bin/qo
git clone --depth 1 https://github.com/kiki-ki/go-qo.git && cd go-qo && make build
```

## Usage

**qo** reads from file arguments, or from stdin when no files are given. Each file becomes a table named after it; stdin becomes `tmp`.

```bash
# Interactive mode (Open TUI)
cat x.json | qo
qo x.json y.json

# Non-interactive mode (Direct output)
cat x.json | qo -q "SELECT * FROM tmp WHERE id > 100"
qo -q "SELECT * FROM x JOIN y ON x.id = y.x_id" x.json y.json

# Pass - to read stdin alongside files
cat x.json | qo - y.json -q "SELECT * FROM tmp JOIN y ON tmp.id = y.tmp_id"
```

### Pipe-Friendly TUI

TUI mode works seamlessly with pipes. Explore data interactively, then pass the result to other tools.

```bash
# Fetch JSON API > Filter interactively with qo > Format with jq
curl -s https://api.github.com/repos/kiki-ki/go-qo/commits | qo | jq '.[].sha'

# Explore > Filter > Compress
cat large.json | qo | gzip > filtered.json.gz
```

### Query Logs & Aggregate

Use SQL to analyze structured data.

```bash
# Filter error logs
cat app.log | qo -q "SELECT timestamp, message FROM tmp WHERE level = 'error'"

# Aggregate sales by region
qo sales.csv -o csv -q "SELECT region, SUM(amount) FROM sales GROUP BY region"
```

### Mix Formats

A file's format comes from its extension, so files of different formats can be joined. Reach for `-i` when an extension is missing or lying; it then applies to every input, stdin included.

```bash
qo -q "SELECT u.name, l.action FROM users u JOIN logs l ON u.id = l.uid" users.csv logs.json
qo -i csv -q "SELECT * FROM export" export.txt
```

### Convert Formats

Transform between various formats.

```bash
qo -o csv data.json -q "SELECT id, name FROM data"      # JSON → CSV
qo -o json users.csv -q "SELECT * FROM users"           # CSV → JSON
qo -o jsonl data.json -q "SELECT * FROM data"           # JSON → JSON Lines
qo --no-header raw.csv -q "SELECT col1, col2 FROM raw"  # Headerless CSV
```

## Options

| Flag | Short | Default | Description |
| :--- | :--- | :--- | :--- |
| `--input` | `-i` | by extension | Input format: json, csv, tsv, psv ("json" includes "jsonl"). Applies to every input when set |
| `--output` | `-o` | json | Output format: json, jsonl, csv, tsv, psv, table |
| `--query` | `-q` | | Run SQL query directly (Skip TUI) |
| `--no-header` | | | Treat first row as data, not header (CSV/TSV/PSV only) |
| `--print-command` | | | Print equivalent CLI command to stderr upon exit |

## UI Controls

| Key | Mode | Action |
| :--- | :--- | :--- |
| `Tab` | ALL | Switch between Query/Table mode |
| `Esc` | ALL | Output & Quit |
| `Ctrl+C` | ALL | Quit (Output nothing) |
| `Enter` | QUERY | Execute query |
| `Alt+Enter` | QUERY | Insert a new line |
| `↑` `↓` / `j` `k` | TABLE | Scroll rows |
| `←` `→` / `h` `l` | TABLE | Scroll columns |

On macOS, configure Option as Meta in your terminal if Option+Enter is sent as plain Enter.

## SQL Dialect

**qo** uses **SQLite** as its SQL engine. All queries follow SQLite syntax and support its built-in functions.

### Querying Nested JSON

Use SQLite's `json_extract()` function to access nested fields in JSON data.

```bash
# Sample data: [{"user": {"name": "Alice", "age": 30}}, {"user": {"name": "Bob", "age": 25}}]

# Extract nested fields
qo data.json -q "SELECT json_extract(user, '$.name') AS name FROM data"
# Filter by nested value
qo data.json -q "SELECT * FROM data WHERE json_extract(user, '$.age') > 25"
```

For more details, see [SQLite JSON Functions](https://www.sqlite.org/json1.html).

## Built With

| Category | Library |
| :--- | :--- |
| TUI Framework | [Bubble Tea](https://github.com/charmbracelet/bubbletea) |
| Styling | [Lip Gloss](https://github.com/charmbracelet/lipgloss) |
| CLI | [Cobra](https://github.com/spf13/cobra) |
| SQL Engine | [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) (Pure Go, CGO-free) |

## License

MIT
