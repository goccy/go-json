package json

import (
	"bytes"
	stdjson "encoding/json"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	ierrors "github.com/goccy/go-json/internal/errors"
	"github.com/goccy/go-json/internal/options"
	"github.com/goccy/go-json/jsontext"
)

type numberFields struct {
	N  stdjson.Number  `json:"n,string"`
	P  *stdjson.Number `json:"p,string"`
	NP *stdjson.Number `json:"np,string"`
	O  stdjson.Number  `json:"o,omitempty"`
	OP *stdjson.Number `json:"op,omitempty"`
	V  stdjson.Number  `json:"v"`
	VP *stdjson.Number `json:"vp"`
}

// A json.Number is written as a number, as encoding/json/v2 writes it: in a string at the place of a name, for the
// `string` option and for StringifyNumbers, and 0 if it is "", which omitempty doesn't omit.
func TestMarshalNumber(t *testing.T) {
	five, empty := stdjson.Number("5"), stdjson.Number("")
	fields := numberFields{N: "12", P: &five, OP: &empty, V: "1.5", VP: &five}
	tests := []struct {
		name string
		v    any
		opts []Options
		want string
	}{
		{"keys", map[stdjson.Number]int{"1.5": 1, "10": 2, "": 3}, []Options{Deterministic(true)}, `{"0":3,"1.5":1,"10":2}`},
		{"keys in an interface", map[any]int{stdjson.Number("3"): 1, stdjson.Number(""): 2}, []Options{Deterministic(true)},
			`{"0":2,"3":1}`},
		{"pointer keys", map[*stdjson.Number]int{&empty: 1}, nil, `{"0":1}`},
		{"fields", fields, nil, `{"n":"12","p":"5","np":null,"o":0,"op":0,"v":1.5,"vp":5}`},
		{"fields with StringifyNumbers", fields, []Options{StringifyNumbers(true)},
			`{"n":"12","p":"5","np":null,"o":"0","op":"0","v":"1.5","vp":"5"}`},
		{"values with StringifyNumbers", []any{stdjson.Number("1e2"), []stdjson.Number{"2"}, map[string]stdjson.Number{"a": "3"}},
			[]Options{StringifyNumbers(true)}, `["1e2",["2"],{"a":"3"}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Marshal(tt.v, tt.opts...)
			if err != nil || string(got) != tt.want {
				t.Fatalf("got %s %v, want %s", got, err, tt.want)
			}
		})
	}
	invalid := stdjson.Number("x")
	for _, v := range []any{map[stdjson.Number]int{"x": 1}, map[any]int{invalid: 1}, map[*stdjson.Number]int{&invalid: 1},
		map[string]stdjson.Number{"a": "x"}} {
		if _, err := Marshal(v); err == nil {
			t.Errorf("%v: got no error for a json.Number which is not a number", v)
		}
	}
}

// A key of time.Duration fails as a value of it does: it has no representation of its own.
func TestMarshalDurationKey(t *testing.T) {
	for _, v := range []any{map[time.Duration]int{time.Second: 1}, map[any]int{time.Second: 1}} {
		var serr *SemanticError
		if _, err := Marshal(v); !errors.As(err, &serr) {
			t.Errorf("%T: got %v, want an error of no representation", v, err)
		}
	}
	if got, err := Marshal(map[time.Duration]int{}); err != nil || string(got) != "{}" {
		t.Errorf("an empty map: got %s %v, want {}", got, err)
	}
}

// A number whose digits make the mantissa of the parser wrap around to 0 has the float of strconv.ParseFloat, not
// the one of the digits after the wrap.
func TestUnmarshalDigitsPastUint64(t *testing.T) {
	for _, n := range []string{
		"18446744073709551616.5", "1844674407370955161.6", "-1844674407370955161.6e3", "0.1844674407370955161600",
		"1" + strings.Repeat("0", 64) + ".5",
	} {
		want, err := strconv.ParseFloat(n, 64)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			F float64
			A any
		}
		if err := Unmarshal([]byte(`{"F":`+n+`,"A":`+n+`}`), &v); err != nil || math.Float64bits(v.F) != math.Float64bits(want) || v.A != want {
			t.Errorf("Unmarshal of %s: decoded %v and %v, %v; want %v", n, v.F, v.A, err, want)
		}
	}
}

// A number out of the range of a float is an error which leaves the float as it is, also in an interface{}, and
// sets a nil interface{} to 0, as encoding/json/v2 does from Go 1.27.2, by Unmarshal and by UnmarshalRead.
func TestUnmarshalFloatOutOfRange(t *testing.T) {
	tests := []struct {
		in       string
		newValue func() any
		want     any
		opts     []Options
	}{
		{`1e400`, func() any { f := math.Pi; return &f }, math.Pi, nil},
		{`1e40`, func() any { f := float32(32.32); return &f }, float32(32.32), nil},
		{`"1e400"`, func() any { f := math.Pi; return &f }, math.Pi, []Options{StringifyNumbers(true)}},
		{`1e400`, func() any { var v any = 64.64; return &v }, any(64.64), nil},
		{`1e400`, func() any { var v any = float32(32.32); return &v }, any(float32(32.32)), nil},
		{`1e400`, func() any { return new(any) }, any(0.0), nil},
	}
	for _, tt := range tests {
		for name, unmarshal := range map[string]func(v any) error{
			"Unmarshal":     func(v any) error { return Unmarshal([]byte(tt.in), v, tt.opts...) },
			"UnmarshalRead": func(v any) error { return UnmarshalRead(bytes.NewReader([]byte(tt.in)), v, tt.opts...) },
		} {
			v := tt.newValue()
			if err := unmarshal(v); err == nil {
				t.Errorf("%s of %s: no error", name, tt.in)
			}
			if got := reflect.ValueOf(v).Elem().Interface(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%s of %s: decoded %#v, want %#v", name, tt.in, got, tt.want)
			}
		}
	}
}

func TestUnmarshalFloat32PrecisionAndMax(t *testing.T) {
	expSatCancel := "0." + strings.Repeat("0", 10001) + "1e100000"
	expSatOverflow := "0." + strings.Repeat("0", 500) + "1e100000"
	expSatUnderflow := "0." + strings.Repeat("0", 10001) + "1e-100000"
	legacyErrOpt := options.BoolOf(options.ReportErrorsWithLegacySemantics, true)

	validCases := []struct {
		literal  string
		wantBits uint32
		hasBits  bool
	}{
		// Double-rounding halfway points
		{"1.00000005960464477550", 0x3f800001, true},
		{"-1.00000005960464477550", 0xbf800001, true},
		{"7.038531e-26", 0x15ae43fd, true},
		{"-7.038531e-26", 0x95ae43fd, true},
		{"9000000000.0000001", 0, false},
		{"1.0000000596046447753906250000000001", 0x3f800001, true},
		{"1.000000059604644775390625", 0x3f800000, true},

		// MaxFloat32 boundary
		{"3.4028234663852886e38", math.Float32bits(math.MaxFloat32), true},
		{"3.4028235e38", 0x7f7fffff, true},
		{"3.4028235677973366e38", 0x7f7fffff, true},
		{"-3.4028235e38", 0xff7fffff, true},
		{"-3.4028235677973366e38", 0xff7fffff, true},

		// -0 and subnormals/underflow
		{"-0", 0x80000000, true},
		{"-0.0", 0x80000000, true},
		{"-0e0", 0x80000000, true},
		{"-1e-1000", 0x80000000, true},
		{"1.401298464324817e-45", 0x00000001, true},
		{"-1.401298464324817e-45", 0x80000001, true},
		{"7.006492321624086e-46", 0x00000001, true},
		{"7.006492321624085e-46", 0x00000000, true},
		{"1.1754942106924411e-38", 0x007fffff, true},
		{"1.1754942807573643e-38", 0x00800000, true},
		{"1e-46", 0x00000000, true},
		{"-1e-46", 0x80000000, true},
		{expSatUnderflow, 0x00000000, true},
		{expSatCancel, 0, false},
		{"-" + expSatCancel, 0, false},
	}

	for _, tc := range validCases {
		parsed, err := strconv.ParseFloat(tc.literal, 32)
		if err != nil {
			t.Fatalf("strconv.ParseFloat(%q, 32) failed: %v", tc.literal, err)
		}
		wantBits := math.Float32bits(float32(parsed))
		if tc.hasBits && wantBits != tc.wantBits {
			t.Fatalf("test setup mismatch for %q: strconv=%08x, want=%08x", tc.literal, wantBits, tc.wantBits)
		}

		// v2.Unmarshal
		var f float32
		if err := Unmarshal([]byte(tc.literal), &f); err != nil || math.Float32bits(f) != wantBits {
			t.Fatalf("Unmarshal(%q): got %08x, err=%v; want %08x", tc.literal, math.Float32bits(f), err, wantBits)
		}

		// v2.UnmarshalOf
		var fOf float32
		if err := UnmarshalOf([]byte(tc.literal), &fOf); err != nil || math.Float32bits(fOf) != wantBits {
			t.Fatalf("UnmarshalOf(%q): got %08x, err=%v; want %08x", tc.literal, math.Float32bits(fOf), err, wantBits)
		}

		// v2.UnmarshalRead (whole)
		var fRead float32
		if err := UnmarshalRead(strings.NewReader(tc.literal), &fRead); err != nil || math.Float32bits(fRead) != wantBits {
			t.Fatalf("UnmarshalRead(%q): got %08x, err=%v; want %08x", tc.literal, math.Float32bits(fRead), err, wantBits)
		}

		// v2.UnmarshalDecode (whole)
		var fDec float32
		if err := UnmarshalDecode(jsontext.NewDecoder(strings.NewReader(tc.literal)), &fDec); err != nil || math.Float32bits(fDec) != wantBits {
			t.Fatalf("UnmarshalDecode(%q): got %08x, err=%v; want %08x", tc.literal, math.Float32bits(fDec), err, wantBits)
		}

		// Chunked readers on normal-length inputs
		if len(tc.literal) <= 1000 {
			var fReadChunk float32
			if err := UnmarshalRead(iotest.OneByteReader(strings.NewReader(tc.literal)), &fReadChunk); err != nil || math.Float32bits(fReadChunk) != wantBits {
				t.Fatalf("UnmarshalRead(OneByteReader, %q): got %08x, err=%v; want %08x",
					tc.literal, math.Float32bits(fReadChunk), err, wantBits)
			}
			var fDecChunk float32
			if err := UnmarshalDecode(jsontext.NewDecoder(iotest.OneByteReader(strings.NewReader(tc.literal))), &fDecChunk); err != nil || math.Float32bits(fDecChunk) != wantBits {
				t.Fatalf("UnmarshalDecode(OneByteReader, %q): got %08x, err=%v; want %08x",
					tc.literal, math.Float32bits(fDecChunk), err, wantBits)
			}
		}

		// StringifyNumbers(true)
		var fStr float32
		if err := Unmarshal([]byte(`"`+tc.literal+`"`), &fStr, StringifyNumbers(true)); err != nil || math.Float32bits(fStr) != wantBits {
			t.Fatalf("Unmarshal(StringifyNumbers, %q): got %08x, err=%v; want %08x",
				tc.literal, math.Float32bits(fStr), err, wantBits)
		}

		// ReportErrorsWithLegacySemantics(true)
		var fLeg float32
		if err := Unmarshal([]byte(tc.literal), &fLeg, legacyErrOpt); err != nil || math.Float32bits(fLeg) != wantBits {
			t.Fatalf("Unmarshal(LegacySemantics, %q): got %08x, err=%v; want %08x",
				tc.literal, math.Float32bits(fLeg), err, wantBits)
		}

		// jsontext.Token.Float32()
		tok, err := jsontext.NewDecoder(strings.NewReader(tc.literal)).ReadToken()
		if err != nil {
			t.Fatalf("jsontext.ReadToken(%q): %v", tc.literal, err)
		}
		tokF, err := tok.Float32()
		if err != nil || math.Float32bits(tokF) != wantBits {
			t.Fatalf("Token(%q).Float32(): got %08x, err=%v; want %08x", tc.literal, math.Float32bits(tokF), err, wantBits)
		}
	}

	// Streaming slice (>512 bytes) exercising stream_elements_v2.go element-by-element decoding
	sliceLits := []string{
		"1.00000005960464477550", "-1.00000005960464477550",
		"7.038531e-26", "-7.038531e-26", "9000000000.0000001",
		"3.4028235e38", "-3.4028235e38", "3.4028235677973366e38",
		"1.401298464324817e-45", "-0",
	}
	var elems []string
	var wantSliceBits []uint32
	for i := 0; i < 60; i++ {
		lit := sliceLits[i%len(sliceLits)]
		elems = append(elems, lit)
		v, err := strconv.ParseFloat(lit, 32)
		if err != nil {
			t.Fatal(err)
		}
		wantSliceBits = append(wantSliceBits, math.Float32bits(float32(v)))
	}
	longDoc := "[" + strings.Join(elems, ",") + "]"
	for _, tc := range []struct {
		name string
		fn   func(v any) error
	}{
		{"UnmarshalReadWhole", func(v any) error { return UnmarshalRead(strings.NewReader(longDoc), v) }},
		{"UnmarshalReadChunked", func(v any) error { return UnmarshalRead(iotest.OneByteReader(strings.NewReader(longDoc)), v) }},
		{"UnmarshalDecodeWhole", func(v any) error {
			return UnmarshalDecode(jsontext.NewDecoder(strings.NewReader(longDoc)), v)
		}},
		{"UnmarshalDecodeChunked", func(v any) error {
			return UnmarshalDecode(jsontext.NewDecoder(iotest.OneByteReader(strings.NewReader(longDoc))), v)
		}},
	} {
		var got []float32
		if err := tc.fn(&got); err != nil {
			t.Fatalf("%s(long []float32): %v", tc.name, err)
		}
		if len(got) != len(wantSliceBits) {
			t.Fatalf("%s(long []float32): len=%d, want %d", tc.name, len(got), len(wantSliceBits))
		}
		for i, wantB := range wantSliceBits {
			if gotB := math.Float32bits(got[i]); gotB != wantB {
				t.Fatalf("%s(long []float32)[%d] (%s): got %08x, want %08x", tc.name, i, elems[i], gotB, wantB)
			}
		}
	}

	// Overflow cases: must return error and leave target unchanged
	overflowCases := []string{
		"3.4028235677973367e38",
		"-3.4028235677973367e38",
		"1e40",
		"-1e40",
		expSatOverflow,
	}
	for _, lit := range overflowCases {
		const sentinel = float32(32.32)

		runOverflow := func(name string, fn func(v *float32) error, expectLegacy bool) {
			f := sentinel
			err := fn(&f)
			if err == nil {
				t.Fatalf("%s(%q): expected error, got nil", name, lit)
			}
			if expectLegacy {
				var typeErr *ierrors.UnmarshalTypeError
				if !errors.As(err, &typeErr) {
					t.Fatalf("%s(%q): got err=%T (%v), want *ierrors.UnmarshalTypeError", name, lit, err, err)
				}
			} else {
				var serr *SemanticError
				if !errors.As(err, &serr) || !errors.Is(err, strconv.ErrRange) {
					t.Fatalf("%s(%q): got err=%T (%v), want *SemanticError wrapping strconv.ErrRange", name, lit, err, err)
				}
			}
			if f != sentinel {
				t.Fatalf("%s(%q): modified target from %v to %v", name, lit, sentinel, f)
			}
		}

		runOverflow("Unmarshal", func(v *float32) error { return Unmarshal([]byte(lit), v) }, false)
		runOverflow("UnmarshalOf", func(v *float32) error { return UnmarshalOf([]byte(lit), v) }, false)
		runOverflow("UnmarshalRead", func(v *float32) error { return UnmarshalRead(strings.NewReader(lit), v) }, false)
		runOverflow("UnmarshalDecode", func(v *float32) error {
			return UnmarshalDecode(jsontext.NewDecoder(strings.NewReader(lit)), v)
		}, false)
		if len(lit) <= 1000 {
			runOverflow("UnmarshalReadChunked", func(v *float32) error {
				return UnmarshalRead(iotest.OneByteReader(strings.NewReader(lit)), v)
			}, false)
			runOverflow("UnmarshalDecodeChunked", func(v *float32) error {
				return UnmarshalDecode(jsontext.NewDecoder(iotest.OneByteReader(strings.NewReader(lit))), v)
			}, false)
		}
		runOverflow("Unmarshal(StringifyNumbers)", func(v *float32) error {
			return Unmarshal([]byte(`"`+lit+`"`), v, StringifyNumbers(true))
		}, false)
		runOverflow("Unmarshal(LegacySemantics)", func(v *float32) error {
			return Unmarshal([]byte(lit), v, legacyErrOpt)
		}, true)
		runOverflow("UnmarshalRead(LegacySemantics)", func(v *float32) error {
			return UnmarshalRead(strings.NewReader(lit), v, legacyErrOpt)
		}, true)
		runOverflow("UnmarshalDecode(LegacySemantics)", func(v *float32) error {
			return UnmarshalDecode(jsontext.NewDecoder(strings.NewReader(lit)), v, legacyErrOpt)
		}, true)

		tok, err := jsontext.NewDecoder(strings.NewReader(lit)).ReadToken()
		if err != nil {
			t.Fatalf("jsontext.ReadToken(%q): %v", lit, err)
		}
		if f, err := tok.Float32(); !errors.Is(err, strconv.ErrRange) || !math.IsInf(float64(f), 0) {
			t.Fatalf("Token(%q).Float32(): got %v, err=%v; want ±Inf and strconv.ErrRange", lit, f, err)
		}
	}
}
