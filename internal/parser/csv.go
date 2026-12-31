package parser

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// CSVOptions configures CSV parsing behavior.
type CSVOptions struct {
	NoHeader  bool // If true, first row is data, not header
	Delimiter rune // Field delimiter (default: ',')
}

// CSVParser parses delimiter separated values (CSV, TSV, PSV).
type CSVParser struct {
	Options CSVOptions
}

// ParseBytes parses CSV from a byte slice.
func (p *CSVParser) ParseBytes(data []byte) (*ParsedData, error) {
	reader := csv.NewReader(bytes.NewReader(data))

	// Set custom delimiter if specified
	if p.Options.Delimiter != 0 {
		reader.Comma = p.Options.Delimiter
	}

	// Read all records first
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("failed to read CSV: %w", err)
	}

	if len(records) == 0 {
		return nil, fmt.Errorf("empty CSV data")
	}

	var header []string
	var rawRows [][]string

	if p.Options.NoHeader {
		// Generate column names: col1, col2, ...
		numCols := len(records[0])
		header = make([]string, numCols)
		for i := range header {
			header[i] = fmt.Sprintf("col%d", i+1)
		}
		rawRows = records
	} else {
		header = records[0]
		if len(records) > 1 {
			rawRows = records[1:]
		}
	}

	if len(header) == 0 {
		return nil, fmt.Errorf("empty CSV header")
	}

	// Infer column types from data
	columns := p.inferColumns(header, rawRows)

	// Convert rows to typed values
	rows := p.convertRows(rawRows, columns)

	return &ParsedData{
		Columns: columns,
		Rows:    rows,
	}, nil
}

// Stream parses CSV, TSV or PSV from r record by record, emitting batches of
// raw string values (empty cells become nil). Columns carry the types inferred
// so far so the database writer can keep widening them as more rows arrive.
func (p *CSVParser) Stream(r io.Reader, emit func(*Batch) error) error {
	reader := csv.NewReader(newBufferedReader(r))
	if p.Options.Delimiter != 0 {
		reader.Comma = p.Options.Delimiter
	}

	first, err := reader.Read()
	if err == io.EOF {
		return fmt.Errorf("empty CSV data")
	}
	if err != nil {
		return fmt.Errorf("failed to read CSV: %w", err)
	}

	var header []string
	var firstData []string
	if p.Options.NoHeader {
		header = make([]string, len(first))
		for i := range header {
			header[i] = fmt.Sprintf("col%d", i+1)
		}
		firstData = first
	} else {
		header = first
	}
	if len(header) == 0 {
		return fmt.Errorf("empty CSV header")
	}

	columns := make([]Column, len(header))
	for i, name := range header {
		columns[i] = Column{
			Name: strings.TrimSpace(name),
			Type: TypeNull,
		}
	}

	var rows [][]any
	emitted := false
	flush := func() error {
		if len(rows) == 0 && emitted {
			return nil
		}
		err := emit(&Batch{
			Columns: append([]Column(nil), columns...),
			Rows:    rows,
		})
		if err != nil {
			return err
		}
		rows = nil
		emitted = true
		return nil
	}

	addRecord := func(record []string) error {
		row := make([]any, len(columns))
		for j := range columns {
			if j >= len(record) {
				continue
			}
			val := strings.TrimSpace(record[j])
			if val == "" {
				continue
			}
			columns[j].Type = WidenType(columns[j].Type, classifyCSVValue(val))
			row[j] = val
		}
		rows = append(rows, row)
		if len(rows) >= StreamBatchSize {
			return flush()
		}
		return nil
	}

	if firstData != nil {
		if err := addRecord(firstData); err != nil {
			return err
		}
	}
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read CSV: %w", err)
		}
		if err := addRecord(record); err != nil {
			return err
		}
	}
	normalize := func() {
		for i := range columns {
			if columns[i].Type == TypeNull {
				columns[i].Type = TypeText
			}
		}
	}
	if len(rows) > 0 || !emitted {
		normalize()
		return flush()
	}
	for _, col := range columns {
		if col.Type == TypeNull {
			normalize()
			return emit(&Batch{
				Columns: append([]Column(nil), columns...),
				Rows:    nil,
			})
		}
	}
	return nil
}

func classifyCSVValue(val string) DataType {
	if _, err := strconv.ParseInt(val, 10, 64); err == nil {
		return TypeInteger
	}
	if _, err := strconv.ParseFloat(val, 64); err == nil {
		return TypeReal
	}
	return TypeText
}

// inferColumns infers column types from header and data rows.
func (p *CSVParser) inferColumns(header []string, rawRows [][]string) []Column {
	columns := make([]Column, len(header))

	for i, name := range header {
		columns[i] = Column{
			Name: strings.TrimSpace(name),
			Type: p.inferColumnType(i, rawRows),
		}
	}

	return columns
}

// inferColumnType infers the type of a column by examining its values.
func (p *CSVParser) inferColumnType(colIdx int, rawRows [][]string) DataType {
	typ := TypeNull
	for _, row := range rawRows {
		if colIdx >= len(row) {
			continue
		}

		val := strings.TrimSpace(row[colIdx])
		if val == "" {
			continue // Skip empty values for type inference
		}
		typ = WidenType(typ, classifyCSVValue(val))
	}
	if typ == TypeNull {
		return TypeText
	}
	return typ
}

// convertRows converts raw string rows to typed values.
func (p *CSVParser) convertRows(rawRows [][]string, columns []Column) [][]any {
	rows := make([][]any, len(rawRows))

	for i, rawRow := range rawRows {
		row := make([]any, len(columns))
		for j, col := range columns {
			if j >= len(rawRow) {
				row[j] = nil
				continue
			}

			val := strings.TrimSpace(rawRow[j])
			if val == "" {
				row[j] = nil
				continue
			}

			row[j] = p.convertValue(val, col.Type)
		}
		rows[i] = row
	}

	return rows
}

// convertValue converts a string value to the appropriate type.
func (p *CSVParser) convertValue(val string, dataType DataType) any {
	switch dataType {
	case TypeInteger:
		if v, err := strconv.ParseInt(val, 10, 64); err == nil {
			return v
		}
		return val
	case TypeReal:
		if v, err := strconv.ParseFloat(val, 64); err == nil {
			return v
		}
		return val
	default:
		return val
	}
}

// ParseCSVBytes parses CSV data from a byte slice.
func ParseCSVBytes(data []byte, options CSVOptions) (*ParsedData, error) {
	p := &CSVParser{Options: options}
	return p.ParseBytes(data)
}
