package json_test

import (
	stdjson "encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	json "github.com/goccy/go-json"
)

// The cases of the reported issues of the decoder: go-json decodes them as encoding/json of Go 1.27 does, and its
// syntax errors are the ones of the running Go.

// compareUnmarshal decodes doc into the values which newValue makes by go-json and by encoding/json, and compares
// the errors and the decoded values where they are compared ( see comparesWithStd ).
func compareUnmarshal(t *testing.T, doc string, newValue func() any) {
	t.Helper()
	want, got := newValue(), newValue()
	stdErr := stdjson.Unmarshal([]byte(doc), want)
	wantErr := describeTypeError(stdErr)
	gotErr := describeTypeError(json.Unmarshal([]byte(doc), got))
	if !comparesWithStd(stdErr) {
		return
	}
	if gotErr != wantErr {
		t.Errorf("%q:\n got %s\nwant %s", doc, gotErr, wantErr)
		return
	}
	if wantErr == "SyntaxError" {
		return
	}
	// a NaN is not equal to itself: the values are the same if they are printed the same
	if !reflect.DeepEqual(got, want) && describeValue(got) != describeValue(want) {
		t.Errorf("%q: decoded %s, want %s", doc, describeValue(got), describeValue(want))
	}
}

// describeValue prints the value which v points to, with the length of the strings, so that a string whose bytes
// are not what its length says is seen.
func describeValue(v any) string {
	return fmt.Sprintf("%#v", reflect.ValueOf(v).Elem().Interface())
}

// issue642Pair is a struct whose pointer implements encoding.TextUnmarshaler.
type issue642Pair struct{ A, B int }

func (p *issue642Pair) UnmarshalText(b []byte) error {
	p.A, p.B = len(b), -len(b)
	return nil
}

// issue642Name is a string whose pointer implements encoding.TextUnmarshaler.
type issue642Name string

func (n *issue642Name) UnmarshalText(b []byte) error {
	*n = issue642Name("text:" + string(b))
	return nil
}

// issue642List is a slice whose pointer implements encoding.TextUnmarshaler: null leaves it as it is.
type issue642List []string

func (l *issue642List) UnmarshalText(b []byte) error {
	*l = issue642List{string(b)}
	return nil
}

// issue642Map is a map whose pointer implements encoding.TextUnmarshaler: null leaves it as it is.
type issue642Map map[string]int

func (m *issue642Map) UnmarshalText(b []byte) error {
	*m = issue642Map{string(b): 1}
	return nil
}

func TestIssue642NullIntoTextUnmarshaler(t *testing.T) {
	// null is not given to UnmarshalText: a value of a type whose pointer implements encoding.TextUnmarshaler is
	// left as it is by null, whatever its kind, and a pointer to one is set to nil.
	type fields struct {
		P  issue642Pair
		N  issue642Name
		L  issue642List
		M  issue642Map
		PP *issue642Pair
		PN *issue642Name
	}
	full := func() fields {
		pair, name := issue642Pair{7, 8}, issue642Name("keep")
		return fields{
			P: issue642Pair{7, 8}, N: "keep", L: issue642List{"keep"}, M: issue642Map{"keep": 1},
			PP: &pair, PN: &name,
		}
	}
	for _, doc := range []string{`null`, ` null `, `"x"`} {
		compareUnmarshal(t, doc, func() any { v := issue642Pair{7, 8}; return &v })
		compareUnmarshal(t, doc, func() any { v := issue642Name("keep"); return &v })
		compareUnmarshal(t, doc, func() any { v := issue642List{"keep"}; return &v })
		compareUnmarshal(t, doc, func() any { v := issue642Map{"keep": 1}; return &v })
	}
	for _, doc := range []string{
		`{"P":null,"N":null,"L":null,"M":null,"PP":null,"PN":null}`,
		`{"P":"x","N":"x","L":"x","M":"x","PP":"x","PN":"x"}`,
	} {
		compareUnmarshal(t, doc, func() any { v := full(); return &v })
	}
	for _, doc := range []string{`[null,"x",null]`} {
		compareUnmarshal(t, doc, func() any { return &[]issue642Pair{{7, 8}} })
		compareUnmarshal(t, doc, func() any { return &[]issue642Name{"keep"} })
		compareUnmarshal(t, doc, func() any { return &[3]issue642Name{"keep", "keep", "keep"} })
		compareUnmarshal(t, doc, func() any { return &[3]issue642Pair{{7, 8}, {7, 8}, {7, 8}} })
	}
	compareUnmarshal(t, `{"a":null,"b":"x"}`, func() any { return &map[string]issue642Name{"a": "keep"} })
	compareUnmarshal(t, `{"a":null,"b":"x"}`, func() any { return &map[string]issue642Pair{"a": {7, 8}} })
}

type decodeIssue450Embedded struct {
	Embedded string `json:"Embedded"`
	Other    int
}

type decodeIssue450Struct struct {
	decodeIssue450Embedded
	Name string
}

type decodeIssue450PtrStruct struct {
	*decodeIssue450Embedded
	Name string
}

type decodeIssue450Inner struct{ Inner string }

type decodeIssue450Outer struct{ decodeIssue450Inner }

// DecodeIssue450Label is embedded as a value which is not a struct: it is a field of its name.
type DecodeIssue450Label string

type decodeIssue450Labeled struct {
	DecodeIssue450Label
	Visible string
}

func TestIssue450EmbeddedFieldOfItsName(t *testing.T) {
	// A field promoted from an embedded struct is decoded although it has the name of the embedded struct, which
	// is no key of its own.
	for _, doc := range []string{
		`{"Embedded":"inside","Other":111,"Name":"outside"}`,
		`{"embedded":"inside"}`,
	} {
		compareUnmarshal(t, doc, func() any { return new(decodeIssue450Struct) })
		compareUnmarshal(t, doc, func() any { return new(decodeIssue450PtrStruct) })
	}
	compareUnmarshal(t, `{"Inner":"x"}`, func() any { return new(decodeIssue450Outer) })
	// an embedded value which is not a struct is a field of its name
	compareUnmarshal(t, `{"DecodeIssue450Label":"x","Visible":"v"}`, func() any { return new(decodeIssue450Labeled) })
}

