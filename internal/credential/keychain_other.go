//go:build !darwin

package credential

import (
	"context"
	"errors"
)

var errKeychainUnsupported = errors.New("keychain: is only supported on macOS")

var keychainScheme = scheme{
	experimental: true,
	validate:     func(ref string) error { return errKeychainUnsupported },
	new: func(ref string, deps Deps) Provider {
		return keychainUnsupportedProvider{}
	},
}

type keychainUnsupportedProvider struct{}

func (keychainUnsupportedProvider) Get(ctx context.Context) (*Credential, error) {
	return nil, errKeychainUnsupported
}
