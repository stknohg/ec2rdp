// Package credential retrieves an RDP username and password from an external vault.
//
// A vault is specified as "<scheme>:<reference>". To add a scheme, add a file which defines a
// scheme value and add one line to the schemes registry below.
package credential

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/source"
)

// Credential is a username and password pair.
type Credential struct {
	UserName string
	Password string
}

// Provider retrieves a credential from a vault.
type Provider interface {
	Get(ctx context.Context) (*Credential, error)
}

// Deps holds lazily created dependencies of the providers.
type Deps struct {
	SSM func() ssm.SSMAPI
	// Verbose prints a message shown only with --verbose (may be nil). It must never be given a secret.
	Verbose func(format string, args ...any)
}

// verbose calls Deps.Verbose if it is set.
func (d Deps) verbose(format string, args ...any) {
	if d.Verbose != nil {
		d.Verbose(format, args...)
	}
}

type scheme struct {
	// validate checks the reference without accessing the vault.
	validate func(ref string) error
	// new creates the provider. (The reference has already been validated)
	new func(ref string, deps Deps) Provider
	// experimental marks the scheme as an experimental feature (a warning is shown when it is used).
	experimental bool
}

// schemes is the registry of supported vaults.
var schemes = map[string]scheme{
	"keychain": keychainScheme,
	"op":       onePasswordScheme,
	"ssm":      ssmScheme,
	"wincred":  wincredScheme,
}

// Schemes returns the supported schemes in alphabetical order.
func Schemes() []string {
	names := make([]string, 0, len(schemes))
	for name := range schemes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Parse validates the source ("<scheme>:<reference>") without accessing the vault.
func Parse(value string) (string, string, error) {
	name, ref, ok := source.Split(value, Schemes()...)
	if !ok {
		supported := strings.Join(Schemes(), ", ")
		if i := strings.Index(value, ":"); i > 0 {
			return "", "", fmt.Errorf("unknown credential scheme %q (supported: %v)", value[:i], supported)
		}
		return "", "", fmt.Errorf("invalid credential %q: expected <scheme>:<reference> (supported schemes: %v)", value, supported)
	}
	if err := schemes[name].validate(ref); err != nil {
		return "", "", err
	}
	return name, ref, nil
}

// IsExperimental reports whether the scheme of the source ("<scheme>:<reference>") is experimental.
func IsExperimental(value string) bool {
	name, _, ok := source.Split(value, Schemes()...)
	return ok && schemes[name].experimental
}

// New creates the provider for the source.
func New(value string, deps Deps) (Provider, error) {
	name, ref, err := Parse(value)
	if err != nil {
		return nil, err
	}
	return schemes[name].new(ref, deps), nil
}
