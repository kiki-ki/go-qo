package input_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiki-ki/go-qo/internal/db"
	"github.com/kiki-ki/go-qo/internal/input"
	"github.com/kiki-ki/go-qo/internal/parser"
	"github.com/kiki-ki/go-qo/internal/testutil"
)

func dumpQuery(t *testing.T, database *db.DB, query string) []string {
	t.Helper()
	rows, err := database.Query(query)
	if err != nil {
		t.Fatalf("query %q failed: %v", query, err)
	}
	defer func() { _ = rows.Close() }()

	columns, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns failed: %v", err)
	}
	values := make([]any, len(columns))
	ptrs := make([]any, len(columns))
	for i := range values {
		ptrs[i] = &values[i]
	}

	var out []string
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan failed: %v", err)
		}
		parts := make([]string, len(values))
		for i, value := range values {
			if b, ok := value.([]byte); ok {
				value = string(b)
			}
			parts[i] = fmt.Sprintf("%T:%v", value, value)
		}
		out = append(out, strings.Join(parts, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows error: %v", err)
	}
	return out
}

func loadInMemory(t *testing.T, format input.Format, data []byte, tableName string, options parser.CSVOptions) *db.DB {
	t.Helper()
	database, err := db.New()
	if err != nil {
		t.Fatalf("failed to create in-memory db: %v", err)
	}
	testutil.CloseDB(t, database)

	var parsed *parser.ParsedData
	switch format {
	case input.FormatJSON:
		parsed, err = parser.ParseJSONBytes(data)
	case input.FormatCSV, input.FormatTSV, input.FormatPSV:
		parsed, err = parser.ParseCSVBytes(data, options)
	default:
		t.Fatalf("unsupported format %s", format)
	}
	if err != nil {
		t.Fatalf("in-memory parse failed: %v", err)
	}
	parsed.Columns = db.UniqueColumns(parsed.Columns)
	if err := database.LoadData(tableName, parsed); err != nil {
		t.Fatalf("in-memory load failed: %v", err)
	}
	return database
}

func TestLoader_Streaming_JSONL_Parity(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "basic objects",
			input: "{\"id\":1,\"name\":\"Alice\"}\n{\"id\":2,\"name\":\"Bob\"}\n",
		},
		{
			name:  "blank lines and nested json",
			input: "\n{\"id\":1,\"meta\":{\"role\":\"admin\"}}\n\n{\"id\":2,\"meta\":null}\n\n",
		},
		{
			name:  "scalars and objects",
			input: "1\n{\"a\":2}\n\"three\"\n",
		},
		{
			name:  "case and dashed duplicate columns",
			input: "{\"a\":1}\n{\"A\":2}\n{\"a_2\":3}\n",
		},
		{
			name:  "all empty objects",
			input: "{}\n{}\n",
		},
		{
			name:  "integer and real widen to real",
			input: "{\"v\":1}\n{\"v\":2.5}\n",
		},
		{
			name:  "boolean and integer widen to text",
			input: "{\"v\":true}\n{\"v\":1}\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, err := db.NewTemp()
			if err != nil {
				t.Fatalf("NewTemp failed: %v", err)
			}
			testutil.CloseDB(t, database)
			loader := input.NewLoader(database, input.FormatJSON, nil)
			if _, err := loader.LoadReader(strings.NewReader(tt.input), "data"); err != nil {
				t.Fatalf("LoadReader failed: %v", err)
			}

			reference := loadInMemory(t, input.FormatJSON, []byte(tt.input), "data", parser.CSVOptions{})
			got := dumpQuery(t, database, "SELECT * FROM data ORDER BY rowid")
			want := dumpQuery(t, reference, "SELECT * FROM data ORDER BY rowid")
			if !slices.Equal(got, want) {
				t.Errorf("streamed rows = %q\nwant = %q", got, want)
			}

			// Warnings must match UniqueColumns for late columns too.
			refColumns, err := parser.ParseJSONBytes([]byte(tt.input))
			if err != nil {
				t.Fatalf("reference parse failed: %v", err)
			}
			renamed := db.UniqueColumns(refColumns.Columns)
			var wantWarnings []string
			for i, col := range renamed {
				if from := refColumns.Columns[i].Name; col.Name != from {
					wantWarnings = append(wantWarnings, fmt.Sprintf("column %q in table data renamed to %q", from, col.Name))
				}
			}
			if gotWarnings := loader.Renamed(); !slices.Equal(gotWarnings, wantWarnings) {
				t.Errorf("warnings = %q, want %q", gotWarnings, wantWarnings)
			}
		})
	}
}

