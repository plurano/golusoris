// SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
//
// SPDX-License-Identifier: EUPL-1.2

package validate_test

import (
	"strings"
	"testing"

	"github.com/plurano/golusoris/core/errors"
	"github.com/plurano/golusoris/core/validate"
)

type user struct {
	Name  string `json:"name"  validate:"required"`
	Email string `json:"email" validate:"required,email"`
	Age   int    `json:"age"   validate:"gte=0,lte=130"`
}

func TestValidateOK(t *testing.T) {
	t.Parallel()
	v := validate.New()
	if err := v.Struct(user{Name: "x", Email: "x@y.com", Age: 5}); err != nil {
		t.Errorf("expected nil, got %v", err)
	}
}

func TestValidateVar(t *testing.T) {
	t.Parallel()
	v := validate.New()
	if err := v.Var("user@example.com", "email"); err != nil {
		t.Errorf("valid email: %v", err)
	}
	if err := v.Var("not-an-email", "email"); err == nil {
		t.Error("expected error for invalid email")
	}
}

func TestValidateRaw(t *testing.T) {
	t.Parallel()
	v := validate.New()
	if v.Raw() == nil {
		t.Error("Raw() returned nil")
	}
}

func TestValidateFails(t *testing.T) {
	t.Parallel()
	v := validate.New()
	err := v.Struct(user{Email: "not-an-email", Age: -1})
	if err == nil {
		t.Fatal("expected error")
	}
	var ge *errors.Error
	if !errors.As(err, &ge) || ge.Code != errors.CodeValidation {
		t.Errorf("expected CodeValidation, got %+v", err)
	}
	// Error message should reference json field names, not Go field names.
	if !strings.Contains(err.Error(), "email") || !strings.Contains(err.Error(), "name") {
		t.Errorf("expected json field names in error: %s", err.Error())
	}
}

func TestIsNil(t *testing.T) {
	t.Parallel()
	var typedNil *user
	for _, test := range []struct {
		name  string
		value any
		want  bool
	}{
		{name: "nil", value: nil, want: true},
		{name: "typed nil pointer", value: typedNil, want: true},
		{name: "nil map", value: map[string]string(nil), want: true},
		{name: "value", value: user{}, want: false},
		{name: "non-nil pointer", value: &user{}, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := validate.IsNil(test.value); got != test.want {
				t.Fatalf("IsNil(%T) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}
