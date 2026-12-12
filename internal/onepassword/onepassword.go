// Package onepassword reads secrets through the 1Password CLI (op).
package onepassword

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// lookPath finds the op executable. It is replaced in tests.
var lookPath = exec.LookPath

// runOp runs the op command (no shell). It is replaced in tests.
// Stdin is not connected: op shows its own unlock prompt through the 1Password desktop app.
var runOp = func(ctx context.Context, path string, args ...string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, path, args...)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err = cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}

// Read reads the value of a 1Password secret reference (op://<vault>/<item>/<field>) with "op read".
// The value is received from the stdout of op only (it is never put on a command line).
func Read(ctx context.Context, ref string) ([]byte, error) {
	path, err := lookPath("op")
	if err != nil {
		return nil, errors.New("1Password CLI (op) is not installed or not in PATH")
	}
	stdout, stderr, err := runOp(ctx, path, "read", "--no-newline", ref)
	if err != nil {
		detail := strings.TrimSpace(string(stderr))
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("1Password CLI failed to read %v: %v", ref, detail)
	}
	if len(stdout) == 0 {
		return nil, fmt.Errorf("1Password secret reference %v has no value", ref)
	}
	return stdout, nil
}
