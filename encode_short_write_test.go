package json

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type shortCallWriter struct {
	buf   bytes.Buffer
	calls int
}

func (w *shortCallWriter) Write(p []byte) (int, error) {
	w.calls++
	if len(p) > 0 {
		n := len(p) - 1
		w.buf.Write(p[:n])
		return n, nil
	}
	return 0, nil
}

func TestEncoderEncodeShortWrite(t *testing.T) {
	w := &shortCallWriter{}
	enc := NewEncoder(w)
	err := enc.Encode(map[string]int{"a": 1})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("Encode: got %v, want io.ErrShortWrite", err)
	}
}
