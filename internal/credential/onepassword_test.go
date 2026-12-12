package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const opRefMsg = "op: 1Password item reference must be op://<vault>/<item>"

func Test_onePasswordScheme_validate(t *testing.T) {
	for _, ref := range []string{"//v/i", "//My Vault/My Item"} {
		if err := onePasswordScheme.validate(ref); err != nil {
			t.Errorf("validate(%q) = %v", ref, err)
		}
	}
	for _, ref := range []string{"", "//", "//v", "//v/", "///i", "//v/i/password", "/v/i", "v/i"} {
		err := onePasswordScheme.validate(ref)
		if err == nil || err.Error() != opRefMsg {
			t.Errorf("validate(%q) = %v, want %q", ref, err, opRefMsg)
		}
	}
}

func Test_Parse_op(t *testing.T) {
	name, ref, err := Parse("op://v/i")
	if err != nil || name != "op" || ref != "//v/i" {
		t.Errorf("Parse = (%q, %q, %v)", name, ref, err)
	}
	if _, err := New("op://v/i", Deps{}); err != nil {
		t.Errorf("New: %v", err)
	}
	if _, err := New("op://v/i/password", Deps{}); err == nil {
		t.Error("field-level reference must be rejected")
	}
	if IsExperimental("op://v/i") {
		t.Error("op must not be experimental")
	}
}

func newTestOnePasswordProvider(t *testing.T, read func(ctx context.Context, ref string) ([]byte, error)) *onePasswordProvider {
	t.Helper()
	p, err := New("op://My Vault/My Item", Deps{})
	if err != nil {
		t.Fatal(err)
	}
	op := p.(*onePasswordProvider)
	op.read = read
	return op
}

func Test_onePasswordProvider_Get(t *testing.T) {
	var refs []string
	p := newTestOnePasswordProvider(t, func(ctx context.Context, ref string) ([]byte, error) {
		refs = append(refs, ref)
		if strings.HasSuffix(ref, "/password") {
			return []byte("s3cret"), nil
		}
		return []byte("admin"), nil
	})
	cred, err := p.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cred.UserName != "admin" || cred.Password != "s3cret" {
		t.Errorf("unexpected credential: %+v", cred)
	}
	want := "op://My Vault/My Item/password,op://My Vault/My Item/username"
	if got := strings.Join(refs, ","); got != want {
		t.Errorf("refs = %v, want %v", got, want)
	}
}

func Test_onePasswordProvider_Get_noUsername(t *testing.T) {
	for _, empty := range []bool{false, true} {
		p := newTestOnePasswordProvider(t, func(ctx context.Context, ref string) ([]byte, error) {
			if strings.HasSuffix(ref, "/password") {
				return []byte("s3cret"), nil
			}
			if empty {
				return nil, nil
			}
			return nil, errors.New("no such field")
		})
		var messages []string
		p.verbose = func(format string, args ...any) {
			messages = append(messages, fmt.Sprintf(format, args...))
		}
		cred, err := p.Get(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if cred.UserName != "" || cred.Password != "s3cret" {
			t.Errorf("unexpected credential: %+v", cred)
		}
		// the reason is shown with --verbose, without the password
		want := "no such field"
		if empty {
			want = "op://My Vault/My Item is empty"
		}
		if len(messages) != 1 || !strings.Contains(messages[0], want) || strings.Contains(messages[0], "s3cret") {
			t.Errorf("verbose messages = %q, want one containing %q", messages, want)
		}
	}
}

func Test_onePasswordProvider_Get_nilVerbose(t *testing.T) {
	// Deps without Verbose must not panic when the username is missing
	p := newTestOnePasswordProvider(t, func(ctx context.Context, ref string) ([]byte, error) {
		if strings.HasSuffix(ref, "/password") {
			return []byte("s3cret"), nil
		}
		return nil, errors.New("no such field")
	})
	if _, err := p.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func Test_onePasswordProvider_Get_passwordError(t *testing.T) {
	calls := 0
	p := newTestOnePasswordProvider(t, func(ctx context.Context, ref string) ([]byte, error) {
		calls++
		return nil, errors.New("1Password CLI failed to read " + ref + ": item not found")
	})
	cred, err := p.Get(context.Background())
	if err == nil || cred != nil {
		t.Fatalf("expected an error, got (%v, %v)", cred, err)
	}
	if !strings.HasPrefix(err.Error(), "op: ") || !strings.Contains(err.Error(), "op://My Vault/My Item/password") {
		t.Errorf("unexpected error: %v", err)
	}
	if calls != 1 {
		t.Errorf("username must not be read after a password error (calls = %d)", calls)
	}
}
