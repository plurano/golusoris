// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

// Package validate wraps go-playground/validator with golusoris conventions:
// errors map to [errors.Validation] with a structured message describing
// failed fields by their JSON name.
//
// Apps inject [*Validator] via fx and call Struct/Var.
package validate

import (
	"errors"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
	"go.uber.org/fx"

	gerr "github.com/plurano/golusoris/core/errors"
	"github.com/plurano/golusoris/core/validate/nilcheck"
)

// Validator wraps *validator.Validate.
type Validator struct{ v *validator.Validate }

// IsNil reports whether value is nil, including an interface that contains a
// typed-nil channel, function, map, pointer, or slice.
func IsNil(value any) bool {
	return nilcheck.IsNil(value)
}

// New returns a Validator with sane defaults: tag name "validate", json-name
// extraction so error messages reference the wire field name not the Go
// field.
func New() *Validator {
	v := validator.New(validator.WithRequiredStructEnabled())

	v.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name, _, _ := strings.Cut(fld.Tag.Get("json"), ",")
		if name == "-" {
			return ""
		}
		if name == "" {
			return fld.Name
		}
		return name
	})

	return &Validator{v: v}
}

// Struct validates a struct using its `validate:"..."` tags. Returns nil on
// success, a [*gerr.Error] with [gerr.CodeValidation] on failure. The Cause
// is the underlying validator.ValidationErrors so callers can introspect.
func (v *Validator) Struct(s any) error {
	if err := v.v.Struct(s); err != nil {
		return gerr.Wrap(err, gerr.CodeValidation, formatErrors(err))
	}
	return nil
}

// Var validates a single value against a tag string. Same error semantics as
// Struct.
func (v *Validator) Var(value any, tag string) error {
	if err := v.v.Var(value, tag); err != nil {
		return gerr.Wrap(err, gerr.CodeValidation, formatErrors(err))
	}
	return nil
}

// Raw exposes the underlying *validator.Validate for advanced use (custom
// validator registration, etc.).
func (v *Validator) Raw() *validator.Validate { return v.v }

func formatErrors(err error) string {
	var ve validator.ValidationErrors
	if !errors.As(err, &ve) {
		return err.Error()
	}
	parts := make([]string, 0, len(ve))
	for _, fe := range ve {
		parts = append(parts, fe.Field()+": "+fe.Tag())
	}
	return strings.Join(parts, ", ")
}

// Module provides a *Validator via fx.
var Module = fx.Module(
	"golusoris.validate",
	fx.Provide(New),
)