// numberGrammarCases are numbers which are not valid, and valid ones around them.
var numberGrammarCases = []string{
	`0.`, `1.`, `-2.`, `01`, `00`, `-01`, `-012`, `012`, `1.e5`, `0.e1`, `2.e+3`, `2.e-3`, `-.123`, `.5`, `-`, `-.`,
	`1e`, `1e+`, `1E-`, `1.5e`, `1..2`, `1e5.5`, `1ee5`, `1.2.3`, `--1`, `1-`, `-e1`, `1e+-2`, `0.e`, `+1`,
	`0`, `-0`, `0.5`, `-0.5`, `10`, `1e5`, `1E+5`, `1e-5`, `0e0`, `-0.0e-0`, `123.456e7`,
}

func TestIssue448NumberGrammar(t *testing.T) {
	// A number is checked by the grammar of JSON wherever it is: skipped, decoded into any of the types, or
	// validated.
	for _, n := range numberGrammarCases {
		for _, doc := range []string{n, `[` + n + `]`, `{"x":` + n + `}`, `{"skipped":` + n + `,"x":1}`, `[[` + n + `],1]`} {
			compareUnmarshal(t, doc, func() any { return new(any) })
			compareUnmarshal(t, doc, func() any { return new(struct{}) })
			compareUnmarshal(t, doc, func() any { return new(struct{ X any }) })
			compareUnmarshal(t, doc, func() any { return new(struct{ X float64 }) })
			compareUnmarshal(t, doc, func() any { return new(struct{ X int }) })
			compareUnmarshal(t, doc, func() any { return new(map[string]any) })
			compareUnmarshal(t, doc, func() any { return new([]any) })
			if got, want := json.Valid([]byte(doc)), stdjson.Valid([]byte(doc)); got != want {
				t.Errorf("Valid(%q) = %v, want %v", doc, got, want)
			}
		}
		for _, newValue := range []func() any{
			func() any { return new(float64) }, func() any { return new(float32) }, func() any { return new(int) },
			func() any { return new(uint) }, func() any { return new(json.Number) },
			func() any { return new(struct{ X json.Number }) },
			func() any {
				return new(struct {
					X int `json:",string"`
				})
			},
		} {
			compareUnmarshal(t, n, newValue)
			compareUnmarshal(t, `{"X":`+n+`}`, newValue)
			compareUnmarshal(t, `{"X":"`+n+`"}`, newValue)
		}
	}
}

func TestIssue555NumbersOutOfRange(t *testing.T) {
	// A number out of the range of a float64 decoded into an interface{} is a type error, after which the
	// decoding goes on: a float is left as it is, and an interface{} is set to 0 ( see TestDecodeFloatOutOfRange ).
	huge := "1" + strings.Repeat("0", 400)
	for _, n := range []string{`1e400`, `-1e400`, huge, `1e39`, `-1e39`, `1e-400`} {
		for _, doc := range []string{n, `{"n":` + n + `,"m":1}`, `[` + n + `,1]`} {
			compareUnmarshal(t, doc, func() any { return new(any) })
			compareUnmarshal(t, doc, func() any { return new(map[string]any) })
			compareUnmarshal(t, doc, func() any { return new([]any) })
		}
		compareUnmarshal(t, `{"F":`+n+`,"X":1}`, func() any { return new(struct{ F, X float64 }) })
		compareUnmarshal(t, `{"F":`+n+`,"X":1}`, func() any { return new(struct{ F, X float32 }) })
		compareUnmarshal(t, `{"F":`+n+`,"X":1}`, func() any { return new(struct{ F, X any }) })
	}
}

// A number out of the range of a float is a type error which leaves the float as it is, and sets an interface{} to
// 0, as encoding/json does from Go 1.27.2, on every version of Go, by Unmarshal and by a Decoder.
func TestDecodeFloatOutOfRange(t *testing.T) {
	type pair struct{ F, X float64 }
	tests := []struct {
		in       string
		newValue func() any
		want     any
	}{
		{`1e400`, func() any { f := math.Pi; return &f }, math.Pi},
		{`1e40`, func() any { f := float32(32.32); return &f }, float32(32.32)},
		{`{"F":1e400,"X":1}`, func() any { return &pair{F: 5} }, pair{F: 5, X: 1}},
		{`1e400`, func() any { var v any = 64.64; return &v }, any(0.0)},
		{`[1e400,1]`, func() any { return new([]any) }, []any{0.0, 1.0}},
	}
	for _, tt := range tests {
		for name, decode := range map[string]func(v any) error{
			"Unmarshal": func(v any) error { return json.Unmarshal([]byte(tt.in), v) },
			"Decoder":   func(v any) error { return json.NewDecoder(strings.NewReader(tt.in)).Decode(v) },
		} {
			v := tt.newValue()
			var typeErr *json.UnmarshalTypeError
			if err := decode(v); !errors.As(err, &typeErr) {
				t.Errorf("%s of %s: got the error %v, want an UnmarshalTypeError", name, tt.in, err)
			}
			if got := reflect.ValueOf(v).Elem().Interface(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%s of %s: decoded %#v, want %#v", name, tt.in, got, tt.want)
			}
		}
	}
}

// issue770Floats holds a number in every kind of value which a float is decoded into.
type issue770Floats struct {
	F  float64
	P  *float64
	A  any
	M  map[string]float64
	MA map[string]any
	S  []float64
	SA []any
	R  [2]float64
	N  struct{ F float64 }
}

