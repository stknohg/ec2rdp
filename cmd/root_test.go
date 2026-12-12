package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func Test_validatePemFile(t *testing.T) {
	var tempDir = t.TempDir()
	// Raise error when argument is ""
	err := validatePemFile("")
	if err == nil {
		t.Error("Argument must be specified")
	}
	// Raise error when .pem file not exists
	err = validatePemFile(filepath.Join(tempDir, "non-existent-test.pem"))
	if err == nil {
		t.Error(".pem file must be exist")
	}
	// Success when .pem file exists
	fileName := filepath.Join(tempDir, "exists-test.pem")
	f, _ := os.Create(fileName)
	t.Logf("%v created...", fileName)
	defer f.Close()
	err = validatePemFile(fileName)
	if err != nil {
		t.Error(".pem file exists")
	}
	// Success when SSM parameter name is specified
	err = validatePemFile("ssm:/ec2/keypair/key-0123456789abcdef0")
	if err != nil {
		t.Error("SSM parameter name is valid")
	}
	// Raise error when SSM parameter name is empty
	err = validatePemFile("ssm:")
	if err == nil {
		t.Error("SSM parameter name must be specified")
	}
	// 1Password secret reference
	for _, ref := range []string{"op://v/i/f", "op://v/i/private key", "op://v/i/s/f"} {
		if err := validatePemFile(ref); err != nil {
			t.Errorf("validatePemFile(%q) must succeed: %v", ref, err)
		}
	}
	for _, ref := range []string{"op://", "op://v/i", "op:///v/i/f", "op://v//f"} {
		if err := validatePemFile(ref); err == nil {
			t.Errorf("validatePemFile(%q) must fail", ref)
		}
	}
}

func Test_parseOnePasswordReference(t *testing.T) {
	if ref, ok := parseOnePasswordReference("op://v/i/private key"); !ok || ref != "op://v/i/private key" {
		t.Errorf("got (%q, %v)", ref, ok)
	}
	// no scheme is required for a local file, so "op:" without "//" is a file path
	if _, ok := parseOnePasswordReference("op:v/i/f"); ok {
		t.Error(`"op:v/i/f" must not be an op reference`)
	}
	if _, ok := parseOnePasswordReference(`C:\dir\op.pem`); ok {
		t.Error("a file path must not be an op reference")
	}
}

func Test_parseSSMParameterName(t *testing.T) {
	cases := []struct {
		Value string
		Name  string
		IsSSM bool
	}{
		{"ssm:/ec2/keypair/key-0123456789abcdef0", "/ec2/keypair/key-0123456789abcdef0", true},
		{"ssm:my-key", "my-key", true},
		{"ssm:", "", true},
		{"C:\\project\\example.pem", "", false},
		{"./example.pem", "", false},
		{"SSM:/key", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		name, ok := parseSSMParameterName(c.Value)
		if name != c.Name || ok != c.IsSSM {
			t.Errorf("parseSSMParameterName(%q) = (%q, %v), want (%q, %v)", c.Value, name, ok, c.Name, c.IsSSM)
		}
	}
}

func Test_validatePort(t *testing.T) {
	// Valid port is 1 to 65535
	cases := []struct {
		Port  int
		Valid bool
	}{
		{0, false},
		{1, true},
		{3389, true},
		{65535, true},
		{65536, false},
	}
	for _, c := range cases {
		var err = validatePort(c.Port)
		if c.Valid {
			if err != nil {
				t.Errorf("Port %v is valid", c.Port)
			}
		} else {
			if err == nil {
				t.Errorf("Port %v is invalid", c.Port)
			}
		}
	}
}

func Test_resolveUserName(t *testing.T) {
	cases := []struct {
		Changed   bool
		FlagUser  string
		VaultUser string
		Want      string
	}{
		{false, "Administrator", "", "Administrator"},
		{false, "Administrator", "VaultUser", "VaultUser"},
		{true, "MyAdmin", "VaultUser", "MyAdmin"},
		{true, "MyAdmin", "", "MyAdmin"},
		{true, "Administrator", "VaultUser", "Administrator"},
	}
	for _, c := range cases {
		if got := resolveUserName(c.Changed, c.FlagUser, c.VaultUser); got != c.Want {
			t.Errorf("resolveUserName(%v, %q, %q) = %q, want %q", c.Changed, c.FlagUser, c.VaultUser, got, c.Want)
		}
	}
}

func Test_validateAuthOptions(t *testing.T) {
	pem := filepath.Join(t.TempDir(), "k.pem")
	os.WriteFile(pem, []byte("x"), 0600)
	cases := []struct {
		Name     string
		Pem      string
		Password bool
		Cred     string
		ErrPart  string
	}{
		{"none", "", false, "", "flag is required"},
		{"pemfile", pem, false, "", ""},
		{"password", "", true, "", ""},
		{"ssm credential", "", false, "ssm:/ec2rdp/admin", ""},
		{"unknown scheme", "", false, "foo:bar", "unknown credential scheme"},
		{"no scheme", "", false, "foo", "<scheme>:<reference>"},
		{"empty reference", "", false, "ssm:", "empty"},
		{"pemfile and credential", pem, false, "ssm:/a", "mutually exclusive"},
		{"password and credential", "", true, "ssm:/a", "mutually exclusive"},
		{"pemfile and password", pem, true, "", "mutually exclusive"},
	}
	for _, c := range cases {
		err := validateAuthOptions(c.Pem, c.Password, c.Cred)
		if c.ErrPart == "" && err != nil {
			t.Errorf("%v: unexpected error: %v", c.Name, err)
		} else if c.ErrPart != "" && (err == nil || !strings.Contains(err.Error(), c.ErrPart)) {
			t.Errorf("%v: error = %v, want containing %q", c.Name, err, c.ErrPart)
		}
	}
	// wincred depends on the OS
	err := validateAuthOptions("", false, "wincred:my-target")
	if runtime.GOOS == "windows" && err != nil {
		t.Errorf("wincred is valid on Windows: %v", err)
	}
	if runtime.GOOS != "windows" && err == nil {
		t.Error("wincred must be rejected on non-Windows")
	}
	// keychain depends on the OS
	err = validateAuthOptions("", false, "keychain:my-service")
	if runtime.GOOS == "darwin" && err != nil {
		t.Errorf("keychain is valid on macOS: %v", err)
	}
	if runtime.GOOS != "darwin" && (err == nil || !strings.Contains(err.Error(), "only supported on macOS")) {
		t.Errorf("keychain must be rejected on non-macOS with the macOS-only error: %v", err)
	}
	if runtime.GOOS == "windows" {
		if err := validateAuthOptions("", false, "wincred:TERMSRV/host"); err == nil {
			t.Error("wincred:TERMSRV/ must be rejected")
		}
	}
}
