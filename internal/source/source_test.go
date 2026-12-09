package source

import "testing"

func Test_Split(t *testing.T) {
	cases := []struct {
		Value   string
		Schemes []string
		Scheme  string
		Ref     string
		OK      bool
	}{
		{"ssm:/a/b", []string{"ssm"}, "ssm", "/a/b", true},
		{"ssm:", []string{"ssm"}, "ssm", "", true},
		{"wincred:my:target", []string{"ssm", "wincred"}, "wincred", "my:target", true},
		{"wincred:x", []string{"ssm"}, "", "", false},
		{"C:\\dir\\a.pem", []string{"ssm"}, "", "", false},
		{"SSM:/a", []string{"ssm"}, "", "", false},
		{"ssm", []string{"ssm"}, "", "", false},
		{"", []string{"ssm"}, "", "", false},
		{"ssm:/a", nil, "", "", false},
	}
	for _, c := range cases {
		scheme, ref, ok := Split(c.Value, c.Schemes...)
		if scheme != c.Scheme || ref != c.Ref || ok != c.OK {
			t.Errorf("Split(%q, %v) = (%q, %q, %v), want (%q, %q, %v)", c.Value, c.Schemes, scheme, ref, ok, c.Scheme, c.Ref, c.OK)
		}
	}
}