func TestLoader_Streaming_CSV_Parity(t *testing.T) {
	var large strings.Builder
	large.WriteString("id,real_col,text_col,note\n")
	for i := 0; i < 2500; i++ {
		realCol := "10"
		if i >= 1200 {
			realCol = "10.5"
		}
		textCol := "001"
		if i >= 2000 {
			textCol = "abc"
		}
		note := ""
		if i%300 == 0 {
			note = "note"
		}
		fmt.Fprintf(&large, "%d,%s,%s,%s\n", i, realCol, textCol, note)
	}

	tests := []struct {
		name    string
		format  input.Format
		input   string
		options parser.CSVOptions
	}{
		{
			name:   "simple csv",
			format: input.FormatCSV,
			input:  "id,name,note\n1,Alice,\n2,Bob,hi\n",
		},
		{
			name:    "csv no header",
			format:  input.FormatCSV,
			input:   "1,Alice\n2,Bob\n",
			options: parser.CSVOptions{NoHeader: true},
		},
		{
			name:    "tsv",
			format:  input.FormatTSV,
			input:   "id\tname\n1\tAlice\n",
			options: parser.CSVOptions{Delimiter: '\t'},
		},
		{
			name:    "psv no header",
			format:  input.FormatPSV,
			input:   "1|Alice\n2|Bob\n",
			options: parser.CSVOptions{NoHeader: true, Delimiter: '|'},
		},
		{
			name:   "header only",
			format: input.FormatCSV,
			input:  "id,name\n",
		},
		{
			name:   "quotes and whitespace",
			format: input.FormatCSV,
			input:  " id , name \n 1 ,\"Hello, World\"\n",
		},
		{
			name:   "large type widening across batches",
			format: input.FormatCSV,
			input:  large.String(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, err := db.NewTemp()
			if err != nil {
				t.Fatalf("NewTemp failed: %v", err)
			}
			testutil.CloseDB(t, database)

			loaderOptions := &input.LoaderOptions{NoHeader: tt.options.NoHeader}
			loader := input.NewLoader(database, tt.format, loaderOptions)
			if _, err := loader.LoadReader(strings.NewReader(tt.input), "data"); err != nil {
				t.Fatalf("LoadReader failed: %v", err)
			}

			reference := loadInMemory(t, tt.format, []byte(tt.input), "data", tt.options)
			got := dumpQuery(t, database, "SELECT * FROM data ORDER BY rowid")
			want := dumpQuery(t, reference, "SELECT * FROM data ORDER BY rowid")
			if !slices.Equal(got, want) {
				t.Fatalf("streamed rows = %q\nwant = %q", got, want)
			}
		})
	}
}

func TestLoader_Streaming_CSV_DuplicateColumns(t *testing.T) {
	database, err := db.NewTemp()
	if err != nil {
		t.Fatalf("NewTemp failed: %v", err)
	}
	testutil.CloseDB(t, database)

	loader := input.NewLoader(database, input.FormatCSV, nil)
	if _, err := loader.LoadReader(strings.NewReader("id,id,id_2\n1,2,3\n"), "data"); err != nil {
		t.Fatalf("LoadReader failed: %v", err)
	}
	want := []string{`column "id" in table data renamed to "id_3"`}
	if got := loader.Renamed(); !slices.Equal(got, want) {
		t.Errorf("Renamed() = %q, want %q", got, want)
	}
	got := dumpQuery(t, database, "SELECT id, id_3, id_2 FROM data")
	wantRows := []string{"int64:1|int64:2|int64:3"}
	if !slices.Equal(got, wantRows) {
		t.Errorf("rows = %q, want %q", got, wantRows)
	}
}

func TestLoader_Streaming_BOM(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	tests := []struct {
		name   string
		format input.Format
		input  []byte
	}{
		{
			name:   "json lines",
			format: input.FormatJSON,
			input:  append(append([]byte(nil), bom...), []byte("{\"id\":1,\"name\":\"Alice\"}\n{\"id\":2,\"name\":\"Bob\"}\n")...),
		},
		{
			name:   "csv",
			format: input.FormatCSV,
			input:  append(append([]byte(nil), bom...), []byte("id,name\n1,Alice\n")...),
		},
		{
			name:   "tsv",
			format: input.FormatTSV,
			input:  append(append([]byte(nil), bom...), []byte("id\tname\n1\tAlice\n")...),
		},
		{
			name:   "psv",
			format: input.FormatPSV,
			input:  append(append([]byte(nil), bom...), []byte("id|name\n1|Alice\n")...),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, err := db.NewTemp()
			if err != nil {
				t.Fatalf("NewTemp failed: %v", err)
			}
			testutil.CloseDB(t, database)
			loader := input.NewLoader(database, tt.format, nil)
			if _, err := loader.LoadReader(bytes.NewReader(tt.input), "data"); err != nil {
				t.Fatalf("LoadReader failed: %v", err)
			}
			var name string
			if err := database.QueryRow("SELECT name FROM data WHERE id = 1").Scan(&name); err != nil {
				t.Fatalf("query failed: %v", err)
			}
			if name != "Alice" {
				t.Errorf("name = %q, want Alice", name)
			}
		})
	}
}

