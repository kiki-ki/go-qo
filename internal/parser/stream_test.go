package parser_test

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/kiki-ki/go-qo/internal/parser"
)

type streamResult struct {
	columns []parser.Column
	rows    [][]any
	batches int
}

func collectStream(t *testing.T, stream func(func(*parser.Batch) error) error) (*streamResult, error) {
	t.Helper()
	result := &streamResult{}
	err := stream(func(batch *parser.Batch) error {
		result.batches++
		result.columns = append([]parser.Column(nil), batch.Columns...)
		for _, row := range batch.Rows {
			result.rows = append(result.rows, append([]any(nil), row...))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	width := len(result.columns)
	for i := range result.rows {
		if len(result.rows[i]) < width {
			padded := make([]any, width)
			copy(padded, result.rows[i])
			result.rows[i] = padded
		}
	}
	return result, nil
}

func compareJSONWithParseBytes(t *testing.T, input []byte, got *streamResult) {
	t.Helper()
	want, err := parser.ParseJSONBytes(input)
	if err != nil {
		t.Fatalf("ParseJSONBytes failed: %v", err)
	}
	if !reflect.DeepEqual(got.columns, want.Columns) {
		t.Errorf("columns = %#v, want %#v", got.columns, want.Columns)
	}
	if !reflect.DeepEqual(got.rows, want.Rows) {
		t.Errorf("rows = %#v, want %#v", got.rows, want.Rows)
	}
}

func TestJSONParser_Stream_MatchesParseBytes(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "json lines objects",
			input: "{\"id\":1,\"name\":\"Alice\"}\n{\"id\":2,\"name\":\"Bob\"}\n",
		},
		{
			name:  "json lines with blank lines",
			input: "\n\n{\"id\":1}\n\n{\"id\":2}\n\n",
		},
		{
			name:  "json lines scalars",
			input: "1\n2.5\n\"hi\"\ntrue\nnull\n",
		},
		{
			name:  "json lines nested and dotted keys",
			input: "{\"a.b\":1,\"a\":{\"b\":2},\"tags\":[1,2]}\n{\"a.b\":3}\n",
		},
		{
			name:  "json lines empty objects",
			input: "{}\n{}\n",
		},
		{
			name:  "json lines mixed empty and non-empty objects",
			input: "{}\n{\"a\":1}\n{}\n",
		},
		{
			name:  "json lines duplicate exact key",
			input: "{\"id\":1,\"id\":2}\n",
		},
		{
			name:  "json lines case-different keys",
			input: "{\"id\":1,\"Id\":2}\n",
		},
		{
			name:  "standard array",
			input: `[{"id":1,"name":"Alice"},{"id":2,"name":"Bob"}]`,
		},
		{
			name:  "standard array multiline",
			input: "[\n  {\"id\": 1},\n  {\"id\": 2}\n]\n",
		},
		{
			name:  "standard object single line",
			input: `{"id":42,"value":3.14}`,
		},
		{
			name:  "standard object multiline",
			input: "{\n  \"id\": 42,\n  \"value\": 3.14\n}\n",
		},
		{
			name:  "standard scalar",
			input: "42\n",
		},
		{
			name:  "json lines arrays",
			input: "[1,2]\n[3,4]\n",
		},
		{
			name:  "single object with trailing whitespace",
			input: "  {\"id\":1}  \n\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
				return (&parser.JSONParser{}).Stream(strings.NewReader(tt.input), emit)
			})
			if err != nil {
				t.Fatalf("Stream failed: %v", err)
			}
			compareJSONWithParseBytes(t, []byte(tt.input), got)
		})
	}
}

func TestJSONParser_Stream_LongLine(t *testing.T) {
	long := strings.Repeat("x", 70*1024)
	input := fmt.Sprintf("{\"id\":1,\"data\":%q}\n{\"id\":2,\"data\":\"short\"}\n", long)

	got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
		return (&parser.JSONParser{}).Stream(strings.NewReader(input), emit)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if len(got.rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(got.rows))
	}
	if got.rows[0][1] != long {
		t.Errorf("long value length = %d, want %d", len(got.rows[0][1].(string)), len(long))
	}
	compareJSONWithParseBytes(t, []byte(input), got)
}

func TestJSONParser_Stream_LateColumnsAndWideningAcrossBatches(t *testing.T) {
	var b strings.Builder
	for i := 0; i < parser.StreamBatchSize+200; i++ {
		fmt.Fprintf(&b, "{\"id\":%d,\"value\":%d}\n", i, i)
	}
	b.WriteString("{\"id\":999999,\"value\":1.5,\"late\":\"here\"}\n")
	input := b.String()

	got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
		return (&parser.JSONParser{}).Stream(strings.NewReader(input), emit)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if got.batches < 2 {
		t.Fatalf("batches = %d, want at least 2", got.batches)
	}
	if len(got.columns) != 3 {
		t.Fatalf("columns = %#v, want 3 columns", got.columns)
	}
	if got.columns[1].Type != parser.TypeReal {
		t.Errorf("value type = %v, want REAL", got.columns[1].Type)
	}
	if got.columns[2].Name != "late" || got.columns[2].Type != parser.TypeText {
		t.Errorf("late column = %#v", got.columns[2])
	}
	if got.rows[0][2] != nil {
		t.Errorf("early row late = %v, want nil", got.rows[0][2])
	}
	if got.rows[len(got.rows)-1][2] != "here" {
		t.Errorf("last row late = %v, want here", got.rows[len(got.rows)-1][2])
	}
	compareJSONWithParseBytes(t, []byte(input), got)
}

