//go:build darwin

package credential

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

var keychainScheme = scheme{
	experimental: true,
	validate: func(ref string) error {
		if ref == "" {
			return errors.New("keychain: service name is empty")
		}
		return nil
	},
	new: func(ref string, deps Deps) Provider {
		return &keychainProvider{service: ref}
	},
}

// runSecurity runs the macOS security command (no shell). It is replaced in tests.
// A non-zero exit status is reported by exitCode (err is nil in that case).
var runSecurity = func(ctx context.Context, args ...string) (stdout, stderr []byte, exitCode int, err error) {
	cmd := exec.CommandContext(ctx, "security", args...)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err = cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out.Bytes(), errOut.Bytes(), exitErr.ExitCode(), nil
	}
	return out.Bytes(), errOut.Bytes(), 0, err
}

type keychainProvider struct {
	service string
}

func (p *keychainProvider) Get(ctx context.Context) (*Credential, error) {
	// the password is read from stdout only (it is never put on a command line)
	stdout, stderr, code, err := runSecurity(ctx, "find-generic-password", "-s", p.service, "-w")
	if err := p.checkResult("read the password of", stderr, code, err); err != nil {
		return nil, err
	}
	password := trimOneNewline(string(stdout))
	if password == "" {
		return nil, fmt.Errorf("keychain: item with service %q has an empty password", p.service)
	}

	stdout, stderr, code, err = runSecurity(ctx, "find-generic-password", "-s", p.service)
	if err := p.checkResult("read the account of", stderr, code, err); err != nil {
		return nil, err
	}
	account, err := parseKeychainAccount(string(stdout))
	if err != nil {
		return nil, fmt.Errorf("keychain: failed to get the account of item with service %q: %w", p.service, err)
	}
	return &Credential{UserName: account, Password: password}, nil
}

func (p *keychainProvider) checkResult(action string, stderr []byte, code int, err error) error {
	if err != nil {
		return fmt.Errorf("keychain: failed to run the security command: %w", err)
	}
	switch code {
	case 0:
		return nil
	case keychainNotFoundExitCode:
		return fmt.Errorf("keychain: item with service %q not found in the keychain", p.service)
	}
	return fmt.Errorf("keychain: failed to %v item with service %q: security exited with status %d: %v",
		action, p.service, code, strings.TrimSpace(string(stderr)))
}
