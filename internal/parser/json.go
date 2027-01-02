package parser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"

	"github.com/tidwall/gjson"
)

// scalarColumnName is the column non-object items (numbers, strings, arrays)
// are stored under, since they have no key of their own.
const scalarColumnName = "value"

// JSONParser parses JSON and JSON Lines input.
type JSONParser struct{}

// ParseBytes parses JSON or JSON Lines from a byte slice.
func (p *JSONParser) ParseBytes(data []byte) (*ParsedData, error) {
	var items []gjson.Result
	var err error

	if gjson.ValidBytes(data) {
		items = p.parseJSON(data)
	} else {
		items, err = p.parseJSONLines(data)
		if err != nil {
			return nil, err
		}
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("empty JSON data")
	}

	columns := p.extractColumns(items)
	rows := p.extractRows(items, columns)

	return &ParsedData{
		Columns: columns,
		Rows:    rows,
	}, nil
}

// Stream parses JSON or JSON Lines from r, emitting batches of rows. JSON Lines
// is read line by line without buffering the whole input; standard JSON arrays
// and multi-line objects fall back to ParseBytes.
func (p *JSONParser) Stream(r io.Reader, emit func(*Batch) error) error {
	br := newBufferedReader(r)

	var prefix bytes.Buffer
	var firstLine []byte
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			prefix.Write(line)
			if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
				firstLine = trimmed
				break
			}
		}
		if err != nil {
			if err == io.EOF {
				return fmt.Errorf("empty JSON data")
			}
			return err
		}
	}

	fallback := false
	if firstLine[0] == '[' {
		if !gjson.ValidBytes(firstLine) {
			fallback = true
		} else {
			more, err := hasMoreData(br)
			if err != nil {
				return err
			}
			// A single standard array expands into one row per element, so it
			// must keep using the standard parser.
			fallback = !more
		}
	} else if !gjson.ValidBytes(firstLine) {
		fallback = true
	}

	if fallback {
		rest, err := io.ReadAll(br)
		if err != nil {
			return err
		}
		data := make([]byte, 0, prefix.Len()+len(rest))
		data = append(data, prefix.Bytes()...)
		data = append(data, rest...)
		parsed, err := p.ParseBytes(data)
		if err != nil {
			return err
		}
		return emit(&Batch{Columns: parsed.Columns, Rows: parsed.Rows})
	}

	return p.streamJSONLines(br, firstLine, emit)
}

// hasMoreData reports whether br contains a non-whitespace byte.
func hasMoreData(br *bufio.Reader) (bool, error) {
	for {
		b, err := br.ReadByte()
		if err != nil {
			if err == io.EOF {
				return false, nil
			}
			return false, err
		}
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			if err := br.UnreadByte(); err != nil {
				return false, err
			}
			return true, nil
		}
	}
}

func (p *JSONParser) streamJSONLines(br *bufio.Reader, firstLine []byte, emit func(*Batch) error) error {
	var columns []Column
	index := make(map[string]int)
	var rows [][]any
	count := 0

	flush := func() error {
		if len(rows) == 0 {
			return nil
		}
		width := len(columns)
		for i := range rows {
			if len(rows[i]) < width {
				padded := make([]any, width)
				copy(padded, rows[i])
				rows[i] = padded
			}
		}
		err := emit(&Batch{
			Columns: append([]Column(nil), columns...),
			Rows:    rows,
		})
		if err != nil {
			return err
		}
		rows = nil
		return nil
	}

	process := func(line []byte) error {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			return nil
		}
		if !gjson.ValidBytes(line) {
			return fmt.Errorf("invalid JSON format")
		}
		rows = append(rows, p.streamRow(gjson.ParseBytes(line), &columns, index))
		count++
		if len(rows) >= StreamBatchSize && len(columns) > 0 {
			return flush()
		}
		return nil
	}

	if err := process(firstLine); err != nil {
		return err
	}
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if perr := process(line); perr != nil {
				return perr
			}
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
	}

	if count == 0 {
		return fmt.Errorf("empty JSON data")
	}
	if len(columns) == 0 {
		columns = []Column{{Name: scalarColumnName, Type: TypeText}}
	}
	return flush()
}

func (p *JSONParser) streamRow(item gjson.Result, columns *[]Column, index map[string]int) []any {
	addKey := func(k string, t DataType) {
		if idx, exists := index[k]; exists {
			(*columns)[idx].Type = WidenType((*columns)[idx].Type, t)
			return
		}
		index[k] = len(*columns)
		*columns = append(*columns, Column{Name: k, Type: t})
	}

	if !item.IsObject() {
		addKey(scalarColumnName, p.inferType(item))
		row := make([]any, len(*columns))
		row[index[scalarColumnName]] = p.extractValue(item)
		return row
	}

	item.ForEach(func(key, value gjson.Result) bool {
		addKey(key.String(), p.inferType(value))
		return true
	})
	row := make([]any, len(*columns))
	item.ForEach(func(key, value gjson.Result) bool {
		if i, ok := index[key.String()]; ok {
			row[i] = p.extractValue(value)
		}
		return true
	})
	return row
}

