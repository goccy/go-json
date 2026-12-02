package json

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type shortCallWriter struct {
	buf bytes.Buffer
}

func (w *shortCallWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n := len(p) - 1
	w.buf.Write(p[:n])
	return n, nil
}

func TestMarshalWriteShortWrite(t *testing.T) {
	payload := struct {
		A string `json:"a"`
	}{A: "b"}
	if err := MarshalWrite(&shortCallWriter{}, payload); !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("MarshalWrite: got %v, want io.ErrShortWrite", err)
	}
	if err := MarshalWriteOf(&shortCallWriter{}, payload); !errors.Is(err, io.ErrShortWrite) {
		t.Errorf("MarshalWriteOf: got %v, want io.ErrShortWrite", err)
	}
}