// The numbers whose digits make the mantissa of the parser wrap around to 0, which were decoded as the digits after
// the wrap ( the fraction of 18446744073709551616.5, 0 for 1844674407370955161.6 ), have the float of
// strconv.ParseFloat wherever they are, by Unmarshal, by a Decoder and by its Token, on every version of Go; and are
// decoded as encoding/json of Go 1.27 decodes them, out of the range of the float too.
func TestIssue770DigitsPastUint64(t *testing.T) {
	zeros64 := "1" + strings.Repeat("0", 64) // 10^64 is a multiple of 1<<64
	for _, n := range []string{
		"18446744073709551616.5", "36893488147419103232.25", "1844674407370955161.6", "-1844674407370955161.6",
		"1844674407370955161.6e3", "184467440737.09551616", "0.18446744073709551616", "0.1844674407370955161600",
		zeros64 + ".5", "-" + zeros64 + ".5", zeros64 + ".0", zeros64 + ".123456", zeros64 + ".5e2",
		"1" + strings.Repeat("0", 309) + ".5",
	} {
		doc := fmt.Sprintf(`{"F":%[1]s,"P":%[1]s,"A":%[1]s,"M":{"k":%[1]s},"MA":{"k":%[1]s},"S":[%[1]s],"SA":[%[1]s],"R":[%[1]s,1],"N":{"F":%[1]s}}`, n)
		for _, newValue := range []func() any{
			func() any { return new(float64) }, func() any { return new(float32) }, func() any { return new(any) },
			func() any { return new(issue770Floats) }, func() any { return new(struct{ F float32 }) },
		} {
			compareUnmarshal(t, n, newValue)
			compareUnmarshal(t, doc, newValue)
		}
		f, rangeErr := strconv.ParseFloat(n, 64)
		f32, rangeErr32 := strconv.ParseFloat(n, 32)
		want := issue770Floats{
			F: f, P: &f, A: f, M: map[string]float64{"k": f}, MA: map[string]any{"k": f}, S: []float64{f}, SA: []any{f},
			R: [2]float64{f, 1}, N: struct{ F float64 }{f},
		}
		for name, decode := range map[string]func(in string, v any) error{
			"Unmarshal": func(in string, v any) error { return json.Unmarshal([]byte(in), v) },
			"Decoder":   func(in string, v any) error { return json.NewDecoder(strings.NewReader(in)).Decode(v) },
		} {
			var typeErr *json.UnmarshalTypeError
			var top float64
			err := decode(n, &top)
			switch {
			case rangeErr != nil:
				if !errors.As(err, &typeErr) {
					t.Errorf("%s of %s into a float64: got the error %v, want an UnmarshalTypeError", name, n, err)
				}
				continue
			case err != nil || math.Float64bits(top) != math.Float64bits(f):
				t.Errorf("%s of %s into a float64: decoded %v, %v; want %v", name, n, top, err, f)
			}
			var got issue770Floats
			if err := decode(doc, &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s of %s: decoded %+v, %v; want %+v", name, n, got, err, want)
			}
			var field32 struct{ F float32 }
			err = decode(`{"F":`+n+`}`, &field32)
			switch {
			case rangeErr32 != nil:
				if !errors.As(err, &typeErr) {
					t.Errorf("%s of %s into a float32: got the error %v, want an UnmarshalTypeError", name, n, err)
				}
			case err != nil || field32.F != float32(f32):
				t.Errorf("%s of %s into a float32: decoded %v, %v; want %v", name, n, field32.F, err, float32(f32))
			}
		}
		if rangeErr != nil {
			continue
		}
		tok, err := json.NewDecoder(strings.NewReader(n)).Token()
		if got, ok := tok.(float64); err != nil || !ok || math.Float64bits(got) != math.Float64bits(f) {
			t.Errorf("Token of %s: got %v, %v; want %v", n, tok, err, f)
		}
	}
}

func TestStringOptionNumbers(t *testing.T) {
	// A number in a string of the string option is read by strconv, as encoding/json does: it may have leading
	// zeros, and a value which fails is not stored.
	type fields struct {
		I  int     `json:",string"`
		U  uint8   `json:",string"`
		F  float64 `json:",string"`
		F3 float32 `json:",string"`
		P  *int    `json:",string"`
		X  int
	}
	for _, s := range []string{
		`01`, `00`, `-01`, `+1`, `1-`, ` 1`, `1 `, `1.`, `.5`, `1e5`, `1.e5`, `-Inf`, `+Inf`, `Inf`, `NaN`, `0x10`,
		`1_000`, `300`, `-1`, `1e400`, `1e39`, ``, `-`, `1.5`, `99999999999999999999`,
	} {
		for _, name := range []string{"I", "U", "F", "F3", "P"} {
			compareUnmarshal(t, `{"`+name+`":"`+s+`","X":7}`, func() any { return new(fields) })
		}
	}
}

func TestNumberMapKeys(t *testing.T) {
	// The keys of a map of numbers are read by strconv, as encoding/json reads them.
	for _, key := range []string{`01`, `+1`, `-1`, ` 1`, `1 `, `1.5`, `1e2`, `300`, `-Inf`, `0x10`, `1_000`, ``} {
		doc := `{"` + key + `":1,"2":2}`
		compareUnmarshal(t, doc, func() any { return new(map[int]int) })
		compareUnmarshal(t, doc, func() any { return new(map[uint8]int) })
		compareUnmarshal(t, doc, func() any { return new(map[float64]int) })
	}
}

// tokenDecoder is the decoder of go-json and the one of encoding/json.
type tokenDecoder interface {
	Token() (stdjson.Token, error)
	Decode(any) error
	More() bool
	InputOffset() int64
}

