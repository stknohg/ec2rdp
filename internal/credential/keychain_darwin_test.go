//go:build darwin

package credential

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeResult struct {
	stdout, stderr string
	code           int
	err            error
}

func withFakeSecurity(t *testing.T, results []fakeResult) *[][]string {
	t.Helper()
	orig := runSecurity
	t.Cleanup(func() { runSecurity = orig })
	var calls [][]string
	runSecurity = func(ctx context.Context, args ...string) ([]byte, []byte, int, error) {
		calls = append(calls, args)
		r := results[len(calls)-1]
		return []byte(r.stdout), []byte(r.stderr), r.code, r.err
	}
	return &calls
}

func Test_keychainProvider_Get(t *testing.T) {
	calls := withFakeSecurity(t, []fakeResult{
		{stdout: " p@ss word \n"},
		{stdout: "attributes:\n    \"acct\"<blob>=\"Admin\"\n"},
	})
	cred, err := (&keychainProvider{service: "my-ec2"}).Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cred.UserName != "Admin" || cred.Password != " p@ss word " {
		t.Errorf("cred = %+v", cred)
	}
	want := [][]string{
		{"find-generic-password", "-s", "my-ec2", "-w"},
		{"find-generic-password", "-s", "my-ec2"},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls = %v", *calls)
	}
}

func Test_keychainProvider_Get_nullAccount(t *testing.T) {
	withFakeSecurity(t, []fakeResult{{stdout: "pw\n"}, {stdout: "    \"acct\"<blob>=<NULL>\n"}})
	cred, err := (&keychainProvider{service: "s"}).Get(context.Background())
	if err != nil || cred.UserName != "" || cred.Password != "pw" {
		t.Errorf("cred = %+v, err = %v", cred, err)
	}
}

func Test_keychainProvider_Get_errors(t *testing.T) {
	cases := []struct {
		Name    string
		Results []fakeResult
		Want    string
	}{
		{"not found", []fakeResult{{code: 44, stderr: "security: SecKeychainSearchCopyNext: The specified item could not be found in the keychain.\n"}},
			`keychain: item with service "svc" not found in the keychain`},
		{"other failure", []fakeResult{{code: 51, stderr: " denied \n"}}, "status 51: denied"},
		{"run failure", []fakeResult{{err: errors.New("not found in PATH")}}, "failed to run the security command"},
		{"empty password", []fakeResult{{stdout: "\n"}}, "empty password"},
		{"no acct", []fakeResult{{stdout: "pw\n"}, {stdout: "attributes:\n"}}, "acct"},
	}
	for _, c := range cases {
		withFakeSecurity(t, c.Results)
		_, err := (&keychainProvider{service: "svc"}).Get(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.Want) {
			t.Errorf("%v: err = %v, want containing %q", c.Name, err, c.Want)
		}
	}
}

func Test_keychainScheme_validate(t *testing.T) {
	if err := keychainScheme.validate(""); err == nil {
		t.Error("empty service must be rejected")
	}
	if err := keychainScheme.validate("svc"); err != nil {
		t.Error(err)
	}
}
