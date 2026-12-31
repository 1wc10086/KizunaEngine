package trace

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// JSONLSink streams records to a caller-owned destination. Stop recording
// after the first error: otherwise the file would look like a complete trace
// with an unexplained hole in its sequence. Err reports the original failure.
type JSONLSink struct {
	mu  sync.Mutex
	enc *json.Encoder
	err error
}

func NewJSONLSink(dst io.Writer) *JSONLSink {
	return &JSONLSink{enc: json.NewEncoder(dst)}
}

func (s *JSONLSink) Write(rec Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = s.enc.Encode(rec)
	}
}

func (s *JSONLSink) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// ReadJSONL calls visit in recording order without retaining the entire file.
// Bound each line so a truncated buffer or hostile trace cannot grow without
// limit. A missing tail newline is an incomplete record, not a valid trace.
func ReadJSONL(src io.Reader, visit func(Record) error) error {
	const maxLine = 8 << 20
	r := bufio.NewReader(src)
	var line []byte
	var seq uint64
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > maxLine {
			return fmt.Errorf("trace: line %d exceeds %d bytes", seq+1, maxLine)
		}
		line = append(line, part...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF && seq != 0 && len(line) == 0 {
			return nil
		}
		if err != nil {
			return fmt.Errorf("trace: reading line %d: %w", seq+1, err)
		}
		var rec Record
		if err := json.Unmarshal(line, &rec); err != nil {
			return fmt.Errorf("trace: malformed line %d: %w", seq+1, err)
		}
		if rec.Seq != seq || (rec.Kind == KindHeader) != (seq == 0) {
			return fmt.Errorf("trace: invalid sequence or header at line %d", seq+1)
		}
		if err := visit(rec); err != nil {
			return err
		}
		seq++
		line = line[:0]
	}
}
