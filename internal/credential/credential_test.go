package credential

import (
	"runtime"
	"strings"
	"testing"
)

func Test_Schemes(t *testing.T) {
	got := strings.Join(Schemes(), ",")
	if got != "keychain,op,ssm,wincred" {
		t.Errorf("Schemes() = %v", got)
	}
}

func Test_Parse(t *testing.T) {
	cases := []struct {
		Source  string
		Scheme  string
		Ref     string
		ErrPart string // "" means success
	}{
		{"ssm:/ec2rdp/admin", "ssm", "/ec2rdp/admin", ""},
		{"ssm:my-param", "ssm", "my-param", ""},
		{"ssm:", "", "", "empty"},
		{"foo:bar", "", "", `unknown credential scheme "foo" (supported: keychain, op, ssm, wincred)`},
		{"SSM:/a", "", "", "unknown credential scheme"},
		{"nocolon", "", "", "expected <scheme>:<reference>"},
		{"", "", "", "expected <scheme>:<reference>"},
		{":x", "", "", "expected <scheme>:<reference>"},
	}
	for _, c := range cases {
		scheme, ref, err := Parse(c.Source)
		if c.ErrPart == "" {
			if err != nil || scheme != c.Scheme || ref != c.Ref {
				t.Errorf("Parse(%q) = (%q, %q, %v)", c.Source, scheme, ref, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.ErrPart) {
			t.Errorf("Parse(%q) error = %v, want containing %q", c.Source, err, c.ErrPart)
		}
	}
}

func Test_Parse_wincred(t *testing.T) {
	_, _, err := Parse("wincred:my-target")
	if runtime.GOOS != "windows" {
		if err == nil || err.Error() != "wincred: is only supported on Windows" {
			t.Errorf("wincred must be rejected on non-Windows: %v", err)
		}
		if _, err := New("wincred:my-target", Deps{}); err == nil {
			t.Error("New must fail on non-Windows")
		}
		return
	}
	if err != nil {
		t.Errorf("wincred:my-target is valid: %v", err)
	}
	for _, s := range []string{"wincred:", "wincred:TERMSRV/host", "wincred:termsrv/host", "wincred:TermSrv/x"} {
		if _, _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) must fail", s)
		}
	}
	// only the TERMSRV/ prefix is rejected
	if _, _, err := Parse("wincred:TERMSRVX"); err != nil {
		t.Errorf("TERMSRVX is valid: %v", err)
	}
}

func Test_New(t *testing.T) {
	p, err := New("ssm:/a", Deps{})
	if err != nil || p == nil {
		t.Errorf("New(ssm:/a) = (%v, %v)", p, err)
	}
	if _, err := New("foo:bar", Deps{}); err == nil {
		t.Error("unknown scheme must fail")
	}
}