func TestJSONParser_Stream_IntToTextAcrossBatches(t *testing.T) {
	var b strings.Builder
	for i := 0; i < parser.StreamBatchSize; i++ {
		fmt.Fprintf(&b, "{\"v\":%d}\n", i)
	}
	b.WriteString("{\"v\":\"text\"}\n")
	input := b.String()

	got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
		return (&parser.JSONParser{}).Stream(strings.NewReader(input), emit)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if got.batches != 2 {
		t.Fatalf("batches = %d, want 2", got.batches)
	}
	if got.columns[0].Type != parser.TypeText {
		t.Errorf("type = %v, want TEXT", got.columns[0].Type)
	}
	compareJSONWithParseBytes(t, []byte(input), got)
}

func TestJSONParser_Stream_BOM(t *testing.T) {
	bom := []byte{0xEF, 0xBB, 0xBF}
	tests := []struct {
		name  string
		input []byte
	}{
		{
			name:  "json lines",
			input: append(append([]byte(nil), bom...), []byte("{\"id\":1}\n{\"id\":2}\n")...),
		},
		{
			name:  "standard array",
			input: append(append([]byte(nil), bom...), []byte(`[{"id":1},{"id":2}]`)...),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
				return (&parser.JSONParser{}).Stream(bytes.NewReader(tt.input), emit)
			})
			if err != nil {
				t.Fatalf("Stream failed: %v", err)
			}
			if len(got.rows) != 2 {
				t.Fatalf("rows = %d, want 2", len(got.rows))
			}
		})
	}
}

func TestJSONParser_Stream_Errors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{"empty", "", "empty JSON data"},
		{"whitespace only", " \n\t\n", "empty JSON data"},
		{"empty array", "[]", "empty JSON data"},
		{"invalid line after valid", "{\"id\":1}\n{invalid}\n", "invalid JSON format"},
		{"invalid first line", "{invalid}", "invalid JSON format"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := collectStream(t, func(emit func(*parser.Batch) error) error {
				return (&parser.JSONParser{}).Stream(strings.NewReader(tt.input), emit)
			})
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

type countingReader struct {
	data     []byte
	pos      int
	maxChunk int
}

func (r *countingReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	limit := len(p)
	if r.maxChunk > 0 && limit > r.maxChunk {
		limit = r.maxChunk
	}
	remaining := len(r.data) - r.pos
	if limit > remaining {
		limit = remaining
	}
	n := copy(p[:limit], r.data[r.pos:r.pos+limit])
	r.pos += n
	return n, nil
}

func TestJSONParser_Stream_DoesNotReadAllBeforeFirstBatch(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&b, "{\"id\":%d,\"name\":\"value-%d\"}\n", i, i)
	}
	data := []byte(b.String())
	reader := &countingReader{data: data, maxChunk: 128}

	firstBatchRead := -1
	err := (&parser.JSONParser{}).Stream(reader, func(batch *parser.Batch) error {
		if firstBatchRead == -1 {
			firstBatchRead = reader.pos
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if firstBatchRead < 0 {
		t.Fatal("expected at least one batch")
	}
	if firstBatchRead >= len(data) {
		t.Errorf("first batch emitted after reading all %d bytes; stream buffered entire input", len(data))
	}
}

func TestCSVParser_Stream(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		options     parser.CSVOptions
		wantColumns []parser.Column
		wantRows    [][]any
		wantBatches int
	}{
		{
			name:  "simple csv",
			input: "id,name,age\n1,Alice,30\n2,Bob,25\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "name", Type: parser.TypeText},
				{Name: "age", Type: parser.TypeInteger},
			},
			wantRows: [][]any{
				{"1", "Alice", "30"},
				{"2", "Bob", "25"},
			},
		},
		{
			name:    "no header",
			input:   "1,Alice,30\n2,Bob,25\n",
			options: parser.CSVOptions{NoHeader: true},
			wantColumns: []parser.Column{
				{Name: "col1", Type: parser.TypeInteger},
				{Name: "col2", Type: parser.TypeText},
				{Name: "col3", Type: parser.TypeInteger},
			},
			wantRows: [][]any{
				{"1", "Alice", "30"},
				{"2", "Bob", "25"},
			},
		},
		{
			name:    "tsv",
			input:   "id\tname\n1\tAlice\n",
			options: parser.CSVOptions{Delimiter: '\t'},
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "name", Type: parser.TypeText},
			},
			wantRows: [][]any{{"1", "Alice"}},
		},
		{
			name:    "psv no header",
			input:   "1|Alice\n2|Bob\n",
			options: parser.CSVOptions{NoHeader: true, Delimiter: '|'},
			wantColumns: []parser.Column{
				{Name: "col1", Type: parser.TypeInteger},
				{Name: "col2", Type: parser.TypeText},
			},
			wantRows: [][]any{{"1", "Alice"}, {"2", "Bob"}},
		},
		{
			name:  "whitespace trimming and empty cells",
			input: " id , name ,note\n 1 , Alice , \n 2 , ,hi\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "name", Type: parser.TypeText},
				{Name: "note", Type: parser.TypeText},
			},
			wantRows: [][]any{
				{"1", "Alice", nil},
				{"2", nil, "hi"},
			},
		},
		{
			name:  "header only",
			input: "id,name\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeText},
				{Name: "name", Type: parser.TypeText},
			},
		},
		{
			name:  "all empty values are text",
			input: "id,note\n1,\n2,\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "note", Type: parser.TypeText},
			},
			wantRows: [][]any{{"1", nil}, {"2", nil}},
		},
		{
			name:  "quoted newline",
			input: "id,note\n1,\"hello\nworld\"\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "note", Type: parser.TypeText},
			},
			wantRows: [][]any{{"1", "hello\nworld"}},
		},
		{
			name:  "type widening int to real",
			input: "id,score\n1,10\n2,2.5\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "score", Type: parser.TypeReal},
			},
			wantRows: [][]any{{"1", "10"}, {"2", "2.5"}},
		},
		{
			name:  "type widening to text preserves raw strings",
			input: "id,value\n1,001\n2,text\n",
			wantColumns: []parser.Column{
				{Name: "id", Type: parser.TypeInteger},
				{Name: "value", Type: parser.TypeText},
			},
			wantRows: [][]any{{"1", "001"}, {"2", "text"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
				return (&parser.CSVParser{Options: tt.options}).Stream(strings.NewReader(tt.input), emit)
			})
			if err != nil {
				t.Fatalf("Stream failed: %v", err)
			}
			if !reflect.DeepEqual(got.columns, tt.wantColumns) {
				t.Errorf("columns = %#v, want %#v", got.columns, tt.wantColumns)
			}
			if !reflect.DeepEqual(got.rows, tt.wantRows) {
				t.Errorf("rows = %#v, want %#v", got.rows, tt.wantRows)
			}
			if tt.wantBatches > 0 && got.batches != tt.wantBatches {
				t.Errorf("batches = %d, want %d", got.batches, tt.wantBatches)
			}
		})
	}
}

