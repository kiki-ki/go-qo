package parser

import (
	"bufio"
	"bytes"
	"io"
)

// StreamBatchSize bounds how many rows a streaming parser buffers before
// emitting a batch. The database writer also uses it to size transactions.
const StreamBatchSize = 1000

// Batch is a group of rows streamed together with every column discovered so
// far. Columns only grow between batches; each row is aligned to Columns.
type Batch struct {
	Columns []Column
	Rows    [][]any
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// newBufferedReader wraps r in a bufio.Reader and strips a leading UTF-8 BOM.
func newBufferedReader(r io.Reader) *bufio.Reader {
	br := bufio.NewReader(r)
	if prefix, err := br.Peek(len(utf8BOM)); err == nil && bytes.Equal(prefix, utf8BOM) {
		_, _ = br.Discard(len(utf8BOM))
	}
	return br
}
