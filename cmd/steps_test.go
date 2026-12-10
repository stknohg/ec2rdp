package cmd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/stknohg/ec2rdp/internal/ui"
)

type fakeCreds struct {
	creds aws.Credentials
	err   error
}

func (f fakeCreds) Retrieve(context.Context) (aws.Credentials, error) { return f.creds, f.err }

func TestStepAWSCredentials(t *testing.T) {
	var buf bytes.Buffer
	defer ui.SetOutput(&buf)()
	ui.SetVerbose(true)
	cfg := aws.Config{Credentials: fakeCreds{creds: aws.Credentials{
		AccessKeyID: "AKIASECRET", SecretAccessKey: "secretvalue", Source: "fake", CanExpire: true, Expires: time.Now().Add(time.Hour),
	}}}
	if err := stepAWSCredentials(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "AWS credentials loaded") || !strings.Contains(out, "credential source: fake") || !strings.Contains(out, "expire at") {
		t.Errorf("unexpected output %q", out)
	}
	if strings.Contains(out, "AKIASECRET") || strings.Contains(out, "secretvalue") {
		t.Errorf("secrets leaked: %q", out)
	}
}

func TestStepAWSCredentialsError(t *testing.T) {
	var buf bytes.Buffer
	defer ui.SetOutput(&buf)()
	cfg := aws.Config{Credentials: fakeCreds{err: errors.New("boom")}}
	err := stepAWSCredentials(context.Background(), cfg)
	if err == nil || !ui.IsReported(err) {
		t.Fatalf("want reported error, got %v", err)
	}
	if !strings.Contains(buf.String(), "boom") {
		t.Errorf("output %q", buf.String())
	}
}

func TestStepAWSCredentialsNil(t *testing.T) {
	var buf bytes.Buffer
	defer ui.SetOutput(&buf)()
	err := stepAWSCredentials(context.Background(), aws.Config{})
	if err == nil || !ui.IsReported(err) {
		t.Fatalf("want reported error, got %v", err)
	}
}

func TestNewMFATokenProvider(t *testing.T) {
	var label string
	p := newMFATokenProvider(func(l string) string { label = l; return " 123456 " })
	code, err := p()
	if err != nil || code != "123456" || label != "MFA token code:" {
		t.Errorf("got %q %v %q", code, err, label)
	}
	p = newMFATokenProvider(func(string) string { return "  " })
	if _, err := p(); err == nil {
		t.Error("empty input must be rejected")
	}
}