func TestCSVParser_Stream_BOM(t *testing.T) {
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte("id,name\n1,Alice\n")...)
	got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
		return (&parser.CSVParser{}).Stream(bytes.NewReader(data), emit)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if len(got.columns) != 2 || got.columns[0].Name != "id" {
		t.Fatalf("columns = %#v", got.columns)
	}
	if !reflect.DeepEqual(got.rows, [][]any{{"1", "Alice"}}) {
		t.Errorf("rows = %#v", got.rows)
	}
}

func TestCSVParser_Stream_WideningAcrossBatches(t *testing.T) {
	var b strings.Builder
	b.WriteString("id,value\n")
	for i := 0; i < parser.StreamBatchSize+50; i++ {
		fmt.Fprintf(&b, "%d,%d\n", i, i)
	}
	b.WriteString("999999,text\n")

	got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
		return (&parser.CSVParser{}).Stream(strings.NewReader(b.String()), emit)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if got.batches != 2 {
		t.Fatalf("batches = %d, want 2", got.batches)
	}
	if got.columns[1].Type != parser.TypeText {
		t.Errorf("value type = %v, want TEXT", got.columns[1].Type)
	}
	if got.rows[len(got.rows)-1][1] != "text" {
		t.Errorf("last value = %v, want text", got.rows[len(got.rows)-1][1])
	}
}

func TestCSVParser_Stream_LongField(t *testing.T) {
	long := strings.Repeat("x", 70*1024)
	input := fmt.Sprintf("id,data\n1,%s\n", long)
	got, err := collectStream(t, func(emit func(*parser.Batch) error) error {
		return (&parser.CSVParser{}).Stream(strings.NewReader(input), emit)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if got.rows[0][1] != long {
		t.Errorf("long field length = %d, want %d", len(got.rows[0][1].(string)), len(long))
	}
}

func TestCSVParser_Stream_Errors(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"empty", ""},
		{"uneven fewer fields", "a,b\n1\n"},
		{"uneven more fields", "a,b\n1,2,3\n"},
		{"bad quote", "a,b\n1,\"unterminated\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, wantErr := parser.ParseCSVBytes([]byte(tt.input), parser.CSVOptions{})
			if wantErr == nil {
				t.Fatalf("ParseCSVBytes unexpectedly succeeded")
			}
			_, gotErr := collectStream(t, func(emit func(*parser.Batch) error) error {
				return (&parser.CSVParser{}).Stream(strings.NewReader(tt.input), emit)
			})
			if gotErr == nil {
				t.Fatalf("Stream expected error %q, got nil", wantErr)
			}
			if gotErr.Error() != wantErr.Error() {
				t.Errorf("Stream error = %q, ParseCSVBytes error = %q", gotErr, wantErr)
			}
		})
	}
}
