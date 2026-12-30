// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package yaml is the framework's single YAML codec. It wraps go.yaml.in/yaml/v4
// (the maintained successor of gopkg.in/yaml.v3) so every app and tool in the
// fleet shares one pinned parser instead of each requiring its own. Decoding is
// bounded by [MaxDocumentSize] and strict by default — unknown fields are an
// error, which is what manifests and lockfiles want. Set [Options.Lenient] for
// forgiving reads.
package yaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	yamlv4 "go.yaml.in/yaml/v4"

	gerr "github.com/golusoris/golusoris/core/errors"
)

// MaxDocumentSize bounds a single decode (Power-of-10 rule 2: no unbounded
// input). Manifests are KiB-scale; 8 MiB leaves generous headroom.
const MaxDocumentSize int64 = 8 << 20

// DefaultIndent is the indent used when encoding.
const DefaultIndent = 2

// The YAML emitter supports only these indents.
const (
	minIndent = 2
	maxIndent = 9
)

// ErrTooLarge is returned when the input exceeds the configured size limit.
var ErrTooLarge = errors.New("yaml: document exceeds size limit")

// Options tunes a codec. The zero value is strict decoding, [DefaultIndent]
// encoding, and the [MaxDocumentSize] input bound.
type Options struct {
	// Lenient allows unknown fields when decoding into structs.
	Lenient bool
	// Indent overrides DefaultIndent for encoding. Values outside 2 to 9 use DefaultIndent.
	Indent int
	// MaxSize overrides MaxDocumentSize for decoding (0 = default).
	MaxSize int64
}

// indent returns Indent when the emitter supports it, else DefaultIndent.
func (o Options) indent() int {
	if o.Indent >= minIndent && o.Indent <= maxIndent {
		return o.Indent
	}
	return DefaultIndent
}

func (o Options) maxSize() int64 {
	if o.MaxSize > 0 {
		return o.MaxSize
	}
	return MaxDocumentSize
}

// Marshal encodes v as a YAML document with [DefaultIndent].
func Marshal(v any) ([]byte, error) { return Options{}.Marshal(v) }

