package input

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/kiki-ki/go-qo/internal/db"
	"github.com/kiki-ki/go-qo/internal/parser"
)

// stdinArg is the conventional CLI marker asking to read standard input.
const stdinArg = "-"

// LoaderOptions configures loader behavior.
type LoaderOptions struct {
	NoHeader bool // CSV: treat first row as data, not header
}

// Loader handles loading data into the database.
type Loader struct {
	db      *db.DB
	format  Format // forced format, or empty to resolve each input separately
	options *LoaderOptions
	tables  db.NameSet // distinct files can share a basename; a collision would fail the whole run
	renamed []string
}

// NewLoader creates a new Loader.
func NewLoader(database *db.DB, format Format, options *LoaderOptions) *Loader {
	if options == nil {
		options = &LoaderOptions{}
	}
	return &Loader{
		db:      database,
		format:  format,
		options: options,
	}
}

// SplitArgs separates the "-" stdin marker from file paths.
func SplitArgs(args []string) (filePaths []string, stdinRequested bool) {
	for _, arg := range args {
		if arg == stdinArg {
			stdinRequested = true
			continue
		}
		filePaths = append(filePaths, arg)
	}
	return filePaths, stdinRequested
}

// UseStdin reports whether stdin should be read for the given arguments.
//
// stdin is probed only when there is nothing else to read. The probe cannot
// tell an empty pipe from one that simply has not received data yet, so probing
// it while file arguments are present would risk blocking on a pipe that never
// reaches EOF. Pass "-" to read stdin alongside files.
func UseStdin(filePaths []string, stdinRequested bool) (bool, error) {
	if stdinRequested {
		return true, nil
	}
	if len(filePaths) > 0 {
		return false, nil
	}
	return hasStdinData()
}

// hasStdinData reports whether stdin is something other than a terminal.
// It cannot tell whether that source actually carries data; see UseStdin.
func hasStdinData() (bool, error) {
	stat, err := os.Stdin.Stat()
	if err != nil {
		return false, fmt.Errorf("failed to stat stdin: %w", err)
	}
	return (stat.Mode() & os.ModeCharDevice) == 0, nil
}

// LoadStdin loads data from stdin into the database.
// It returns the table name the data was loaded into.
func (l *Loader) LoadStdin(tableName string) (string, error) {
	return l.LoadReader(os.Stdin, tableName)
}

// LoadReader loads data from an io.Reader into the database.
// It returns the table name the data was loaded into.
func (l *Loader) LoadReader(r io.Reader, tableName string) (string, error) {
	rec := &readErrRecorder{r: r}
	tableName = l.tables.Claim(tableName)

	// A reader carries no path, so there is no extension to resolve from.
	parseErr, loadErr := l.stream(rec, tableName, l.formatFor(""))
	if rec.err != nil {
		return "", fmt.Errorf("failed to read input: %w", rec.err)
	}
	if parseErr != nil {
		return "", fmt.Errorf("failed to parse input: %w", parseErr)
	}
	if loadErr != nil {
		return "", fmt.Errorf("failed to load data: %w", loadErr)
	}
	return tableName, nil
}

// LoadFiles loads data from files into the database.
// It returns the table name each file was loaded into, in the order given.
func (l *Loader) LoadFiles(filePaths []string) ([]string, error) {
	tableNames := make([]string, 0, len(filePaths))

	for _, path := range filePaths {
		tableName, err := l.loadFile(path)
		if err != nil {
			return nil, err
		}
		tableNames = append(tableNames, tableName)
	}

	return tableNames, nil
}

func (l *Loader) loadFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("failed to parse %s: failed to read file %s: %w", path, path, err)
	}
	defer func() { _ = file.Close() }()

	rec := &readErrRecorder{r: file}
	tableName := l.tables.Claim(db.TableNameFromPath(path))

	parseErr, loadErr := l.stream(rec, tableName, l.formatFor(path))
	if rec.err != nil {
		return "", fmt.Errorf("failed to parse %s: failed to read file %s: %w", path, path, rec.err)
	}
	if parseErr != nil {
		return "", fmt.Errorf("failed to parse %s: %w", path, parseErr)
	}
	if loadErr != nil {
		return "", fmt.Errorf("failed to load table %s: %w", tableName, loadErr)
	}
	return tableName, nil
}

// Renamed describes each column renamed so far, so callers can warn about it.
func (l *Loader) Renamed() []string {
	return l.renamed
}

type writeError struct {
	err error
}

func (e *writeError) Error() string { return e.err.Error() }
func (e *writeError) Unwrap() error { return e.err }

func (l *Loader) stream(r io.Reader, tableName string, format Format) (parseErr, loadErr error) {
	writer := l.db.NewTableWriter(tableName)
	emit := func(batch *parser.Batch) error {
		if err := writer.WriteBatch(batch.Columns, batch.Rows); err != nil {
			return &writeError{err: err}
		}
		return nil
	}

	switch format {
	case FormatJSON:
		parseErr = (&parser.JSONParser{}).Stream(r, emit)
	case FormatCSV:
		parseErr = (&parser.CSVParser{
			Options: parser.CSVOptions{NoHeader: l.options.NoHeader},
		}).Stream(r, emit)
	case FormatTSV:
		parseErr = (&parser.CSVParser{
			Options: parser.CSVOptions{NoHeader: l.options.NoHeader, Delimiter: '\t'},
		}).Stream(r, emit)
	case FormatPSV:
		parseErr = (&parser.CSVParser{
			Options: parser.CSVOptions{NoHeader: l.options.NoHeader, Delimiter: '|'},
		}).Stream(r, emit)
	default:
		parseErr = fmt.Errorf("unsupported format: %s", format)
	}

	if parseErr != nil {
		_ = writer.Abort()
		var we *writeError
		if errors.As(parseErr, &we) {
			return nil, we.err
		}
		return parseErr, nil
	}
	if err := writer.Commit(); err != nil {
		_ = writer.Abort()
		return nil, err
	}
	l.renamed = append(l.renamed, writer.Renamed()...)
	return nil, nil
}

// formatFor resolves the format to parse an input with. A forced format applies
// to everything, so files whose extension disagrees with their contents stay
// loadable. Otherwise the extension decides, and whatever it cannot answer for
// is read as JSON.
func (l *Loader) formatFor(path string) Format {
	if l.format != "" {
		return l.format
	}
	if format := FormatFromPath(path); format != "" {
		return format
	}
	return FormatJSON
}

type readErrRecorder struct {
	r   io.Reader
	err error
}

func (r *readErrRecorder) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && err != io.EOF && r.err == nil {
		r.err = err
	}
	return n, err
}
