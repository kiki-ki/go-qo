package db

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"github.com/kiki-ki/go-qo/internal/parser"
)

// DB wraps sql.DB with additional functionality.
type DB struct {
	*sql.DB
	path      string
	closeOnce sync.Once
	closeErr  error
}

// New creates a new in-memory SQLite database.
func New() (*DB, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	return &DB{DB: db}, nil
}

// NewTemp creates a disk-backed SQLite database in a temporary file. Close
// removes the file and its SQLite sidecar files.
func NewTemp() (*DB, error) {
	file, err := os.CreateTemp("", "qo-*.sqlite")
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary database: %w", err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("failed to create temporary database: %w", err)
	}

	query := url.Values{}
	query.Add("_pragma", "journal_mode(OFF)")
	query.Add("_pragma", "synchronous(OFF)")
	query.Add("_pragma", "temp_store(FILE)")
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}).String()

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		_ = removeDBFiles(path)
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	database := &DB{DB: sqlDB, path: path}
	if err := sqlDB.Ping(); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	return database, nil
}

// Close closes the database and removes its temporary files, if any.
func (db *DB) Close() error {
	db.closeOnce.Do(func() {
		var errs []error
		if err := db.DB.Close(); err != nil {
			errs = append(errs, err)
		}
		if db.path != "" {
			if err := removeDBFiles(db.path); err != nil {
				errs = append(errs, err)
			}
		}
		db.closeErr = errors.Join(errs...)
	})
	return db.closeErr
}

func removeDBFiles(path string) error {
	var errs []error
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// LoadData loads parsed data into a table.
func (db *DB) LoadData(tableName string, data *parser.ParsedData) error {
	if err := db.createTable(tableName, data.Columns); err != nil {
		return err
	}
	return db.insertRows(tableName, data.Columns, data.Rows)
}

// UniqueColumns renames columns SQLite would reject as duplicates, such as JSON
// keys "id" and "Id" or several empty cells in a CSV header.
func UniqueColumns(columns []parser.Column) []parser.Column {
	var names NameSet
	renamed := slices.Clone(columns)
	// Reserve every original name before suffixing, so a duplicate "ID" never
	// takes "id_2" from a column that was named "id_2" in the input.
	duplicate := make([]bool, len(columns))
	for i, col := range columns {
		duplicate[i] = !names.Reserve(col.Name)
	}
	for i, col := range columns {
		if duplicate[i] {
			renamed[i].Name = names.Claim(col.Name)
		}
	}
	return renamed
}

func quoteIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (db *DB) unusedTableName(base string) (string, error) {
	for i := 0; ; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s_%d", base, i)
		}
		var count int
		err := db.QueryRow(
			"SELECT COUNT(*) FROM sqlite_master WHERE type IN ('table', 'view') AND lower(name) = lower(?)",
			name,
		).Scan(&count)
		if err != nil {
			return "", fmt.Errorf("failed to check table name %s: %w", name, err)
		}
		if count == 0 {
			return name, nil
		}
	}
}

func (db *DB) dropTable(name string) error {
	if _, err := db.Exec("DROP TABLE IF EXISTS " + quoteIdentifier(name)); err != nil {
		return fmt.Errorf("failed to drop table %s: %w", name, err)
	}
	return nil
}

// createTable creates a table with the given columns.
func (db *DB) createTable(tableName string, columns []parser.Column) error {
	colDefs := make([]string, len(columns))
	for i, col := range columns {
		colDefs[i] = fmt.Sprintf("%s %s", quoteIdentifier(col.Name), col.Type.String())
	}

	createSQL := fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdentifier(tableName), strings.Join(colDefs, ", "))
	if _, err := db.Exec(createSQL); err != nil {
		return fmt.Errorf("failed to create table %s: %w", tableName, err)
	}
	return nil
}

// insertRows inserts all rows into the table using a transaction.
func (db *DB) insertRows(tableName string, columns []parser.Column, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	placeholders := make([]string, len(columns))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	insertSQL := fmt.Sprintf("INSERT INTO %s VALUES (%s)", quoteIdentifier(tableName), strings.Join(placeholders, ", "))

	stmt, err := tx.Prepare(insertSQL)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("failed to prepare insert statement: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for i, row := range rows {
		if _, err := stmt.Exec(row...); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("failed to insert row %d: %w", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// TableNameFromPath generates a table name from a file path.
//
// Anything SQLite would reject in an unquoted identifier becomes "_", so the
// name qo reports can be pasted straight into a query. Names are not unique
// across paths; callers loading several files resolve collisions themselves.
func TableNameFromPath(path string) string {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))

	// SQLite identifiers allow ASCII letters, digits and "_", plus any byte
	// above ASCII, which keeps non-ASCII filenames intact.
	name = strings.Map(func(r rune) rune {
		if r == '_' || r >= utf8.RuneSelf ||
			r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, name)

	// An identifier can be neither empty nor digit-initial.
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		name = "_" + name
	}
	return name
}