// streamTokens reads the tokens of doc by Token and Decode by turns, as by the calls of pattern: 't' a Token,
// 'd' a Decode into an interface{}, 'm' a More.
func streamTokens(doc string, pattern string, newDecoder func(string) tokenDecoder) string {
	dec := newDecoder(doc)
	var b strings.Builder
	for i := 0; i < 40; i++ {
		switch pattern[i%len(pattern)] {
		case 't':
			tok, err := dec.Token()
			fmt.Fprintf(&b, "T(%v %v %d) ", tok, describeTypeErrorMessage(err), dec.InputOffset())
			if err != nil {
				return b.String()
			}
		case 'd':
			var v any
			err := dec.Decode(&v)
			fmt.Fprintf(&b, "D(%v %v %d) ", v, describeTypeErrorMessage(err), dec.InputOffset())
			if err != nil {
				return b.String()
			}
		case 'm':
			fmt.Fprintf(&b, "M(%v) ", dec.More())
		}
	}
	return b.String()
}

// describeTypeErrorMessage describes an error with its message, and the offset of a syntax error.
func describeTypeErrorMessage(err error) string {
	var std *stdjson.SyntaxError
	var goErr *json.SyntaxError
	switch {
	case err == nil:
		return "<nil>"
	case errors.As(err, &std):
		return fmt.Sprintf("syntax %q at %d", std.Error(), std.Offset)
	case errors.As(err, &goErr):
		return fmt.Sprintf("syntax %q at %d", goErr.Error(), goErr.Offset)
	}
	return err.Error()
}

func TestIssue548TokenGrammar(t *testing.T) {
	// The delimiters of the tokens are checked by the grammar, and a value decoded between the tokens follows the
	// comma or the colon before it, as encoding/json has them.
	stdDecoder := func(doc string) tokenDecoder {
		return stdjson.NewDecoder(strings.NewReader(doc))
	}
	goDecoder := func(doc string) tokenDecoder {
		return json.NewDecoder(strings.NewReader(doc))
	}
	for _, doc := range []string{
		`{"hello": "value"` + "\n" + ` "foo": "bar"}`,
		`[1 2]`, `{"a" "b"}`, `{"a":1,}`, `[1,]`, `[,1]`, `{,"a":1}`, `{"a"::1}`, `{"a":1:2}`, `[1:2]`, `{"a",1}`,
		`{1:2}`, `{"a":1]`, `[1}`, `[1,,2]`, `{"a":1,,"b":2}`, `{"a":{"b":1}"c":2}`, `[[1][2]]`, `[true false]`,
		`{"a":1 "b":2}`, `]`, `}`, `,`, `:`, `1 , 2`, `1 2`, `{"a":[1,{"b":2}],"c":"d"} [3]`,
		`[{"a":1},{"a":2}]`, `{"a":{"b":[1,2]},"c":3}`, ``, `[`, `{"a"`, `{"a":`, `[1,`,
		`[01]`, `[1-2]`, `[1.]`, `[-]`, `[1e5e]`, `[tru]`, `[truex]`, `[nul,1]`, `["a\q"]`, `{"a\q":1}`, `[1.5 , 2]`,
		`01 2`, ` [ 1 , 2 ] `, "[\"a\x01\"]", `[1,2]  x`,
		`[1 あ]`, `{"a" é:1}`, `{"a":1 é}`, `[1,]`, `{"a":[1,]}`, `[[1,]]`, `{"a":{"b":1,}}`, `[1,[}]`, `{"a":}`, `{"a":]`,
	} {
		for _, pattern := range []string{"t", "d", "td", "ttd", "tmd", "tttd", "tdt", "ttdd"} {
			want := streamTokens(doc, pattern, stdDecoder)
			got := streamTokens(doc, pattern, goDecoder)
			if got != want {
				t.Errorf("%q by %q:\n got %s\nwant %s", doc, pattern, got, want)
			}
		}
	}
}

func TestValidByGrammar(t *testing.T) {
	// Valid is the grammar of JSON, as encoding/json has it.
	for _, doc := range []string{
		`[1]]`, `1]`, `{}}`, `["x"]]`, `[-1e+9999]`, `[1.5e+9999]`, `[123123e100000]`, `0.4e0066999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999969999999006`,
		`123` + "\x00", "{\"a\":1}\x00", "\x00", ``, ` `, `null`, ` true `, `"a"`, `"\x"`, "\"\x01\"", `[`, `{"a"`, `{"a":1,}`,
		`[1,2,3]`, `{"a":{"b":[1,{"c":null}]}}`, `01`, `1.`, `-`, "\"\xff\"", `{"a" 1}`, `[1 2]`, `tru`, `nul`, `falsy`,
	} {
		if got, want := json.Valid([]byte(doc)), stdjson.Valid([]byte(doc)); got != want {
			t.Errorf("Valid(%q) = %v, want %v", doc, got, want)
		}
	}
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 20000; i++ {
		doc := randomSkippedValue(r, 1+r.Intn(4))
		if r.Intn(2) == 0 {
			doc = mutate(r, doc)
		}
		if got, want := json.Valid([]byte(doc)), stdjson.Valid([]byte(doc)); got != want {
			t.Fatalf("Valid(%q) = %v, want %v", doc, got, want)
		}
	}
}

func TestFuncFieldTypeError(t *testing.T) {
	// A value of a func is a type error of its field, after which the decoding goes on; null leaves it nil.
	type funcs struct {
		F func()
		A int
	}
	for _, doc := range []string{
		`{"F":1,"A":2}`, `{"F":"x","A":2}`, `{"F":null,"A":2}`, `{"F":[1,{"a":2}],"A":2}`, `{"F":{},"A":2}`,
		`{"F":true,"A":2}`, `{"F":nul,"A":2}`, `{"F":[1 2],"A":2}`,
	} {
		compareUnmarshal(t, doc, func() any { return new(funcs) })
	}
	compareUnmarshal(t, `[true,null]`, func() any { return new([]func()) })
	compareUnmarshal(t, `1`, func() any { return new(func()) })
}

