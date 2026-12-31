package db

import (
	"fmt"
	"strings"

	"github.com/kiki-ki/go-qo/internal/parser"
)

// TableWriter streams batches of rows into a table. Rows are staged in an
// untyped (BLOB affinity) SQLite table so values keep their exact input form
// while column types evolve. Commit creates the final table with the inferred
// column types and lets SQLite apply their affinity in one SQL copy.
type TableWriter struct {
	db          *DB
	tableName   string
	stagingName string
	columns     []parser.Column
	stagedCols  int
	renamed     []string
	finished    bool
}

// NewTableWriter creates a streaming writer for tableName.
func (db *DB) NewTableWriter(tableName string) *TableWriter {
	return &TableWriter{db: db, tableName: tableName}
}

func stagingColumnName(index int) string {
	return fmt.Sprintf("c%d", index)
}

// WriteBatch adds rows aligned to columns. columns lists every column seen so
// far in discovery order; columns that are new since the previous batch are
// added to the staging table with ALTER TABLE.
func (w *TableWriter) WriteBatch(columns []parser.Column, rows [][]any) error {
	if w.finished {
		return fmt.Errorf("table writer for %s already finished", w.tableName)
	}
	if err := w.mergeColumns(columns); err != nil {
		return err
	}
	if len(w.columns) == 0 {
		if len(rows) > 0 {
			return fmt.Errorf("cannot write rows to table %s without columns", w.tableName)
		}
		return nil
	}
	if err := w.ensureStaging(); err != nil {
		return err
	}
	for start := 0; start < len(rows); start += parser.StreamBatchSize {
		end := min(start+parser.StreamBatchSize, len(rows))
		if err := w.insertRows(rows[start:end], start); err != nil {
			return err
		}
	}
	return nil
}

func (w *TableWriter) mergeColumns(columns []parser.Column) error {
	if len(columns) < len(w.columns) {
		return fmt.Errorf("batch has %d columns, want at least %d for table %s", len(columns), len(w.columns), w.tableName)
	}
	for i, col := range columns {
		if i < len(w.columns) {
			if w.columns[i].Name != col.Name {
				return fmt.Errorf("column %d in table %s changed from %q to %q", i, w.tableName, w.columns[i].Name, col.Name)
			}
			w.columns[i].Type = parser.WidenType(w.columns[i].Type, col.Type)
			continue
		}
		w.columns = append(w.columns, parser.Column{Name: col.Name, Type: col.Type})
	}
	return nil
}

func (w *TableWriter) ensureStaging() error {
	if w.stagingName == "" {
		name, err := w.db.unusedTableName("__qo_stage_" + w.tableName)
		if err != nil {
			return err
		}
		defs := make([]string, len(w.columns))
		for i := range w.columns {
			defs[i] = fmt.Sprintf("%s BLOB", quoteIdentifier(stagingColumnName(i)))
		}
		createSQL := fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdentifier(name), strings.Join(defs, ", "))
		if _, err := w.db.Exec(createSQL); err != nil {
			return fmt.Errorf("failed to create table %s: %w", w.tableName, err)
		}
		w.stagingName = name
		w.stagedCols = len(w.columns)
		return nil
	}
	for i := w.stagedCols; i < len(w.columns); i++ {
		alterSQL := fmt.Sprintf(
			"ALTER TABLE %s ADD COLUMN %s BLOB",
			quoteIdentifier(w.stagingName),
			quoteIdentifier(stagingColumnName(i)),
		)
		if _, err := w.db.Exec(alterSQL); err != nil {
			return fmt.Errorf("failed to add column %s to table %s: %w", w.columns[i].Name, w.tableName, err)
		}
	}
	w.stagedCols = len(w.columns)
	return nil
}

