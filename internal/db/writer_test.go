package db_test

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/kiki-ki/go-qo/internal/db"
	"github.com/kiki-ki/go-qo/internal/parser"
	"github.com/kiki-ki/go-qo/internal/testutil"
)

func queryStrings(t *testing.T, database *db.DB, query string) []string {
	t.Helper()
	rows, err := database.Query(query)
	if err != nil {
		t.Fatalf("query %q failed: %v", query, err)
	}
	defer func() { _ = rows.Close() }()

	var out []string
	for rows.Next() {
		var value any
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan failed: %v", err)
		}
		switch v := value.(type) {
		case []byte:
			value = string(v)
		}
		out = append(out, stringsValue(value))
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows error: %v", err)
	}
	return out
}

func stringsValue(value any) string {
	switch v := value.(type) {
	case nil:
		return "NULL"
	case string:
		return v
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", v)
	}
}

func TestTableWriter_LateColumnsAndTypeEvolution(t *testing.T) {
	database, err := db.New()
	if err != nil {
		t.Fatalf("failed to create db: %v", err)
	}
	testutil.CloseDB(t, database)

	writer := database.NewTableWriter("items")
	if err := writer.WriteBatch(
		[]parser.Column{
			{Name: "id", Type: parser.TypeInteger},
			{Name: "value", Type: parser.TypeInteger},
		},
		[][]any{{int64(1), "001"}, {int64(2), "002"}},
	); err != nil {
		t.Fatalf("first WriteBatch failed: %v", err)
	}
	// "001" was staged untyped; widening value to TEXT must keep its leading zeros.
	if err := writer.WriteBatch(
		[]parser.Column{
			{Name: "id", Type: parser.TypeInteger},
			{Name: "value", Type: parser.TypeText},
			{Name: "extra", Type: parser.TypeReal},
		},
		[][]any{{int64(3), "text", 3.5}},
	); err != nil {
		t.Fatalf("second WriteBatch failed: %v", err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	got := queryStrings(t, database, "SELECT value FROM items ORDER BY id")
	want := []string{"001", "002", "text"}
	if !slices.Equal(got, want) {
		t.Errorf("values = %q, want %q", got, want)
	}
	got = queryStrings(t, database, "SELECT typeof(extra) FROM items ORDER BY id")
	want = []string{"null", "null", "real"}
	if !slices.Equal(got, want) {
		t.Errorf("extra types = %q, want %q", got, want)
	}
}

func TestTableWriter_WideningIntToRealAndText(t *testing.T) {
	database, err := db.New()
	if err != nil {
		t.Fatalf("failed to create db: %v", err)
	}
	testutil.CloseDB(t, database)

	writer := database.NewTableWriter("numbers")
	if err := writer.WriteBatch(
		[]parser.Column{{Name: "n", Type: parser.TypeInteger}},
		[][]any{{int64(1)}},
	); err != nil {
		t.Fatalf("first WriteBatch failed: %v", err)
	}
	if err := writer.WriteBatch(
		[]parser.Column{{Name: "n", Type: parser.TypeReal}},
		[][]any{{float64(2.5)}},
	); err != nil {
		t.Fatalf("second WriteBatch failed: %v", err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	got := queryStrings(t, database, "SELECT typeof(n) FROM numbers ORDER BY n")
	want := []string{"real", "real"}
	if !slices.Equal(got, want) {
		t.Errorf("types = %q, want %q", got, want)
	}
	got = queryStrings(t, database, "SELECT n FROM numbers ORDER BY n")
	want = []string{"1", "2.5"}
	if !slices.Equal(got, want) {
		t.Errorf("values = %q, want %q", got, want)
	}

	writer = database.NewTableWriter("mixed")
	if err := writer.WriteBatch(
		[]parser.Column{{Name: "v", Type: parser.TypeInteger}},
		[][]any{{int64(1)}},
	); err != nil {
		t.Fatalf("first WriteBatch failed: %v", err)
	}
	if err := writer.WriteBatch(
		[]parser.Column{{Name: "v", Type: parser.TypeText}},
		[][]any{{"text"}},
	); err != nil {
		t.Fatalf("second WriteBatch failed: %v", err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	got = queryStrings(t, database, "SELECT v FROM mixed ORDER BY rowid")
	want = []string{"1", "text"}
	if !slices.Equal(got, want) {
		t.Errorf("values = %q, want %q", got, want)
	}
}

func TestTableWriter_RenamedColumnsWithLateDuplicate(t *testing.T) {
	database, err := db.New()
	if err != nil {
		t.Fatalf("failed to create db: %v", err)
	}
	testutil.CloseDB(t, database)

	writer := database.NewTableWriter("t")
	if err := writer.WriteBatch(
		[]parser.Column{{Name: "a", Type: parser.TypeInteger}},
		[][]any{{int64(1)}},
	); err != nil {
		t.Fatalf("first WriteBatch failed: %v", err)
	}
	if err := writer.WriteBatch(
		[]parser.Column{
			{Name: "a", Type: parser.TypeInteger},
			{Name: "A", Type: parser.TypeInteger},
			{Name: "a_2", Type: parser.TypeInteger},
		},
		[][]any{{int64(2), int64(3), int64(4)}},
	); err != nil {
		t.Fatalf("second WriteBatch failed: %v", err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	got := queryStrings(t, database, "SELECT IFNULL(a, 'NULL') || ',' || IFNULL(A_3, 'NULL') || ',' || IFNULL(a_2, 'NULL') FROM t ORDER BY rowid")
	want := []string{"1,NULL,NULL", "2,3,4"}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
	wantWarnings := []string{`column "A" in table t renamed to "A_3"`}
	if got := writer.Renamed(); !slices.Equal(got, wantWarnings) {
		t.Errorf("Renamed() = %q, want %q", got, wantWarnings)
	}
}

func TestTableWriter_HeaderOnlyAndAbort(t *testing.T) {
	database, err := db.New()
	if err != nil {
		t.Fatalf("failed to create db: %v", err)
	}
	testutil.CloseDB(t, database)

	writer := database.NewTableWriter("empty")
	if err := writer.WriteBatch(
		[]parser.Column{{Name: "id", Type: parser.TypeNull}},
		nil,
	); err != nil {
		t.Fatalf("WriteBatch failed: %v", err)
	}
	if err := writer.Commit(); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	got := queryStrings(t, database, "SELECT typeof(id) FROM empty")
	if len(got) != 0 {
		t.Errorf("expected no rows, got %q", got)
	}

	aborted := database.NewTableWriter("aborted")
	if err := aborted.WriteBatch(
		[]parser.Column{{Name: "id", Type: parser.TypeInteger}},
		[][]any{{int64(1)}},
	); err != nil {
		t.Fatalf("WriteBatch failed: %v", err)
	}
	if err := aborted.Abort(); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	got = queryStrings(t, database, "SELECT COUNT(*) FROM sqlite_master WHERE name LIKE '__qo_%'")
	if !slices.Equal(got, []string{"0"}) {
		t.Errorf("leftover internal tables: %q", got)
	}
	got = queryStrings(t, database, "SELECT COUNT(*) FROM sqlite_master WHERE name = 'aborted'")
	if !slices.Equal(got, []string{"0"}) {
		t.Errorf("aborted table exists: %q", got)
	}
}