func TestStringOptionJSONNumber(t *testing.T) {
	// The bytes of the string of a json.Number of the string option are stored if they are a number by the grammar of
	// the numbers, and are a type error else.
	type number struct {
		N json.Number `json:",string"`
		A int
	}
	type stdNumber struct {
		N stdjson.Number `json:",string"`
		A int
	}
	compare := func(doc string) {
		t.Helper()
		want, got := new(stdNumber), new(number)
		stdErr := stdjson.Unmarshal([]byte(doc), want)
		wantErr := describeTypeError(stdErr)
		gotErr := describeTypeError(json.Unmarshal([]byte(doc), got))
		if comparesWithStd(stdErr) && (gotErr != wantErr || string(got.N) != string(want.N) || got.A != want.A) {
			t.Errorf("%q:\n got %q %d %s\nwant %q %d %s", doc, got.N, got.A, gotErr, want.N, want.A, wantErr)
		}
	}
	for _, s := range []string{
		`1`, `-1.5e3`, `01`, `0x`, `1e`, `-`, `1.`, `1..2`, `--1`, `1 `, ` 1`, `+1`, `00`, `.5`, `12abc`, `1,2`, ``,
		`true`, `false`, `null`, `nul`, `{}`, `\"1\"`, `\"x\"`, `\"1`, `\u0031`, `1\u0030`, ` null`, `\"1\" `,
	} {
		compare(`{"N":"` + s + `","A":2}`)
	}
	for _, doc := range []string{`{"N":1,"A":2}`, `{"N":true,"A":2}`, `{"N":{},"A":2}`, `{"N":null,"A":2}`} {
		compare(doc)
	}
}

func TestStringOptionWhiteSpace(t *testing.T) {
	// The bytes of a string of the string option are a value with nothing around it: a white space is an error.
	type fields struct {
		B  bool    `json:",string"`
		S  string  `json:",string"`
		I  int     `json:",string"`
		F  float64 `json:",string"`
		PB *bool   `json:",string"`
		U  uint8   `json:",string"`
	}
	for field, values := range map[string][]string{
		"B":  {` true`, `true `, `\ttrue`, `true\n`, ` false `},
		"S":  {` \"a\"`, `\"a\" `, ` \"a\" `},
		"I":  {` 1`, `1 `, ` -1`},
		"F":  {` 1.5`, `1.5 `},
		"PB": {` true`, `true `},
	} {
		for _, value := range values {
			compareUnmarshal(t, `{"`+field+`":"`+value+`","U":"7"}`, func() any { return new(fields) })
		}
	}
}

func TestTimeOfOtherKinds(t *testing.T) {
	// A time.Time is decoded from a string: any other value is a type error, after which the decoding goes on.
	type times struct {
		T time.Time
		U int
	}
	for _, doc := range []string{
		`{"T":1,"U":2}`, `{"T":true,"U":2}`, `{"T":{"a":[1]},"U":2}`, `{"T":[],"U":2}`, `{"T":null,"U":2}`,
		`{"T":"2020-01-01T00:00:00Z","U":2}`, `{"T":-1.5e3,"U":2}`, `{"T":tru,"U":2}`,
	} {
		compareUnmarshal(t, doc, func() any { return new(times) })
	}
	compareUnmarshal(t, `1`, func() any { return new(time.Time) })
}

// methodErrorValue is a value whose unmarshal methods fail for 0 and x.
type methodErrorValue struct{ V int }

func (v *methodErrorValue) UnmarshalJSON(b []byte) error {
	if string(b) == "0" {
		return errors.New("method error")
	}
	v.V = len(b)
	return nil
}

// methodErrorText is a value whose UnmarshalText fails for x.
type methodErrorText struct{ V string }

func (t *methodErrorText) UnmarshalText(b []byte) error {
	if string(b) == "x" {
		return errors.New("text method error")
	}
	t.V = string(b)
	return nil
}

// methodStdTypeError is a value whose UnmarshalJSON returns a type error of encoding/json.
type methodStdTypeError struct{}

func (*methodStdTypeError) UnmarshalJSON([]byte) error {
	return &stdjson.UnmarshalTypeError{Value: "number", Type: reflect.TypeOf(0)}
}

func TestUnmarshalMethodErrors(t *testing.T) {
	// The decoding goes on after the error of an unmarshal method, as after a type error, and the first error is
	// returned: the error of the method as it is.
	type fields struct {
		A int
		B methodErrorValue
		C *methodErrorValue
		T methodErrorText
		E int
	}
	for _, doc := range []string{
		`{"A":1,"B":0,"E":2}`, `{"A":"x","B":0,"E":2}`, `{"B":0,"A":"x","E":2}`,
		`{"T":"x","E":2}`, `{"B":0,"E":"x"}`, `{"B":0,"E":2,"C":1}`, `{"B":1,"T":"y","E":2}`,
	} {
		compareUnmarshal(t, doc, func() any { return new(fields) })
	}
	// a type error of encoding/json is returned as it is too
	type stdTypeError struct {
		N methodStdTypeError
		E int
	}
	compareUnmarshal(t, `{"N":1,"E":2}`, func() any { return new(stdTypeError) })
}

func TestTypeErrorPathOfKeys(t *testing.T) {
	// The path of a type error has the keys of the input, escaped as the tokens of a JSON pointer.
	for _, doc := range []string{`{"a/b":"x"}`, `{"a~b":"x"}`, `{"a.b":"x"}`, `{"~1/":{"c":"x"}}`} {
		compareUnmarshal(t, doc, func() any { return new(map[string]int) })
		compareUnmarshal(t, doc, func() any { return new(map[string]map[string]int) })
	}
}

func TestNulAfterValue(t *testing.T) {
	// A nul byte in the input is a byte which the grammar doesn't have: after a value, it is a syntax error.
	for _, doc := range []string{"123\x00", "{\"a\":1}\x00", "\"s\" \x00", "[1]\x00 ", "true\x00", "1 \x00 2"} {
		compareUnmarshal(t, doc, func() any { return new(any) })
		compareUnmarshal(t, doc, func() any { return new(struct{ A int }) })
		var got, want any
		gotErr, wantErr := json.UnmarshalOf([]byte(doc), &got), stdjson.Unmarshal([]byte(doc), &want)
		if describeTypeErrorMessage(gotErr) != describeTypeErrorMessage(wantErr) {
			t.Errorf("UnmarshalOf(%q): got %s, want %s", doc, describeTypeErrorMessage(gotErr), describeTypeErrorMessage(wantErr))
		}
	}
}

