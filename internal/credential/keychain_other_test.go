//go:build !darwin

package credential

import (
	"context"
	"strings"
	"testing"
)

func Test_keychain_unsupported(t *testing.T) {
	_, _, err := Parse("keychain:my-service")
	if err == nil || !strings.Contains(err.Error(), "only supported on macOS") {
		t.Errorf("Parse error = %v", err)
	}
	if _, err := keychainScheme.new("x", Deps{}).Get(context.Background()); err == nil {
		t.Error("Get must fail on non-macOS")
	}
	if IsExperimental("keychain:x") {
		t.Error("keychain must not be experimental")
	}
}
