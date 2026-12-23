// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package yaml_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	yamlv4 "go.yaml.in/yaml/v4"

	"github.com/golusoris/golusoris/core/codec/yaml"
)

type manifest struct {
	Version int               `yaml:"version"`
	Name    string            `yaml:"name"`
	Tags    []string          `yaml:"tags,omitempty"`
	Meta    map[string]string `yaml:"meta,omitempty"`
}

func TestMarshalRoundTrip(t *testing.T) {
	t.Parallel()
	in := manifest{Version: 1, Name: "praetor", Tags: []string{"a", "b"}, Meta: map[string]string{"k": "v"}}
	data, err := yaml.Marshal(in)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.Contains(string(data), "  - a\n") {
		t.Fatalf("expected 2-space indent, got:\n%s", data)
	}
	var out manifest
	if err := yaml.Unmarshal(data, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if out.Name != in.Name || len(out.Tags) != 2 || out.Meta["k"] != "v" {
		t.Fatalf("round trip mismatch: %+v", out)
	}
}

func TestUnmarshalStrictVsLenient(t *testing.T) {
	t.Parallel()
	src := []byte("version: 1\nname: x\nunknown_field: boom\n")
	var m manifest
	if err := yaml.Unmarshal(src, &m); err == nil {
		t.Fatal("strict decode must reject unknown fields")
	}
	if err := yaml.UnmarshalLenient(src, &m); err != nil {
		t.Fatalf("lenient decode: %v", err)
	}
	if m.Name != "x" {
		t.Fatalf("lenient decode lost data: %+v", m)
	}
}

func TestDecodeBoundaries(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		opts    yaml.Options
		input   string
		wantErr error
	}{
		{name: "empty document is a no-op", input: "", wantErr: nil},
		{name: "exactly at limit passes", opts: yaml.Options{MaxSize: 8}, input: "name: x\n", wantErr: nil},
		{name: "one byte over limit fails closed", opts: yaml.Options{MaxSize: 7}, input: "name: x\n", wantErr: yaml.ErrTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var m manifest
			err := tc.opts.Decode(strings.NewReader(tc.input), &m)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestUnmarshalInvalid(t *testing.T) {
	t.Parallel()
	var m manifest
	if err := yaml.Unmarshal([]byte("version: [unterminated"), &m); err == nil {
		t.Fatal("expected syntax error")
	}
	if err := yaml.Unmarshal(bytes.Repeat([]byte("a"), int(yaml.MaxDocumentSize)+1), &m); !errors.Is(err, yaml.ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
}

func TestReadWriteFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "m.yaml")
	in := manifest{Version: 2, Name: "fleet"}
	if err := yaml.WriteFile(path, in, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temp file leaked: %d entries", len(entries))
	}
	var out manifest
	if err := yaml.ReadFile(path, &out); err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if out.Version != in.Version || out.Name != in.Name {
		t.Fatalf("got %+v want %+v", out, in)
	}
	if err := yaml.ReadFile(filepath.Join(dir, "missing.yaml"), &out); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestEncodeIndentOption(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := (yaml.Options{Indent: 4}).Encode(&buf, manifest{Tags: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "    - x\n") {
		t.Fatalf("expected 4-space indent:\n%s", buf.String())
	}
}

// TestEncodeKeepsLongStringsOnOneLine guards against the v4 default of wrapping at 80 columns.
func TestEncodeKeepsLongStringsOnOneLine(t *testing.T) {
	t.Parallel()
	words := strings.Repeat("word ", 40) + "end"
	tests := []struct{ name, value, want string }{
		{name: "plain", value: words, want: "name: " + words + "\n"},
		{name: "quoted", value: "- " + words, want: "name: '- " + words + "'\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := yaml.Marshal(map[string]string{"name": tc.value})
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

// TestEncodeIndentBounds pins the exact layout at, inside and outside the supported indent range.
func TestEncodeIndentBounds(t *testing.T) {
	t.Parallel()
	in := map[string]any{"a": map[string]any{"b": []string{"x"}}}
	for indent, width := range map[int]int{-1: 2, 0: 2, 1: 2, 2: 2, 3: 3, 9: 9, 10: 2} {
		t.Run(strconv.Itoa(indent), func(t *testing.T) {
			t.Parallel()
			got, err := yaml.Options{Indent: indent}.Marshal(in)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			pad := strings.Repeat(" ", width)
			want := "a:\n" + pad + "b:\n" + pad + pad + "- x\n"
			if string(got) != want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestEncodeUnsupportedValue verifies that a value without a YAML form is an error, not a panic.
func TestEncodeUnsupportedValue(t *testing.T) {
	t.Parallel()
	if got, err := yaml.Marshal(map[string]any{"c": make(chan int)}); err == nil {
		t.Fatalf("Marshal of a channel returned %q and no error", got)
	}
}

// TestEncodeMultilineStrings pins the block layout of strings that v3 wrote differently.
func TestEncodeMultilineStrings(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, value, want string }{
		{name: "leading newline", value: "\na", want: "k: |-\n\n  a\n"},
		{name: "space before newline", value: "aa \n", want: "k: |\n  aa \n"},
		{name: "leading blank", value: " a \n", want: "k: |2\n   a \n"},
		{name: "whitespace only", value: "  \t\n", want: "k: \"  \\t\\n\"\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := yaml.Marshal(map[string]string{"k": tc.value})
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			var out map[string]string
			if err := yaml.Unmarshal(got, &out); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if out["k"] != tc.value {
				t.Fatalf("read back %q, want %q", out["k"], tc.value)
			}
		})
	}
}

// TestDecodeNumberIntoInt verifies that a number is refused rather than truncated.
func TestDecodeNumberIntoInt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input   string
		want    int
		wantErr bool
	}{
		{input: "1.0", want: 1},
		{input: "1e3", want: 1000},
		{input: "1.5", wantErr: true},
		{input: "-1.5", wantErr: true},
		{input: "-.inf", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			var got int
			err := yaml.Unmarshal([]byte(tc.input), &got)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got %d, err %v; want %d, error %t", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

// TestDecodeTextUnmarshaler verifies that a text type takes a scalar and refuses a sequence.
func TestDecodeTextUnmarshaler(t *testing.T) {
	t.Parallel()
	var ip net.IP
	if err := yaml.Unmarshal([]byte("192.0.2.1"), &ip); err != nil || ip.String() != "192.0.2.1" {
		t.Fatalf("scalar: got %v, err %v", ip, err)
	}
	if err := yaml.Unmarshal([]byte("[1, 2, 3, 4]"), &ip); err == nil {
		t.Fatalf("sequence decoded into %v without an error", ip)
	}
}

type nodeHook struct{ value string }

func (h *nodeHook) UnmarshalYAML(n *yamlv4.Node) error { return n.Decode(&h.value) }

type funcHook struct{ value string }

func (h *funcHook) UnmarshalYAML(decode func(any) error) error { return decode(&h.value) }

// TestDecodeHooks verifies both hook forms the migration note recommends.
func TestDecodeHooks(t *testing.T) {
	t.Parallel()
	var out struct {
		Node nodeHook `yaml:"node"`
		Func funcHook `yaml:"func"`
	}
	if err := yaml.Unmarshal([]byte("node: a\nfunc: b\n"), &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if out.Node.value != "a" || out.Func.value != "b" {
		t.Fatalf("hooks got %+v", out)
	}
}

var errHook = errors.New("hook sentinel")

type hookError struct{ code int }

func (e *hookError) Error() string { return fmt.Sprintf("hook code %d", e.code) }

func (e *hookError) Unwrap() error { return errHook }

type failingNodeHook struct{}

func (*failingNodeHook) UnmarshalYAML(*yamlv4.Node) error { return &hookError{code: 1} }

type failingFuncHook struct{}

func (*failingFuncHook) UnmarshalYAML(func(any) error) error { return &hookError{code: 2} }

type failingText struct{}

func (*failingText) UnmarshalText([]byte) error { return &hookError{code: 3} }

// wrappingHook decodes two failing fields and wraps each result, as a hook that adds context does.
type wrappingHook struct{}

func (*wrappingHook) UnmarshalYAML(n *yamlv4.Node) error {
	var number int
	var text failingText
	return errors.Join(fmt.Errorf("number: %w", n.Decode(&number)), fmt.Errorf("text: %w", n.Decode(&text)))
}

// outerHook wraps the result of a hook that wraps too.
type outerHook struct{}

func (*outerHook) UnmarshalYAML(n *yamlv4.Node) error {
	return fmt.Errorf("outer: %w", n.Decode(&wrappingHook{}))
}

// TestDecodeHookError verifies that callers can still find the error a hook returned.
func TestDecodeHookError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		input  string
		target any
		code   int
	}{
		{name: "node hook", input: "a", target: &failingNodeHook{}, code: 1},
		{name: "func hook", input: "a", target: &failingFuncHook{}, code: 2},
		{name: "text hook", input: "a", target: &failingText{}, code: 3},
		{name: "wrapped decode error", input: "a", target: &wrappingHook{}, code: 3},
		{name: "nested wrapped decode error", input: "a", target: &outerHook{}, code: 3},
		{name: "first in document order", input: "a: x\nb: y\n", target: &struct {
			A outerHook       `yaml:"a"`
			B failingNodeHook `yaml:"b"`
		}{}, code: 3},
		{name: "second error", input: "a: x\nb: y\n", target: &struct {
			A int         `yaml:"a"`
			B failingText `yaml:"b"`
		}{}, code: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := yaml.Unmarshal([]byte(tc.input), tc.target)
			var hook *hookError
			if !errors.As(err, &hook) || hook.code != tc.code {
				t.Fatalf("errors.As: got %+v from %v, want code %d", hook, err, tc.code)
			}
			if !errors.Is(err, errHook) {
				t.Fatalf("errors.Is does not find the sentinel in %v", err)
			}
			var load *yamlv4.LoadErrors
			if !errors.As(err, &load) || !strings.HasPrefix(err.Error(), "yaml: decode: ") {
				t.Fatalf("got %v, want a prefixed LoadErrors", err)
			}
		})
	}
}

// returningHook fails with the error it holds, as a hook that decodes nested YAML itself does.
type returningHook struct{ err error }

func (h *returningHook) UnmarshalYAML(*yamlv4.Node) error { return fmt.Errorf("nested: %w", h.err) }

// countingError counts how often errors.Is and errors.As look at it.
type countingError struct{ is, as int }

func (*countingError) Error() string { return "counting" }

func (e *countingError) Is(error) bool {
	e.is++
	return false
}

func (e *countingError) As(any) bool {
	e.as++
	return false
}

// TestDecodeErrorLookupCost verifies that errors.Is and errors.As look at an
// error once, however many decodes of this package and of yaml v4 lie above it.
func TestDecodeErrorLookupCost(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{1, 2, 8} {
		leaf := &countingError{}
		err := error(leaf)
		for range depth {
			err = yamlv4.Unmarshal([]byte("a"), &returningHook{err: err})
			err = yaml.Unmarshal([]byte("a"), &returningHook{err: err})
		}
		if errors.Is(err, errHook) || leaf.is != 1 {
			t.Errorf("depth %d: errors.Is looked at the innermost error %d times, want 1", depth, leaf.is)
		}
		if _, ok := errors.AsType[*hookError](err); ok || leaf.as != 1 {
			t.Errorf("depth %d: errors.As looked at the innermost error %d times, want 1", depth, leaf.as)
		}
		if found, ok := errors.AsType[*countingError](err); !ok || found != leaf {
			t.Errorf("depth %d: errors.As does not find the innermost error in %v", depth, err)
		}
	}
}

type eofText struct{}

func (*eofText) UnmarshalText([]byte) error { return fmt.Errorf("short value: %w", io.EOF) }

// TestDecodeAfterHookError verifies that a hook error wrapping io.EOF is not
// taken for an empty document, and that later fields are still decoded.
func TestDecodeAfterHookError(t *testing.T) {
	t.Parallel()
	var out struct {
		A eofText `yaml:"a"`
		B string  `yaml:"b"`
	}
	if err := yaml.Unmarshal([]byte("a: x\nb: y\n"), &out); !errors.Is(err, io.EOF) {
		t.Fatalf("got err %v, want the hook error", err)
	}
	if out.B != "y" {
		t.Fatalf("field after the failing hook: got %q, want y", out.B)
	}
}

// TestDecodeSyntax pins parser behaviour that changed from yaml v3. An empty
// want means the input is refused.
func TestDecodeSyntax(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, input, want string }{
		{name: "comment after space", input: `k: "v" # c`, want: `map[string]interface {}{"k":"v"}`},
		{name: "comment after quote", input: `k: "v"# c`},
		{name: "comment after flow", input: `k: [a]# c`},
		{name: "comment after block header", input: "k: |# c\n  a\n"},
		{name: "lone dash in flow", input: `[-]`},
		{name: "escaped single quote", input: `"\'"`},
		{name: "tag with flow character", input: `!, a`},
		{name: "text after quoted root", input: `"v" x`},
		{name: "text after flow root", input: `{a: 1} x`},
		{name: "colon before flow end", input: `[a:]`, want: `[]interface {}{map[string]interface {}{"a":interface {}(nil)}}`},
		{name: "question mark in flow", input: `[?a]`, want: `[]interface {}{"?a"}`},
		{name: "bare tag", input: `!`, want: `""`},
		{name: "signed binary digits", input: `0b+1`, want: `"0b+1"`},
		{name: "top level block scalar", input: "|\na\n", want: `"a\n"`},
		{name: "blank last line without newline", input: "k: |\n a\n  ", want: `map[string]interface {}{"k":"a\n \n"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out any
			err := yaml.Unmarshal([]byte(tc.input), &out)
			if tc.want == "" {
				if err == nil {
					t.Fatalf("%q decoded into %#v without an error", tc.input, out)
				}
				return
			}
			if got := fmt.Sprintf("%#v", out); err != nil || got != tc.want {
				t.Fatalf("%q: got %s, err %v; want %s", tc.input, got, err, tc.want)
			}
		})
	}
}

// aliasInput returns a document that uses one anchor with the given number of keys.
func aliasInput(keys, uses int, item string) []byte {
	var b strings.Builder
	b.WriteString("base: &base\n")
	for i := range keys {
		fmt.Fprintf(&b, "  k%d: 1\n", i)
	}
	b.WriteString("items:\n" + strings.Repeat("  - "+item+"\n", uses))
	return []byte(b.String())
}

// TestDecodeAliasLimit pins the limit on alias work. v4 counts a merge key
// higher than v3 did and refuses the third document, which v3 accepted.
func TestDecodeAliasLimit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		input   []byte
		wantErr bool
	}{
		{name: "few merges", input: aliasInput(10, 10, "{<<: *base, name: a}")},
		{name: "plain aliases", input: aliasInput(150, 100, "{base: *base, name: a}")},
		{name: "many merges", input: aliasInput(150, 100, "{<<: *base, name: a}"), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out map[string]any
			err := yaml.Unmarshal(tc.input, &out)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got err %v, want error %t", err, tc.wantErr)
			}
			if tc.wantErr && !strings.Contains(err.Error(), "excessive aliasing") {
				t.Fatalf("got err %v, want the alias limit", err)
			}
		})
	}
}

type namedString string

// TestDecodeNamedString verifies that a named string type refuses a custom tag
// and that an unquoted merge marker is dropped, where a plain string keeps both.
func TestDecodeNamedString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input     string
		plain     string
		named     namedString
		wantError bool
	}{
		{input: "a", plain: "a", named: "a"},
		{input: "!foo a", plain: "a", wantError: true},
		{input: "<<", plain: "<<"},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			var plain string
			if err := yaml.Unmarshal([]byte(tc.input), &plain); err != nil || plain != tc.plain {
				t.Fatalf("string: got %q, err %v; want %q", plain, err, tc.plain)
			}
			var named namedString
			err := yaml.Unmarshal([]byte(tc.input), &named)
			if (err != nil) != tc.wantError || named != tc.named {
				t.Fatalf("named: got %q, err %v; want %q, error %t", named, err, tc.named, tc.wantError)
			}
		})
	}
}