func TestLoader_Streaming_LoadFiles_Extensions(t *testing.T) {
	dir := t.TempDir()
	files := []struct {
		name    string
		content string
	}{
		{"data.jsonl", "{\"id\":1}\n{\"id\":2}\n"},
		{"logs.ndjson", "{\"id\":3}\n"},
		{"values.csv", "id,name\n4,Alice\n"},
		{"values.tsv", "id\tname\n5\tBob\n"},
		{"values.psv", "id|name\n6|Carol\n"},
	}
	var paths []string
	for _, file := range files {
		path := filepath.Join(dir, file.name)
		if err := os.WriteFile(path, []byte(file.content), 0o644); err != nil {
			t.Fatalf("failed to write %s: %v", file.name, err)
		}
		paths = append(paths, path)
	}

	database, err := db.NewTemp()
	if err != nil {
		t.Fatalf("NewTemp failed: %v", err)
	}
	testutil.CloseDB(t, database)

	loader := input.NewLoader(database, "", nil)
	names, err := loader.LoadFiles(paths)
	if err != nil {
		t.Fatalf("LoadFiles failed: %v", err)
	}
	wantNames := []string{"data", "logs", "values", "values_2", "values_3"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("names = %q, want %q", names, wantNames)
	}
	for _, table := range names {
		var count int
		if err := database.QueryRow("SELECT COUNT(*) FROM " + quoteTestIdentifier(table)).Scan(&count); err != nil {
			t.Fatalf("failed to query %s: %v", table, err)
		}
		if count == 0 {
			t.Errorf("table %s has no rows", table)
		}
	}
}

func TestLoader_Streaming_LargeFilesMatchInMemoryParsing(t *testing.T) {
	t.Run("jsonl", func(t *testing.T) {
		var b strings.Builder
		const rows = 4000
		for i := 0; i < rows; i++ {
			switch {
			case i < 1500:
				fmt.Fprintf(&b, "{\"id\":%d,\"real_col\":%d,\"flag\":true}\n", i, i)
			case i < 3000:
				fmt.Fprintf(&b, "{\"id\":%d,\"real_col\":%.1f,\"flag\":true,\"late\":\"value-%d\"}\n", i, float64(i)+0.5, i)
			default:
				fmt.Fprintf(&b, "{\"id\":%d,\"real_col\":\"text-%d\",\"flag\":false,\"late\":\"value-%d\"}\n", i, i, i)
			}
		}
		inputData := b.String()

		database, err := db.NewTemp()
		if err != nil {
			t.Fatalf("NewTemp failed: %v", err)
		}
		defer func() {
			if err := database.Close(); err != nil {
				t.Errorf("Close failed: %v", err)
			}
		}()
		loader := input.NewLoader(database, input.FormatJSON, nil)
		if _, err := loader.LoadReader(strings.NewReader(inputData), "data"); err != nil {
			t.Fatalf("LoadReader failed: %v", err)
		}

		assertDiskBacked(t, database)

		reference := loadInMemory(t, input.FormatJSON, []byte(inputData), "data", parser.CSVOptions{})
		query := "SELECT id, real_col, flag, late FROM data ORDER BY id"
		got := dumpQuery(t, database, query)
		want := dumpQuery(t, reference, query)
		if !slices.Equal(got, want) {
			t.Fatalf("large JSONL mismatch: got %d rows, want %d", len(got), len(want))
		}
		if len(got) != rows {
			t.Errorf("row count = %d, want %d", len(got), rows)
		}
	})

	t.Run("csv", func(t *testing.T) {
		var b strings.Builder
		const rows = 4000
		b.WriteString("id,real_col,text_col,note\n")
		for i := 0; i < rows; i++ {
			realCol := "10"
			if i >= 1500 {
				realCol = "10.5"
			}
			textCol := "001"
			if i >= 3000 {
				textCol = "text"
			}
			note := ""
			if i%500 == 0 {
				note = "note"
			}
			fmt.Fprintf(&b, "%d,%s,%s,%s\n", i, realCol, textCol, note)
		}
		inputData := b.String()

		database, err := db.NewTemp()
		if err != nil {
			t.Fatalf("NewTemp failed: %v", err)
		}
		defer func() {
			if err := database.Close(); err != nil {
				t.Errorf("Close failed: %v", err)
			}
		}()
		loader := input.NewLoader(database, input.FormatCSV, nil)
		if _, err := loader.LoadReader(strings.NewReader(inputData), "data"); err != nil {
			t.Fatalf("LoadReader failed: %v", err)
		}

		assertDiskBacked(t, database)

		reference := loadInMemory(t, input.FormatCSV, []byte(inputData), "data", parser.CSVOptions{})
		query := "SELECT id, real_col, text_col, note FROM data ORDER BY id"
		got := dumpQuery(t, database, query)
		want := dumpQuery(t, reference, query)
		if !slices.Equal(got, want) {
			t.Fatalf("large CSV mismatch: got %d rows, want %d", len(got), len(want))
		}
		if len(got) != rows {
			t.Errorf("row count = %d, want %d", len(got), rows)
		}
	})
}

