// Package configvalidator validates service configuration structs at startup.
package configvalidator

import (
	"errors"
	"os"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/zeromicro/go-zero/core/logx"
)

var validate = validator.New()

// MustValidate exits before either service can initialize dependencies or bind listeners.
func MustValidate(cfg any) {
	if err := check(cfg); err != nil {
		logx.Error(err)
		os.Exit(1)
	}
}

func check(cfg any) error {
	err := validate.Struct(cfg)
	if err == nil {
		if c, ok := cfg.(interface{ ValidateSettings() error }); ok {
			return c.ValidateSettings()
		}
		return nil
	}
	violations, ok := errors.AsType[validator.ValidationErrors](err)
	if !ok {
		return errors.New("invalid config")
	}

	// Render only field paths. Even a map key in a validator namespace can be sensitive.
	fields := make([]string, 0, len(violations))
	for _, violation := range violations {
		path, _, _ := strings.Cut(violation.StructNamespace(), "[")
		fields = append(fields, strings.TrimPrefix(path, "Config."))
	}
	return errors.New("invalid config: " + strings.Join(fields, ", "))
}