// Marshal encodes v as a YAML document.
func (o Options) Marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := o.Encode(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Encode writes v as a YAML document to w.
func (o Options) Encode(w io.Writer, v any) error {
	// Without these options v4 wraps at 80 columns; some multiline strings still differ from v3 output.
	enc, err := yamlv4.NewDumper(w, yamlv4.WithV3Defaults(), yamlv4.WithIndent(o.indent()), yamlv4.WithLineWidth(-1))
	if err != nil {
		return fmt.Errorf("yaml: new encoder: %w", err)
	}
	if err = enc.Dump(v); err != nil {
		return fmt.Errorf("yaml: encode: %w", err)
	}
	if err = enc.Close(); err != nil {
		return fmt.Errorf("yaml: close encoder: %w", err)
	}
	return nil
}

// Unmarshal decodes data into v, rejecting unknown fields.
func Unmarshal(data []byte, v any) error { return Options{}.Unmarshal(data, v) }

// UnmarshalLenient decodes data into v, ignoring unknown fields.
func UnmarshalLenient(data []byte, v any) error {
	return Options{Lenient: true}.Unmarshal(data, v)
}

// Unmarshal decodes data into v.
func (o Options) Unmarshal(data []byte, v any) error {
	if int64(len(data)) > o.maxSize() {
		return fmt.Errorf("%w: %d bytes > %d", ErrTooLarge, len(data), o.maxSize())
	}
	return o.Decode(bytes.NewReader(data), v)
}

// Decode reads one YAML document from r into v. Reads stop at MaxSize+1 bytes
// so an oversized stream fails closed instead of being buffered whole. An
// empty document leaves v untouched.
func (o Options) Decode(r io.Reader, v any) error {
	limit := o.maxSize()
	data, err := io.ReadAll(&io.LimitedReader{R: r, N: limit + 1})
	if err != nil {
		return fmt.Errorf("yaml: read: %w", err)
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("%w: more than %d bytes", ErrTooLarge, limit)
	}
	dec := yamlv4.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(!o.Lenient)
	if err := dec.Decode(v); err != nil {
		// Checked before io.EOF, because a hook error can wrap io.EOF too.
		if load, ok := errors.AsType[*yamlv4.LoadErrors](err); ok {
			return &decodeError{load: load}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("yaml: decode: %w", err)
	}
	return nil
}

// decodeError lets errors.As reach the error of an unmarshal hook; the As method of v4 LoadErrors stops at its entries.
type decodeError struct{ load *yamlv4.LoadErrors }

// Error returns the yaml v4 text behind the package prefix.
func (e *decodeError) Error() string { return "yaml: decode: " + e.load.Error() }

// Is reports whether an error in the tree below matches target. The Is method
// of v4 LoadErrors opens its entries itself, so an Unwrap method here would
// repeat that walk at every nested decode.
func (e *decodeError) Is(target error) bool { return errors.Is(e.load, target) }

// As sets target to the first match in the tree below, in document order. It
// opens nested LoadErrors values too: a hook can wrap one.
func (e *decodeError) As(target any) bool {
	for stack := []error{e.load}; len(stack) > 0; {
		next := stack[len(stack)-1]
		if assignError(next, target) {
			return true
		}
		stack = stack[:len(stack)-1]
		for _, err := range slices.Backward(wrappedErrors(next)) {
			stack = append(stack, err)
		}
	}
	return false
}

// assignError is the errors.As step for err alone, without the errors it wraps.
func assignError(err error, target any) bool {
	to := reflect.ValueOf(target).Elem()
	if from := reflect.ValueOf(err); from.Type().AssignableTo(to.Type()) {
		to.Set(from)
		return true
	}
	as, ok := any(err).(interface{ As(target any) bool })
	return ok && as.As(target)
}

// wrappedErrors returns a new slice of the errors directly below err.
func wrappedErrors(err error) []error {
	var below []error
	switch e := any(err).(type) {
	case *yamlv4.LoadErrors:
		for _, load := range e.Errors {
			below = append(below, load)
		}
	case interface{ Unwrap() error }:
		below = []error{e.Unwrap()}
	case interface{ Unwrap() []error }:
		below = slices.Clone(e.Unwrap())
	}
	return slices.DeleteFunc(below, func(err error) bool { return err == nil })
}

// ReadFile decodes the YAML file at path into v (strict).
func ReadFile(path string, v any) error { return Options{}.ReadFile(path, v) }

// ReadFile decodes the YAML file at path into v.
func (o Options) ReadFile(path string, v any) (err error) {
	f, err := os.Open(path) // #nosec G304 -- manifest path is caller-controlled by design (library API); size-bounded by Decode
	if err != nil {
		return fmt.Errorf("yaml: open %s: %w", path, err)
	}
	defer gerr.CloseInto(f, &err, "yaml: close "+path)
	if err := o.Decode(f, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// WriteFile encodes v and writes it to path atomically (temp file + rename in
// the same directory) with perm, so a crash never leaves a half-written
// manifest behind.
func WriteFile(path string, v any, perm os.FileMode) error {
	return Options{}.WriteFile(path, v, perm)
}

// WriteFile encodes v and writes it to path atomically with perm.
func (o Options) WriteFile(path string, v any, perm os.FileMode) error {
	data, err := o.Marshal(v)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("yaml: create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if err := writeAndClose(tmp, data, perm); err != nil {
		return removeTemp(tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return removeTemp(tmpName, fmt.Errorf("yaml: rename %s: %w", path, err))
	}
	return nil
}

// removeTemp deletes the leftover temp file after a failed write and joins a
// removal failure onto the primary error instead of discarding it.
func removeTemp(tmpName string, err error) error {
	if rerr := os.Remove(tmpName); rerr != nil {
		return errors.Join(err, fmt.Errorf("yaml: remove temp %s: %w", tmpName, rerr))
	}
	return err
}

func writeAndClose(f *os.File, data []byte, perm os.FileMode) (err error) {
	defer gerr.CloseJoin(f, &err, "yaml: close "+f.Name())
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("yaml: write %s: %w", f.Name(), err)
	}
	if err := f.Chmod(perm); err != nil {
		return fmt.Errorf("yaml: chmod %s: %w", f.Name(), err)
	}
	return nil
}
