//go:build darwin

package connector

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func (f *DefaultConnector) IsInstalled() (bool, error) {
	_, err := os.Stat("/Applications/Parallels Client.app")
	if err != nil {
		return false, fmt.Errorf("%v is not installed", "Parallels Client")
	}
	return true, nil
}

func (f *DefaultConnector) PreConnect() error {
	// do nothing
	return nil
}

func (f *DefaultConnector) Connect() error {
	// start Parallels Client
	var rasUrl = fmt.Sprintf("tuxclient:///?Command=LaunchApp&ConnType=2&Server=%v&Backup=&Port=%v&LoginEx=%v&Password=%v", f.HostName, f.Port, f.UserName, f.PlainPassword)
	// The URL contains the plain password, so never pass it as a process argument
	// (visible via ps). osascript reads the script from stdin and opens the URL
	// through LaunchServices, which delivers it to the app as an Apple Event.
	cmd := exec.Command("/usr/bin/osascript", "-")
	cmd.Stdin = strings.NewReader("open location " + appleScriptString(rasUrl))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("failed to launch Parallels Client: %v %v", err, strings.TrimSpace(string(out)))
	}
	if f.WaitFor {
		// Keep ec2rdp (and the tunnel) running until Parallels Client exits.
		cmd := exec.Command("open", "--wait-apps", "/Applications/Parallels Client.app")
		cmd.Run()
	}
	return nil
}

// appleScriptString quotes s as an AppleScript string literal.
func appleScriptString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}

func (f *DefaultConnector) PostConnect() error {
	// do nothing
	return nil
}

func (f *DefaultConnector) ClientName() string {
	return "Parallels Client"
}

func (f *DefaultConnector) CredentialTarget() string {
	return ""
}
