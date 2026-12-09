// Package source splits "<scheme>:<reference>" style values (e.g. "ssm:/ec2/keypair/key-xxx").
package source

import "strings"

// Split splits value into scheme and reference when value starts with "<scheme>:" for one of the
// given schemes. Matching is case-sensitive. Any other value (e.g. a Windows path "C:\dir\file")
// is not treated as a source and ok is false.
func Split(value string, schemes ...string) (scheme string, ref string, ok bool) {
	for _, s := range schemes {
		if ref, found := strings.CutPrefix(value, s+":"); found {
			return s, ref, true
		}
	}
	return "", "", false
}
