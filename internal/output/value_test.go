package output_test

import (
	"encoding/json"
	"testing"

	"github.com/kiki-ki/go-qo/internal/output"
)

func TestFormatValueForDisplay(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  string
	}{
		{"nil", nil, "(NULL)"},
		{"string", "hello", "hello"},
		{"int", 42, "42"},
		{"int64", int64(100), "100"},
		{"float64 whole", float64(5), "5"},
		{"float64 decimal", 3.14, "3.14"},
		{"bytes", []byte("test"), "test"},
		{"bool true", true, "true"},
		{"bool false", false, "false"},
		{"newline", "line1\nline2", "line1\\nline2"},
		{"tab", "col1\tcol2", "col1\\tcol2"},
		{"carriage return", "a\rb", "a\\rb"},
		{"crlf", "a\r\nb", "a\\r\\nb"},
		{"multiple spaces", "a    b", "a b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := output.FormatValueForDisplay(tt.input)
			if got != tt.want {
				t.Errorf("FormatValueForDisplay(%v) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestFormatValueRaw(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  string
	}{
		{"nil", nil, "(NULL)"},
		{"string", "hello", "hello"},
		{"newline", "line1\nline2", "line1\\nline2"},
		{"tab", "col1\tcol2", "col1\\tcol2"},
		{"carriage return", "a\rb", "a\\rb"},
		{"crlf", "a\r\nb", "a\\r\\nb"},
		{"multiple spaces", "a    b", "a b"},
		{"bytes with control chars", []byte("a\tb\nc"), "a\\tb\\nc"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := output.FormatValueRaw(tt.input)
			if got != tt.want {
				t.Errorf("FormatValueRaw(%v) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}

	// Test no truncation
	long := string(make([]byte, 300))
	got := output.FormatValueRaw(long)
	if len(got) != 300 {
		t.Errorf("FormatValueRaw should not truncate, got length %d", len(got))
	}
}

func TestNormalizeValue(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  any
	}{
		{"nil", nil, nil},
		{"string", "hello", "hello"},
		{"bytes", []byte("test"), "test"},
		{"float64 whole", float64(5), int64(5)},
		{"float64 decimal", 3.14, 3.14},
		{"int", 42, 42},
		{"text in square brackets", "[INFO] server started", "[INFO] server started"},
		{"text in curly brackets", "{name} is missing", "{name} is missing"},
		{"text after JSON", "[1] job done", "[1] job done"},
		{"bytes in square brackets", []byte("[INFO] ready"), "[INFO] ready"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := output.NormalizeValue(tt.input)
			if got != tt.want {
				t.Errorf("NormalizeValue(%v) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestNormalizeValue_JSONParsing(t *testing.T) {
	tests := []struct {
		name     string
		input    any
		wantType string
	}{
		{"JSON object string", `{"name":"Alice"}`, "map"},
		{"JSON array string", `["a","b"]`, "slice"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := output.NormalizeValue(tt.input)
			switch tt.wantType {
			case "map":
				if _, ok := got.(map[string]any); !ok {
					t.Errorf("expected map[string]any, got %T", got)
				}
			case "slice":
				if _, ok := got.([]any); !ok {
					t.Errorf("expected []any, got %T", got)
				}
			}
		})
	}
}

func TestNormalizeValue_JSONParsingExactNumbers(t *testing.T) {
	input := `{"big":9223372036854775807,"list":[9223372036854775806],"precise":0.12345678901234567890123456789}`

	got := output.NormalizeValue(input)
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal normalized JSON: %v", err)
	}
	if string(encoded) != input {
		t.Errorf("nested JSON numbers changed: got %s, want %s", encoded, input)
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{"short string", "hello", 10, "hello"},
		{"exact length", "hello", 5, "hello"},
		{"long string", "hello world", 8, "hello w…"},
		{"unicode", "こんにちは世界", 5, "こんにち…"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := output.Truncate(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("Truncate(%q, %d) = %q, want %q", tt.input, tt.maxLen, got, tt.want)
			}
		})
	}
}
