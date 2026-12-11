package jsontext

import (
	"math"
	"strconv"
	"testing"
)

// floatToInt saturates at the boundaries of int64, and the boundary itself is inclusive: 2^63, the float64 nearest
// to MaxInt64, converts to MaxInt64 without a range error, as the comment in floatToInt says encoding/json does.
func TestFloatToIntBoundaries(t *testing.T) {
	tests := []struct {
		name    string
		f       float64
		want    int64
		wantErr error
	}{
		{"zero", 0, 0, nil},
		{"one", 1, 1, nil},
		{"negative one", -1, -1, nil},
		{"fraction truncates toward zero", 1.5, 1, strconv.ErrSyntax},
		{"negative fraction truncates toward zero", -1.5, -1, strconv.ErrSyntax},
		{"2^53", 1 << 53, 1 << 53, nil},
		{"just below 2^63", (1 << 63) - 1024, (1 << 63) - 1024, nil},
		{"exactly 2^63 saturates without a range error", 1 << 63, math.MaxInt64, nil},
		{"above 2^63 saturates with a range error", math.Nextafter(1<<63, math.Inf(1)), math.MaxInt64, strconv.ErrRange},
		{"exactly -2^63", -(1 << 63), math.MinInt64, nil},
		{"below -2^63 saturates with a range error", math.Nextafter(-(1 << 63), math.Inf(-1)), math.MinInt64, strconv.ErrRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := floatToInt(tt.f)
			if got != tt.want || err != tt.wantErr {
				t.Errorf("floatToInt(%v) = %d, %v; want %d, %v", tt.f, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// floatToUint is floatToInt for uint64: a negative number is a syntax error rather than a range error, and the
// boundary at 2^64 is inclusive in the same way.
func TestFloatToUintBoundaries(t *testing.T) {
	tests := []struct {
		name    string
		f       float64
		want    uint64
		wantErr error
	}{
		{"zero", 0, 0, nil},
		{"one", 1, 1, nil},
		{"negative is a syntax error", -1, 0, strconv.ErrSyntax},
		{"fraction truncates toward zero", 1.5, 1, strconv.ErrSyntax},
		{"exactly 2^64 saturates without a range error", 1 << 64, math.MaxUint64, nil},
		{"above 2^64 saturates with a range error", math.Nextafter(1<<64, math.Inf(1)), math.MaxUint64, strconv.ErrRange},
		{"1e300 saturates with a range error", 1e300, math.MaxUint64, strconv.ErrRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := floatToUint(tt.f)
			if got != tt.want || err != tt.wantErr {
				t.Errorf("floatToUint(%v) = %d, %v; want %d, %v", tt.f, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// isDigits is the JSON integer grammar without a sign: 0, or digits which do not start with 0.
func TestIsDigits(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"0", true},
		{"9", true},
		{"10", true},
		{"", false},
		{"00", false},
		{"01", false},
		{"09", false},
		{"-1", false},
		{"0.5", false},
		{"12a", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := isDigits([]byte(tt.in)); got != tt.want {
				t.Errorf("isDigits(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
