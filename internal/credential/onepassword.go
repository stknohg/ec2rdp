package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/stknohg/ec2rdp/internal/onepassword"
)

var errOnePasswordRef = errors.New("op: 1Password item reference must be op://<vault>/<item>")

var onePasswordScheme = scheme{
	validate: func(ref string) error {
		_, _, err := splitOnePasswordItem(ref)
		return err
	},
	new: func(ref string, deps Deps) Provider {
		vault, item, _ := splitOnePasswordItem(ref)
		return &onePasswordProvider{vault: vault, item: item, read: onepassword.Read, verbose: deps.verbose}
	},
}

// splitOnePasswordItem splits "//<vault>/<item>" into the vault and the item.
func splitOnePasswordItem(ref string) (vault, item string, err error) {
	rest, ok := strings.CutPrefix(ref, "//")
	if !ok {
		return "", "", errOnePasswordRef
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", errOnePasswordRef
	}
	return parts[0], parts[1], nil
}

type onePasswordProvider struct {
	vault string
	item  string
	read  func(ctx context.Context, ref string) ([]byte, error)
	// verbose prints why the username is not used (only with --verbose).
	verbose func(format string, args ...any)
}

func (p *onePasswordProvider) Get(ctx context.Context) (*Credential, error) {
	base := fmt.Sprintf("op://%v/%v/", p.vault, p.item)
	// The errors of onepassword.Read include the reference but never the value.
	password, err := p.read(ctx, base+"password")
	if err != nil {
		return nil, fmt.Errorf("op: %w", err)
	}
	// username is optional: the caller falls back to --user/Administrator.
	userName := ""
	if v, err := p.read(ctx, base+"username"); err != nil {
		p.verbose("op: username is not used (falls back to --user/Administrator): %v", err)
	} else if len(v) == 0 {
		p.verbose("op: username of op://%v/%v is empty (falls back to --user/Administrator)", p.vault, p.item)
	} else {
		userName = string(v)
	}
	return &Credential{UserName: userName, Password: string(password)}, nil
}