type issue793Float32 float32

func TestIssue793Float32RoundingAndMaxFloat32(t *testing.T) {
	expSatCancel := "0." + strings.Repeat("0", 10001) + "1e100000"
	expSatOverflow := "0." + strings.Repeat("0", 500) + "1e100000"
	expSatUnderflow := "0." + strings.Repeat("0", 10001) + "1e-100000"

	type entry struct {
		name     string
		decode   func(doc string, v any) error
		isStream bool
	}
	entries := []entry{
		{
			name:   "Unmarshal",
			decode: func(doc string, v any) error { return json.Unmarshal([]byte(doc), v) },
		},
		{
			name:   "DecoderWhole",
			decode: func(doc string, v any) error { return json.NewDecoder(strings.NewReader(doc)).Decode(v) },
		},
		{
			name: "DecoderOneByte",
			decode: func(doc string, v any) error {
				return json.NewDecoder(iotest.OneByteReader(strings.NewReader(doc))).Decode(v)
			},
			isStream: true,
		},
	}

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

		// Subnormals and underflow
		{"1.401298464324817e-45", 0x00000001, true},
		{"-1.401298464324817e-45", 0x80000001, true},
		{"7.006492321624086e-46", 0x00000001, true},
		{"7.006492321624085e-46", 0x00000000, true},
		{"1.1754942106924411e-38", 0x007fffff, true},
		{"1.1754942807573643e-38", 0x00800000, true},
		{"1e-46", 0x00000000, true},
		{"-1e-46", 0x80000000, true},
		{expSatUnderflow, 0x00000000, true},
		{"-" + expSatUnderflow, 0x80000000, true},
		{expSatCancel, 0, false},
		{"-" + expSatCancel, 0, false},

		// Negative zero
		{"-0", 0x80000000, true},
		{"-0.0", 0x80000000, true},
		{"-0e0", 0x80000000, true},
		{"-1e-1000", 0x80000000, true},

		// Leading zeros > 19 digits
		{"0." + strings.Repeat("0", 25) + "1", 0, false},
		{"0." + strings.Repeat("0", 25) + "100000005960464477550e21", 0, false},
		{"0." + strings.Repeat("0", 25) + "34028235e64", 0x7f7fffff, true},

		// Wrapping > 19 digits
		{"18446744073709551616", 0, false},
		{"18446744073709551616.5", 0, false},
		{"1844674407370955161.6", 0, false},
		{"-1844674407370955161.6", 0, false},
		{"1" + strings.Repeat("0", 64) + ".5e-30", 0, false},
		{"18446744073709551616e18", 0, false},
		{"340282350000000000000000000000000000000", 0x7f7fffff, true},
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

		for _, ep := range entries {
			// Skip 1-byte streaming on the 10k-char exponent saturation literal to keep test runtime fast;
			// DecoderWhole still covers streaming Decoder on it, and OneByteReader covers normal/long literals below.
			if ep.isStream && len(tc.literal) > 1000 {
				continue
			}

			var f float32
			if err := ep.decode(tc.literal, &f); err != nil {
				t.Fatalf("%s(%q -> float32): %v", ep.name, tc.literal, err)
			}
			if got := math.Float32bits(f); got != wantBits {
				t.Fatalf("%s(%q -> float32): got %08x, want %08x", ep.name, tc.literal, got, wantBits)
			}

			var p *float32
			if err := ep.decode(tc.literal, &p); err != nil {
				t.Fatalf("%s(%q -> *float32): %v", ep.name, tc.literal, err)
			}
			if p == nil || math.Float32bits(*p) != wantBits {
				t.Fatalf("%s(%q -> *float32): got %v, want %08x", ep.name, tc.literal, p, wantBits)
			}

			var pp **float32
			if err := ep.decode(tc.literal, &pp); err != nil {
				t.Fatalf("%s(%q -> **float32): %v", ep.name, tc.literal, err)
			}
			if pp == nil || *pp == nil || math.Float32bits(**pp) != wantBits {
				t.Fatalf("%s(%q -> **float32): got %v, want %08x", ep.name, tc.literal, pp, wantBits)
			}

			var sf struct{ F float32 }
			if err := ep.decode(`{"F":`+tc.literal+`}`, &sf); err != nil {
				t.Fatalf("%s(%q -> struct{F float32}): %v", ep.name, tc.literal, err)
			}
			if got := math.Float32bits(sf.F); got != wantBits {
				t.Fatalf("%s(%q -> struct{F float32}): got %08x, want %08x", ep.name, tc.literal, got, wantBits)
			}

			var sp struct{ F *float32 }
			if err := ep.decode(`{"F":`+tc.literal+`}`, &sp); err != nil {
				t.Fatalf("%s(%q -> struct{F *float32}): %v", ep.name, tc.literal, err)
			}
			if sp.F == nil || math.Float32bits(*sp.F) != wantBits {
				t.Fatalf("%s(%q -> struct{F *float32}): got %v, want %08x", ep.name, tc.literal, sp.F, wantBits)
			}

			var ss struct {
				F float32 `json:",string"`
			}
			if err := ep.decode(`{"F":"`+tc.literal+`"}`, &ss); err != nil {
				t.Fatalf("%s(%q -> struct{F float32 ,string}): %v", ep.name, tc.literal, err)
			}
			if got := math.Float32bits(ss.F); got != wantBits {
				t.Fatalf("%s(%q -> struct{F float32 ,string}): got %08x, want %08x", ep.name, tc.literal, got, wantBits)
			}

			var ssp struct {
				F *float32 `json:",string"`
			}
			if err := ep.decode(`{"F":"`+tc.literal+`"}`, &ssp); err != nil {
				t.Fatalf("%s(%q -> struct{F *float32 ,string}): %v", ep.name, tc.literal, err)
			}
			if ssp.F == nil || math.Float32bits(*ssp.F) != wantBits {
				t.Fatalf("%s(%q -> struct{F *float32 ,string}): got %v, want %08x", ep.name, tc.literal, ssp.F, wantBits)
			}

			var arr [2]float32
			if err := ep.decode(`[`+tc.literal+`,`+tc.literal+`]`, &arr); err != nil {
				t.Fatalf("%s(%q -> [2]float32): %v", ep.name, tc.literal, err)
			}
			if math.Float32bits(arr[0]) != wantBits || math.Float32bits(arr[1]) != wantBits {
				t.Fatalf("%s(%q -> [2]float32): got [%08x %08x], want %08x",
					ep.name, tc.literal, math.Float32bits(arr[0]), math.Float32bits(arr[1]), wantBits)
			}

			var ms map[string]float32
			if err := ep.decode(`{"k":`+tc.literal+`}`, &ms); err != nil {
				t.Fatalf("%s(%q -> map[string]float32): %v", ep.name, tc.literal, err)
			}
			if got := math.Float32bits(ms["k"]); got != wantBits {
				t.Fatalf("%s(%q -> map[string]float32): got %08x, want %08x", ep.name, tc.literal, got, wantBits)
			}

			if float32(parsed) != 0 {
				var mf map[float32]int
				if err := ep.decode(`{"`+tc.literal+`":7}`, &mf); err != nil {
					t.Fatalf("%s(%q -> map[float32]int): %v", ep.name, tc.literal, err)
				}
				if len(mf) != 1 || mf[float32(parsed)] != 7 {
					t.Fatalf("%s(%q -> map[float32]int): got %#v, want key %v", ep.name, tc.literal, mf, float32(parsed))
				}
			}

			var ifaceTarget float32
			var iface any = &ifaceTarget
			if err := ep.decode(tc.literal, &iface); err != nil {
				t.Fatalf("%s(%q -> any(&float32)): %v", ep.name, tc.literal, err)
			}
			if got := math.Float32bits(ifaceTarget); got != wantBits {
				t.Fatalf("%s(%q -> any(&float32)): got %08x, want %08x", ep.name, tc.literal, got, wantBits)
			}

			var named issue793Float32
			if err := ep.decode(tc.literal, &named); err != nil {
				t.Fatalf("%s(%q -> named float32): %v", ep.name, tc.literal, err)
			}
			if got := math.Float32bits(float32(named)); got != wantBits {
				t.Fatalf("%s(%q -> named float32): got %08x, want %08x", ep.name, tc.literal, got, wantBits)
			}
		}

		// UnmarshalOf coverage across targets
		var fOf float32
		if err := json.UnmarshalOf([]byte(tc.literal), &fOf); err != nil || math.Float32bits(fOf) != wantBits {
			t.Fatalf("UnmarshalOf(%q -> float32): got %08x, err=%v; want %08x", tc.literal, math.Float32bits(fOf), err, wantBits)
		}
		var pOf *float32
		if err := json.UnmarshalOf([]byte(tc.literal), &pOf); err != nil || pOf == nil || math.Float32bits(*pOf) != wantBits {
			t.Fatalf("UnmarshalOf(%q -> *float32): got %v, err=%v; want %08x", tc.literal, pOf, err, wantBits)
		}
		var sOf struct {
			F float32
			S float32 `json:",string"`
		}
		if err := json.UnmarshalOf([]byte(`{"F":`+tc.literal+`,"S":"`+tc.literal+`"}`), &sOf); err != nil ||
			math.Float32bits(sOf.F) != wantBits || math.Float32bits(sOf.S) != wantBits {
			t.Fatalf("UnmarshalOf(%q -> struct): got F=%08x S=%08x, err=%v; want %08x",
				tc.literal, math.Float32bits(sOf.F), math.Float32bits(sOf.S), err, wantBits)
		}
		var ifaceTargetOf float32
		var ifaceOf any = &ifaceTargetOf
		if err := json.UnmarshalOf([]byte(tc.literal), &ifaceOf); err != nil || math.Float32bits(ifaceTargetOf) != wantBits {
			t.Fatalf("UnmarshalOf(%q -> any(&float32)): got %08x, err=%v; want %08x",
				tc.literal, math.Float32bits(ifaceTargetOf), err, wantBits)
		}
		var namedOf issue793Float32
		if err := json.UnmarshalOf([]byte(tc.literal), &namedOf); err != nil || math.Float32bits(float32(namedOf)) != wantBits {
			t.Fatalf("UnmarshalOf(%q -> named float32): got %08x, err=%v; want %08x",
				tc.literal, math.Float32bits(float32(namedOf)), err, wantBits)
		}
	}

	// Slice > 64 elements (decodeLong / stream_elements.go coverage)
	longLiterals := []string{
		"1.00000005960464477550", "-1.00000005960464477550",
		"7.038531e-26", "-7.038531e-26", "9000000000.0000001",
		"3.4028235e38", "-3.4028235e38", "3.4028235677973366e38",
		"1.401298464324817e-45", "-0", "0." + strings.Repeat("0", 25) + "34028235e64",
		"18446744073709551616.5",
	}
	var sliceElems []string
	var wantSliceBits []uint32
	for i := 0; i < 72; i++ {
		lit := longLiterals[i%len(longLiterals)]
		sliceElems = append(sliceElems, lit)
		v, err := strconv.ParseFloat(lit, 32)
		if err != nil {
			t.Fatal(err)
		}
		wantSliceBits = append(wantSliceBits, math.Float32bits(float32(v)))
	}
	longArrayDoc := "[" + strings.Join(sliceElems, ",") + "]"
	for _, decode := range []struct {
		name string
		fn   func(v any) error
	}{
		{"Unmarshal", func(v any) error { return json.Unmarshal([]byte(longArrayDoc), v) }},
		{"UnmarshalOf", func(v any) error { return json.UnmarshalOf([]byte(longArrayDoc), v.(*[]float32)) }},
		{"DecoderWhole", func(v any) error { return json.NewDecoder(strings.NewReader(longArrayDoc)).Decode(v) }},
		{"DecoderOneByte", func(v any) error {
			return json.NewDecoder(iotest.OneByteReader(strings.NewReader(longArrayDoc))).Decode(v)
		}},
	} {
		var got []float32
		if err := decode.fn(&got); err != nil {
			t.Fatalf("%s([]float32 len 72): %v", decode.name, err)
		}
		if len(got) != len(wantSliceBits) {
			t.Fatalf("%s([]float32 len 72): len=%d, want %d", decode.name, len(got), len(wantSliceBits))
		}
		for i, wantB := range wantSliceBits {
			if gotB := math.Float32bits(got[i]); gotB != wantB {
				t.Fatalf("%s([]float32)[%d] (%s): got %08x, want %08x", decode.name, i, sliceElems[i], gotB, wantB)
			}
		}
	}

	// Overflow inputs: must return UnmarshalTypeError and leave target unchanged
	overflowCases := []string{
		"3.4028235677973367e38",
		"-3.4028235677973367e38",
		"1e40",
		"-1e40",
		"1" + strings.Repeat("0", 64) + ".5",
		expSatOverflow,
	}
	for _, lit := range overflowCases {
		for _, ep := range entries {
			if ep.isStream && len(lit) > 1000 {
				continue
			}
			const sentinel = float32(42.25)
			f := sentinel
			var typeErr *json.UnmarshalTypeError
			if err := ep.decode(lit, &f); !errors.As(err, &typeErr) {
				t.Fatalf("%s(%q -> float32): got err=%v, want UnmarshalTypeError", ep.name, lit, err)
			}
			if f != sentinel {
				t.Fatalf("%s(%q -> float32): modified target to %v", ep.name, lit, f)
			}

			sf := struct{ F, X float32 }{F: sentinel}
			if err := ep.decode(`{"F":`+lit+`,"X":1}`, &sf); !errors.As(err, &typeErr) {
				t.Fatalf("%s(%q -> struct): got err=%v, want UnmarshalTypeError", ep.name, lit, err)
			}
			if sf.F != sentinel || sf.X != 1 {
				t.Fatalf("%s(%q -> struct): got %+v, want F=%v X=1", ep.name, lit, sf, sentinel)
			}

			ss := struct {
				F float32 `json:",string"`
			}{F: sentinel}
			if err := ep.decode(`{"F":"`+lit+`"}`, &ss); !errors.As(err, &typeErr) {
				t.Fatalf("%s(%q -> struct ,string): got err=%v, want UnmarshalTypeError", ep.name, lit, err)
			}
			if ss.F != sentinel {
				t.Fatalf("%s(%q -> struct ,string): modified target to %v", ep.name, lit, ss.F)
			}

			ifaceTarget := sentinel
			var iface any = &ifaceTarget
			if err := ep.decode(lit, &iface); !errors.As(err, &typeErr) {
				t.Fatalf("%s(%q -> any(&float32)): got err=%v, want UnmarshalTypeError", ep.name, lit, err)
			}
			if ifaceTarget != sentinel {
				t.Fatalf("%s(%q -> any(&float32)): modified target to %v", ep.name, lit, ifaceTarget)
			}
		}

		const sentinel = float32(42.25)
		fOf := sentinel
		var typeErr *json.UnmarshalTypeError
		if err := json.UnmarshalOf([]byte(lit), &fOf); !errors.As(err, &typeErr) {
			t.Fatalf("UnmarshalOf(%q -> float32): got err=%v, want UnmarshalTypeError", lit, err)
		}
		if fOf != sentinel {
			t.Fatalf("UnmarshalOf(%q -> float32): modified target to %v", lit, fOf)
		}
	}

	// Malformed inputs: must return SyntaxError (or io.ErrUnexpectedEOF on truncated stream) and leave target unchanged.
	// Note: in a streaming Decoder, top-level "01" decodes "0" and leaves "1" as the next stream value (matching encoding/json),
	// whereas {"F":01} and Unmarshal("01") must fail with SyntaxError.
	for _, bad := range []string{"NaN", "Infinity", "-Infinity", "1.", "01", "+1", ".5", "1e", "1e+"} {
		for _, ep := range entries {
			const sentinel = float32(7.5)
			if !(ep.name != "Unmarshal" && bad == "01") {
				f := sentinel
				var syntaxErr *json.SyntaxError
				if err := ep.decode(bad, &f); !errors.As(err, &syntaxErr) && !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("%s(%q -> float32): got err=%v, want SyntaxError or io.ErrUnexpectedEOF", ep.name, bad, err)
				}
				if f != sentinel {
					t.Fatalf("%s(%q -> float32): modified target to %v", ep.name, bad, f)
				}
			}

			sf := struct{ F float32 }{F: sentinel}
			var syntaxErr *json.SyntaxError
			if err := ep.decode(`{"F":`+bad+`}`, &sf); !errors.As(err, &syntaxErr) {
				t.Fatalf("%s({\"F\":%s} -> struct): got err=%v, want SyntaxError", ep.name, bad, err)
			}
			if (ep.name == "Unmarshal" || bad != "01") && sf.F != sentinel {
				t.Fatalf("%s({\"F\":%s} -> struct): modified target to %v", ep.name, bad, sf.F)
			}
		}
		const sentinel = float32(7.5)
		fOf := sentinel
		var syntaxErr *json.SyntaxError
		if err := json.UnmarshalOf([]byte(bad), &fOf); !errors.As(err, &syntaxErr) {
			t.Fatalf("UnmarshalOf(%q -> float32): got err=%v, want SyntaxError", bad, err)
		}
		if fOf != sentinel {
			t.Fatalf("UnmarshalOf(%q -> float32): modified target to %v", bad, fOf)
		}
	}
}
