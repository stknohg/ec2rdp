package credential

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// keychainNotFoundExitCode is the exit status of the security command when the item is not found.
const keychainNotFoundExitCode = 44

// trimOneNewline removes exactly one trailing "\n" (security -w appends it). The password is not trimmed otherwise.
func trimOneNewline(s string) string {
	return strings.TrimSuffix(s, "\n")
}

// parseKeychainAccount extracts the account ("acct") attribute from the output of
// "security find-generic-password" (without -w).
//
//	"acct"<blob>="Administrator"
//	"acct"<blob>=<NULL>
//	"acct"<blob>=0x41646D696E  "Admin..."
//
// It returns an empty string when the attribute is <NULL>.
func parseKeychainAccount(output string) (string, error) {
	const prefix = `"acct"<blob>=`
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		value := strings.TrimSpace(line[len(prefix):])
		switch {
		case value == "<NULL>":
			return "", nil
		case strings.HasPrefix(value, "0x"):
			// hex form (non-ASCII values): 0x<HEX>  "<lossy display>"
			h := value[2:]
			if i := strings.IndexAny(h, " \t"); i >= 0 {
				h = h[:i]
			}
			b, err := hex.DecodeString(h)
			if err != nil {
				return "", fmt.Errorf("invalid hex account value: %w", err)
			}
			return string(b), nil
		case len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`):
			return value[1 : len(value)-1], nil
		default:
			return "", fmt.Errorf("unexpected account value format: %q", value)
		}
	}
	return "", errors.New(`"acct" attribute not found in the security output`)
}
