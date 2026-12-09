package cmd

import (
	"os"
	"path/filepath"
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
