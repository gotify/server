package error

import (
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
)

type emptyFieldError struct {
	validator.FieldError
	tag string
}

func (e emptyFieldError) Field() string { return "" }
func (e emptyFieldError) Tag() string   { return e.tag }

func TestValidationErrorEmptyField(t *testing.T) {
	assert.NotPanics(t, func() {
		assert.Equal(t, "Field '' is required", validationErrorToText(emptyFieldError{tag: "required"}))
	})
}