// parseJSON parses standard JSON format.
func (p *JSONParser) parseJSON(data []byte) []gjson.Result {
	result := gjson.ParseBytes(data)
	if result.IsArray() {
		return result.Array()
	}
	return []gjson.Result{result}
}

// parseJSONLines parses JSON Lines format.
func (p *JSONParser) parseJSONLines(data []byte) ([]gjson.Result, error) {
	var items []gjson.Result
	var parseErr error
	gjson.ForEachLine(string(data), func(line gjson.Result) bool {
		if !gjson.Valid(line.Raw) {
			parseErr = fmt.Errorf("invalid JSON format")
			return false
		}
		items = append(items, line)
		return true
	})
	return items, parseErr
}

// extractColumns extracts column definitions from items.
func (p *JSONParser) extractColumns(items []gjson.Result) []Column {
	keyMap := make(map[string]int)
	var columns []Column

	addKey := func(k string, t DataType) {
		if idx, exists := keyMap[k]; exists {
			columns[idx].Type = WidenType(columns[idx].Type, t)
			return
		}
		keyMap[k] = len(columns)
		columns = append(columns, Column{Name: k, Type: t})
	}

	for _, item := range items {
		// gjson runs ForEach once on a non-object, yielding an empty key, so
		// scalars and arrays have to be routed to the scalar column instead.
		if !item.IsObject() {
			addKey(scalarColumnName, p.inferType(item))
			continue
		}
		item.ForEach(func(key, value gjson.Result) bool {
			addKey(key.String(), p.inferType(value))
			return true
		})
	}

	if len(columns) == 0 {
		columns = []Column{{Name: scalarColumnName, Type: TypeText}}
	}

	return columns
}

func integerValue(val gjson.Result) (int64, bool) {
	// Large integer literals can round past MaxInt64 as floats.
	if n, err := strconv.ParseInt(val.Raw, 10, 64); err == nil {
		return n, true
	}
	// Keep accepting integral decimal and exponent forms.
	f := val.Float()
	if f < -(1<<63) || f >= 1<<63 {
		return 0, false
	}
	return int64(f), float64(int64(f)) == f
}

// inferType infers the DataType from a gjson.Result.
func (p *JSONParser) inferType(val gjson.Result) DataType {
	switch val.Type {
	case gjson.String:
		return TypeText
	case gjson.Number:
		if _, ok := integerValue(val); ok {
			return TypeInteger
		}
		return TypeReal
	case gjson.True, gjson.False:
		return TypeBoolean
	case gjson.JSON:
		return TypeJSON
	case gjson.Null:
		return TypeNull
	default:
		return TypeText
	}
}

// extractRows extracts row data from items based on columns.
func (p *JSONParser) extractRows(items []gjson.Result, columns []Column) [][]any {
	index := make(map[string]int, len(columns))
	for i, col := range columns {
		index[col.Name] = i
	}

	rows := make([][]any, 0, len(items))
	for _, item := range items {
		row := make([]any, len(columns))

		if !item.IsObject() {
			if i, ok := index[scalarColumnName]; ok {
				row[i] = p.extractValue(item)
			}
			rows = append(rows, row)
			continue
		}

		// ForEach reports raw keys. Get would read the column name as a gjson
		// path instead, losing or mismatching any key holding "." or "\\".
		item.ForEach(func(key, value gjson.Result) bool {
			if i, ok := index[key.String()]; ok {
				row[i] = p.extractValue(value)
			}
			return true
		})
		rows = append(rows, row)
	}
	return rows
}

// extractValue converts a gjson.Result to a Go value.
func (p *JSONParser) extractValue(val gjson.Result) any {
	if !val.Exists() {
		return nil
	}
	switch val.Type {
	case gjson.String:
		return val.String()
	case gjson.Number:
		if n, ok := integerValue(val); ok {
			return n
		}
		return val.Float()
	case gjson.True:
		return true
	case gjson.False:
		return false
	case gjson.Null:
		return nil
	case gjson.JSON:
		// Compact the JSON to remove unnecessary whitespace and newlines
		var buf bytes.Buffer
		if err := json.Compact(&buf, []byte(val.Raw)); err != nil {
			return val.Raw
		}
		return buf.String()
	default:
		return val.String()
	}
}

// ParseJSONBytes parses JSON from a byte slice.
func ParseJSONBytes(data []byte) (*ParsedData, error) {
	return (&JSONParser{}).ParseBytes(data)
}
