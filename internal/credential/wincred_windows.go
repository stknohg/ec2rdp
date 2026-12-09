//go:build windows

package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/danieljoos/wincred"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

var wincredScheme = scheme{
	validate: func(ref string) error {
		if ref == "" {
			return errors.New("wincred: target name is empty")
		}
		// ec2rdp itself overwrites and deletes TERMSRV/<host> credentials while connecting.
		if len(ref) >= len("TERMSRV/") && strings.EqualFold(ref[:len("TERMSRV/")], "TERMSRV/") {
			return errors.New("wincred: targets starting with TERMSRV/ cannot be used (ec2rdp overwrites and deletes them)")
		}
		return nil
	},
	new: func(ref string, deps Deps) Provider {
		return &wincredProvider{target: ref}
	},
}

type wincredProvider struct {
	target string
}

func (p *wincredProvider) Get(ctx context.Context) (*Credential, error) {
	cred, err := wincred.GetGenericCredential(p.target)
	if err != nil {
		if errors.Is(err, wincred.ErrElementNotFound) {
			return nil, fmt.Errorf("wincred: credential %q not found in Windows Credential Manager", p.target)
		}
		return nil, fmt.Errorf("wincred: failed to read credential %q: %w", p.target, err)
	}
	password, err := decodeUTF16LE(cred.CredentialBlob)
	if err != nil {
		return nil, fmt.Errorf("wincred: failed to decode the password of credential %q: %w", p.target, err)
	}
	if password == "" {
		return nil, fmt.Errorf("wincred: credential %q has an empty password", p.target)
	}
	return &Credential{UserName: cred.UserName, Password: password}, nil
}

// decodeUTF16LE decodes a credential blob (the same encoding the connector uses to write it).
func decodeUTF16LE(blob []byte) (string, error) {
	decoder := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder()
	b, _, err := transform.Bytes(decoder, blob)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
