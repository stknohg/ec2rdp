package ui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func newTest(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	restore := SetOutput(&buf)
	t.Cleanup(restore)
	return &buf
}

func TestStepDone(t *testing.T) {
	buf := newTest(t)
	s := NewStep("Remote Desktop client found")
	s.Done("mstsc.exe")
	want := "  ✓ Remote Desktop client found       mstsc.exe\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestStepDoneWithoutDetail(t *testing.T) {
	buf := newTest(t)
	NewStep("Instance is running").Done("")
	if want := "  ✓ Instance is running\n"; buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestProgressTitles(t *testing.T) {
	buf := newTest(t)
	Progress("Starting port forwarding…", "Port forwarding ready").Done("localhost:33389 → 3389")
	want := "  ✓ Port forwarding ready             localhost:33389 → 3389\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
	buf.Reset()
	err := Progress("Starting port forwarding…", "Port forwarding ready").Fail(errors.New("boom"))
	want = "  ✗ Starting port forwarding\n    boom\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
	if !IsReported(err) {
		t.Error("error must be marked as reported")
	}
}

func TestStepFail(t *testing.T) {
	buf := newTest(t)
	orig := errors.New("instance i-0123 is not online\nsecond line")
	err := NewStep("SSM agent is online").Fail(orig)
	want := "  ✗ SSM agent is online\n    instance i-0123 is not online\n    second line\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
	if !IsReported(err) || !errors.Is(err, orig) {
		t.Error("returned error must be reported and unwrap to the original")
	}
	if IsReported(orig) {
		t.Error("original error must not be reported")
	}
	if !IsReported(fmt.Errorf("wrapped: %w", err)) {
		t.Error("wrapped reported error must be reported")
	}
}

func TestLongTitleKeepsGap(t *testing.T) {
	buf := newTest(t)
	title := strings.Repeat("x", 40)
	NewStep(title).Done("d")
	if want := "  ✓ " + title + "  d\n"; buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestInfoWarnHeaderError(t *testing.T) {
	buf := newTest(t)
	Header("ec2rdp %v → %v", "ssm", "i-1")
	Info("Connected.")
	Warn("careful")
	Error(errors.New("bad"))
	want := "ec2rdp ssm → i-1\n\n  → Connected.\n  ! careful\nError: bad\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestVerbose(t *testing.T) {
	buf := newTest(t)
	SetVerbose(false)
	Verbose("pid=%d", 1234)
	if buf.Len() != 0 {
		t.Errorf("verbose output must be empty, got %q", buf.String())
	}
	SetVerbose(true)
	defer SetVerbose(false)
	Verbose("pid=%d", 1234)
	if want := "    · pid=1234\n"; buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestASCIIFallback(t *testing.T) {
	var buf bytes.Buffer
	p := newPrinter(&buf, options{})
	p.writeLine(p.stepLine(p.paint(ansiGreen, p.g.ok), "Port forwarding ready", "localhost:1 → 3389"))
	p.writeLine(p.stepLine(p.paint(ansiRed, p.g.ng), "Starting…", ""))
	want := "  [OK] Port forwarding ready             localhost:1 -> 3389\n  [NG] Starting...\n"
	if buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
}

func TestColor(t *testing.T) {
	var buf bytes.Buffer
	p := newPrinter(&buf, options{tty: true, ansi: true, color: true, unicode: true})
	if got := p.paint(ansiGreen, "x"); got != "\x1b[32mx\x1b[0m" {
		t.Errorf("unexpected colored text %q", got)
	}
	q := newPrinter(&buf, options{tty: true, ansi: true, color: false, unicode: true})
	if got := q.paint(ansiGreen, "x"); got != "x" {
		t.Errorf("color must be disabled, got %q", got)
	}
}

func TestNoColor(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	if noColor(env(map[string]string{})) {
		t.Error("NO_COLOR unset must not disable color")
	}
	if noColor(env(map[string]string{"NO_COLOR": ""})) {
		t.Error("empty NO_COLOR must be ignored")
	}
	if !noColor(env(map[string]string{"NO_COLOR": "1"})) {
		t.Error("NO_COLOR=1 must disable color")
	}
}

func TestPromptVisible(t *testing.T) {
	buf := newTest(t)
	got := promptVisible(std, strings.NewReader(" 123456\r\n"), "MFA token code:")
	if got != "123456" {
		t.Errorf("got %q", got)
	}
	if want := "  ? MFA token code: "; buf.String() != want {
		t.Errorf("got %q, want %q", buf.String(), want)
	}
	if promptVisible(std, strings.NewReader(""), "x") != "" {
		t.Error("EOF must return empty")
	}
}
