//go:build windows

package credential

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/danieljoos/wincred"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

func Test_decodeUTF16LE(t *testing.T) {
	want := "p@ss日本語😀"
	blob, _, err := transform.Bytes(unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewEncoder(), []byte(want))
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeUTF16LE(blob)
	if err != nil || got != want {
		t.Errorf("decodeUTF16LE = (%q, %v)", got, err)
	}
}

// Creates and deletes its own uniquely-named generic credential.
func Test_wincredProvider(t *testing.T) {
	target := fmt.Sprintf("ec2rdp-test-%d", time.Now().UnixNano())
	p, err := New("wincred:"+target, Deps{})
	if err != nil {
		t.Fatal(err)
	}

	// not found
	if _, err := p.Get(context.Background()); err == nil || !strings.Contains(err.Error(), target) {
		t.Errorf("not found error must name the target: %v", err)
	}

	blob, _, _ := transform.Bytes(unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewEncoder(), []byte("pässword"))
	cred := wincred.NewGenericCredential(target)
	cred.UserName = "test-user"
	cred.CredentialBlob = blob
	if err := cred.Write(); err != nil {
		t.Skipf("cannot write test credential: %v", err)
	}
	t.Cleanup(func() {
		if c, err := wincred.GetGenericCredential(target); err == nil {
			c.Delete()
		}
	})

	got, err := p.Get(context.Background())
	if err != nil || got.UserName != "test-user" || got.Password != "pässword" {
		t.Errorf("Get = (%+v, %v)", got, err)
	}
}
