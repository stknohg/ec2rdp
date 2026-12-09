package credential

import (
	"fmt"
	"testing"
)

const keychainSample = `keychain: "/Users/me/Library/Keychains/login.keychain-db"
version: 512
class: "genp"
attributes:
    0x00000007 <blob>="my-ec2"
    "acct"<blob>=%s
    "cdat"<timedate>=0x32303234 "20240101000000Z\000"
    "svce"<blob>="my-ec2"
`

func Test_parseKeychainAccount(t *testing.T) {
	cases := []struct {
		Name    string
		Acct    string
		Want    string
		WantErr bool
	}{
		{"plain", `"Administrator"`, "Administrator", false},
		{"null", `<NULL>`, "", false},
		{"empty quoted", `""`, "", false},
		{"hex", `0x41646D696E  "Admin"`, "Admin", false},
		{"hex non-ascii", `0xE7AEA1E79086E88085  "\347\256\241\347\220\206\350\200\205"`, "管理者", false},
		{"hex only", `0x41646D696E`, "Admin", false},
		{"bad hex", `0xZZ  "x"`, "", true},
		{"unknown format", `Admin`, "", true},
	}
	for _, c := range cases {
		got, err := parseKeychainAccount(fmt.Sprintf(keychainSample, c.Acct))
		if c.WantErr != (err != nil) || got != c.Want {
			t.Errorf("%v: got %q, err %v (want %q, err %v)", c.Name, got, err, c.Want, c.WantErr)
		}
	}
}

func Test_parseKeychainAccount_notFound(t *testing.T) {
	if _, err := parseKeychainAccount("attributes:\n    \"svce\"<blob>=\"x\"\n"); err == nil {
		t.Error("expected an error when acct is missing")
	}
	if _, err := parseKeychainAccount(""); err == nil {
		t.Error("expected an error for empty output")
	}
}

func Test_parseKeychainAccount_CRLF(t *testing.T) {
	got, err := parseKeychainAccount("    \"acct\"<blob>=\"bob\"\r\n")
	if err != nil || got != "bob" {
		t.Errorf("got %q, %v", got, err)
	}
}

func Test_trimOneNewline(t *testing.T) {
	cases := map[string]string{
		"pass\n":   "pass",
		"pass\n\n": "pass\n",
		" pass \n": " pass ",
		"pass":     "pass",
		"pass\r\n": "pass\r",
		"":         "",
		"\n":       "",
	}
	for in, want := range cases {
		if got := trimOneNewline(in); got != want {
			t.Errorf("trimOneNewline(%q) = %q, want %q", in, got, want)
		}
	}
}
