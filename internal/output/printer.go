package output

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/colorprofile"
)

type Options struct {
	Format Format
	Output io.Writer
}

func defaultOptions() *Options {
	return &Options{
		Format: FormatJSON,
		Output: os.Stdout,
	}
}

type Printer struct {
	opts *Options
}

// Creates a new Printer with the given options.
func NewPrinter(opts *Options) *Printer {
	if opts == nil {
		opts = defaultOptions()
	}
	if opts.Output == nil {
		opts.Output = os.Stdout
	}
	return &Printer{opts: opts}
}

// Prints SQL results.
func (p *Printer) PrintRows(rows *sql.Rows) error {
	columns, err := rows.Columns()
	if err != nil {
		return fmt.Errorf("failed to get columns: %w", err)
	}

	switch p.opts.Format {
	case FormatJSON:
		return p.printJSON(uniqueColumnNames(columns), rows)
	case FormatJSONL:
		return p.printJSONL(uniqueColumnNames(columns), rows)
	case FormatCSV:
		return p.printCSV(columns, rows, ',')
	case FormatTSV:
		return p.printCSV(columns, rows, '\t')
	case FormatPSV:
		return p.printCSV(columns, rows, '|')
	default:
		data, err := p.scanRows(rows, len(columns))
		if err != nil {
			return err
		}
		return p.printTable(columns, data)
	}
}

// Calls fn once for each scanned and normalized row.
func (p *Printer) eachRow(rows *sql.Rows, numCols int, fn func([]any) error) error {
	values := make([]any, numCols)
	valuePtrs := make([]any, numCols)
	for i := range values {
		valuePtrs[i] = &values[i]
	}

	for rows.Next() {
		if err := rows.Scan(valuePtrs...); err != nil {
			return fmt.Errorf("failed to scan row: %w", err)
		}

		row := make([]any, numCols)
		for i, val := range values {
			row[i] = NormalizeValue(val)
		}
		if err := fn(row); err != nil {
			return err
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("error iterating rows: %w", err)
	}
	return nil
}

// Scans all rows into a slice of slices.
func (p *Printer) scanRows(rows *sql.Rows, numCols int) ([][]any, error) {
	var result [][]any
	err := p.eachRow(rows, numCols, func(row []any) error {
		result = append(result, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// Print result formatted as a table.
func (p *Printer) printTable(columns []string, data [][]any) error {
	rows := make([][]string, len(data))

	for i, row := range data {
		r := make([]string, len(row))
		for j, val := range row {
			r[j] = FormatValueForDisplay(val)
		}
		rows[i] = r
	}

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("240"))).
		Headers(columns...).
		Rows(rows...)

	t.StyleFunc(func(row, col int) lipgloss.Style {
		return lipgloss.NewStyle().Padding(0, 1)
	})

	// Downsamples colors to what the output supports, stripping them when it is not a TTY.
	w := colorprofile.NewWriter(p.opts.Output, os.Environ())
	_, _ = fmt.Fprintln(w, t.Render())

	return nil
}

// uniqueColumnNames renames repeated result columns, such as "id" from both sides
// of a join, so that formats keyed by column name keep every value.
// Unlike db.NameSet, it is case-sensitive, because "id" and "ID" are distinct JSON keys.
func uniqueColumnNames(columns []string) []string {
	// Reserve every original name before suffixing, so a repeated "id" never
	// takes "id_2" from a column that already has that name.
	used := make(map[string]bool, len(columns))
	for _, col := range columns {
		used[col] = true
	}

	seen := make(map[string]bool, len(columns))
	unique := make([]string, len(columns))
	for i, col := range columns {
		name := col
		if seen[col] {
			for n := 2; used[name]; n++ {
				name = fmt.Sprintf("%s_%d", col, n)
			}
			used[name] = true
		}
		seen[col] = true
		unique[i] = name
	}
	return unique
}

// rowToMap converts a row to a map with column names as keys.
func (p *Printer) rowToMap(columns []string, row []any) map[string]any {
	obj := make(map[string]any)
	for j, col := range columns {
		obj[col] = row[j]
	}
	return obj
}

// Print result formatted as a JSON.
func (p *Printer) printJSON(columns []string, rows *sql.Rows) error {
	first := true
	err := p.eachRow(rows, len(columns), func(row []any) error {
		encoded, err := json.MarshalIndent(p.rowToMap(columns, row), "  ", "  ")
		if err != nil {
			return err
		}
		if first {
			if _, err := io.WriteString(p.opts.Output, "[\n  "); err != nil {
				return err
			}
			first = false
		} else {
			if _, err := io.WriteString(p.opts.Output, ",\n  "); err != nil {
				return err
			}
		}
		_, err = p.opts.Output.Write(encoded)
		return err
	})
	if err != nil {
		return err
	}
	if first {
		_, err := io.WriteString(p.opts.Output, "[]\n")
		return err
	}
	_, err = io.WriteString(p.opts.Output, "\n]\n")
	return err
}

// Print result formatted as JSON Lines (one JSON object per line).
func (p *Printer) printJSONL(columns []string, rows *sql.Rows) error {
	encoder := json.NewEncoder(p.opts.Output)
	return p.eachRow(rows, len(columns), func(row []any) error {
		return encoder.Encode(p.rowToMap(columns, row))
	})
}

// Print result formatted as a CSV (or TSV with tab delimiter).
func (p *Printer) printCSV(columns []string, rows *sql.Rows, delimiter rune) error {
	w := csv.NewWriter(p.opts.Output)
	w.Comma = delimiter
	defer w.Flush()

	if err := w.Write(columns); err != nil {
		return fmt.Errorf("failed to write CSV header: %w", err)
	}

	if err := p.eachRow(rows, len(columns), func(row []any) error {
		if err := w.Write(csvRecord(row)); err != nil {
			return fmt.Errorf("failed to write CSV row: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}

	return w.Error()
}

func csvRecord(row []any) []string {
	record := make([]string, len(row))
	for i, val := range row {
		switch v := val.(type) {
		case nil:
			record[i] = ""
		case map[string]any, []any:
			// Convert nested objects/arrays back to JSON string
			b, err := json.Marshal(v)
			if err != nil {
				record[i] = fmt.Sprintf("%v", v)
			} else {
				record[i] = string(b)
			}
		default:
			record[i] = fmt.Sprintf("%v", v)
		}
	}
	return record
}