func assertDiskBacked(t *testing.T, database *db.DB) {
	t.Helper()
	var seq int
	var name, path string
	if err := database.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatalf("PRAGMA database_list failed: %v", err)
	}
	if path == "" {
		t.Fatal("expected a disk-backed database")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("temporary database file missing: %v", err)
	}
	if info.Size() == 0 {
		t.Error("temporary database file is empty")
	}
}

type generatedLineReader struct {
	total   int
	next    int
	line    func(int) string
	onRead  func(int)
	pending []byte
}

func (r *generatedLineReader) Read(p []byte) (int, error) {
	if len(r.pending) == 0 {
		if r.next >= r.total {
			return 0, io.EOF
		}
		if r.onRead != nil {
			r.onRead(r.next)
		}
		r.pending = []byte(r.line(r.next))
		r.next++
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func quoteTestIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func TestLoader_StreamingWritesBatchesBeforeInputEOF(t *testing.T) {
	tests := []struct {
		name     string
		format   input.Format
		header   string
		checkAt  int
		wantRows int
		line     func(int) string
	}{
		{
			name:     "jsonl",
			format:   input.FormatJSON,
			checkAt:  parser.StreamBatchSize,
			wantRows: parser.StreamBatchSize,
			line: func(i int) string {
				return fmt.Sprintf("{\"id\":%d,\"payload\":\"%s\"}\n", i, strings.Repeat("x", 100))
			},
		},
		{
			name:     "csv",
			format:   input.FormatCSV,
			header:   "id,payload\n",
			checkAt:  parser.StreamBatchSize + 1,
			wantRows: parser.StreamBatchSize,
			line: func(i int) string {
				return fmt.Sprintf("%d,%s\n", i, strings.Repeat("x", 100))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			database, err := db.NewTemp()
			if err != nil {
				t.Fatalf("NewTemp failed: %v", err)
			}
			testutil.CloseDB(t, database)

			observed := -1
			reader := &generatedLineReader{
				total: 2500,
				line: func(i int) string {
					if tt.header != "" {
						if i == 0 {
							return tt.header
						}
						return tt.line(i - 1)
					}
					return tt.line(i)
				},
			}
			reader.onRead = func(lineIndex int) {
				if lineIndex != tt.checkAt {
					return
				}
				var name string
				if err := database.QueryRow(
					"SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE '__qo_stage_%' LIMIT 1",
				).Scan(&name); err != nil {
					return
				}
				var count int
				if err := database.QueryRow("SELECT COUNT(*) FROM " + quoteTestIdentifier(name)).Scan(&count); err == nil {
					observed = count
				}
			}

			loader := input.NewLoader(database, tt.format, nil)
			if _, err := loader.LoadReader(reader, "data"); err != nil {
				t.Fatalf("LoadReader failed: %v", err)
			}
			if observed != tt.wantRows {
				t.Errorf("staging row count before EOF = %d, want %d", observed, tt.wantRows)
			}
			assertDiskBacked(t, database)

			var count int
			if err := database.QueryRow("SELECT COUNT(*) FROM data").Scan(&count); err != nil {
				t.Fatalf("query failed: %v", err)
			}
			wantTotal := 2500
			if tt.header != "" {
				wantTotal--
			}
			if count != wantTotal {
				t.Errorf("loaded rows = %d, want %d", count, wantTotal)
			}
		})
	}
}

func TestLoader_StreamingErrorLeavesNoTable(t *testing.T) {
	database, err := db.NewTemp()
	if err != nil {
		t.Fatalf("NewTemp failed: %v", err)
	}
	testutil.CloseDB(t, database)

	loader := input.NewLoader(database, input.FormatJSON, nil)
	if _, err := loader.LoadReader(strings.NewReader("{\"id\":1}\n{invalid}\n"), "data"); err == nil {
		t.Fatal("expected parse error")
	}
	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name LIKE '__qo_%' OR name = 'data'").Scan(&count); err != nil {
		t.Fatalf("query sqlite_master failed: %v", err)
	}
	if count != 0 {
		t.Errorf("leftover tables after failed load = %d", count)
	}
}
