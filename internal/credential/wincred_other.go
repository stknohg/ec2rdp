//go:build !windows

package credential

import (
	"context"
	"errors"
)

var errWincredUnsupported = errors.New("wincred: is only supported on Windows")

var wincredScheme = scheme{
	validate: func(ref string) error { return errWincredUnsupported },
	new: func(ref string, deps Deps) Provider {
		return unsupportedProvider{}
	},
}

type unsupportedProvider struct{}

func (unsupportedProvider) Get(ctx context.Context) (*Credential, error) {
	return nil, errWincredUnsupported
}