func (w *TableWriter) insertRows(rows [][]any, offset int) error {
	width := len(w.columns)
	placeholders := make([]string, width)
	for i := range placeholders {
		placeholders[i] = "?"
	}
	insertSQL := fmt.Sprintf(
		"INSERT INTO %s VALUES (%s)",
		quoteIdentifier(w.stagingName),
		strings.Join(placeholders, ", "),
	)

	tx, err := w.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	stmt, err := tx.Prepare(insertSQL)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("failed to prepare insert statement: %w", err)
	}
	for i, row := range rows {
		if len(row) > width {
			_ = stmt.Close()
			_ = tx.Rollback()
			return fmt.Errorf("row %d has %d values, want at most %d for table %s", offset+i, len(row), width, w.tableName)
		}
		args := row
		if len(row) < width {
			padded := make([]any, width)
			copy(padded, row)
			args = padded
		}
		if _, err := stmt.Exec(args...); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			return fmt.Errorf("failed to insert row %d: %w", offset+i, err)
		}
	}
	if err := stmt.Close(); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("failed to close insert statement: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

// Commit creates the final table with unique column names and inferred types.
func (w *TableWriter) Commit() error {
	if w.finished {
		return fmt.Errorf("table writer for %s already finished", w.tableName)
	}
	if len(w.columns) == 0 || w.stagingName == "" {
		return fmt.Errorf("no data written for table %s", w.tableName)
	}

	finalCols := UniqueColumns(w.columns)
	for i := range finalCols {
		if finalCols[i].Type == parser.TypeNull {
			finalCols[i].Type = parser.TypeText
		}
	}
	var renamed []string
	for i, col := range finalCols {
		if from := w.columns[i].Name; col.Name != from {
			renamed = append(renamed, fmt.Sprintf("column %q in table %s renamed to %q", from, w.tableName, col.Name))
		}
	}

	finalTemp, err := w.db.unusedTableName("__qo_final_" + w.tableName)
	if err != nil {
		return err
	}
	defs := make([]string, len(finalCols))
	names := make([]string, len(finalCols))
	stagingCols := make([]string, len(finalCols))
	for i, col := range finalCols {
		defs[i] = fmt.Sprintf("%s %s", quoteIdentifier(col.Name), col.Type.String())
		names[i] = quoteIdentifier(col.Name)
		stagingCols[i] = quoteIdentifier(stagingColumnName(i))
	}
	createSQL := fmt.Sprintf("CREATE TABLE %s (%s)", quoteIdentifier(finalTemp), strings.Join(defs, ", "))
	copySQL := fmt.Sprintf(
		"INSERT INTO %s (%s) SELECT %s FROM %s",
		quoteIdentifier(finalTemp),
		strings.Join(names, ", "),
		strings.Join(stagingCols, ", "),
		quoteIdentifier(w.stagingName),
	)
	renameSQL := fmt.Sprintf(
		"ALTER TABLE %s RENAME TO %s",
		quoteIdentifier(finalTemp),
		quoteIdentifier(w.tableName),
	)

	tx, err := w.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	rollback := func(cause error) error {
		_ = tx.Rollback()
		_ = w.db.dropTable(finalTemp)
		return cause
	}
	if _, err := tx.Exec(createSQL); err != nil {
		return rollback(fmt.Errorf("failed to create table %s: %w", w.tableName, err))
	}
	if _, err := tx.Exec(copySQL); err != nil {
		return rollback(fmt.Errorf("failed to load data into table %s: %w", w.tableName, err))
	}
	if _, err := tx.Exec("DROP TABLE " + quoteIdentifier(w.stagingName)); err != nil {
		return rollback(fmt.Errorf("failed to drop staging table: %w", err))
	}
	if _, err := tx.Exec(renameSQL); err != nil {
		return rollback(fmt.Errorf("failed to create table %s: %w", w.tableName, err))
	}
	if err := tx.Commit(); err != nil {
		return rollback(fmt.Errorf("failed to commit transaction: %w", err))
	}
	w.renamed = renamed
	w.finished = true
	return nil
}

// Abort removes the staging table after a failed load.
func (w *TableWriter) Abort() error {
	if w.finished {
		return nil
	}
	w.finished = true
	if w.stagingName == "" {
		return nil
	}
	name := w.stagingName
	w.stagingName = ""
	return w.db.dropTable(name)
}

// Renamed describes each column renamed during Commit.
func (w *TableWriter) Renamed() []string {
	return w.renamed
}
