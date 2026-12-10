//go:build windows

package connector

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/danieljoos/wincred"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

func (f *DefaultConnector) IsInstalled() (bool, error) {
	_, err := exec.LookPath("mstsc")
	if err != nil {
		return false, fmt.Errorf("%v is not found", "mstsc.exe")
	}
	return true, nil
}

func (f *DefaultConnector) PreConnect() error {
	//cmd := exec.Command("cmdkey", fmt.Sprintf("/generic:TERMSRV/%v", f.HostName), fmt.Sprintf("/user:%v", f.UserName), fmt.Sprintf("/pass:%v", f.PlainPassword))
	//cmd.Run()

	// get password blob
	encoder := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewEncoder()
	blob, _, err := transform.Bytes(encoder, []byte(f.PlainPassword))
	if err != nil {
		return err
	}
	// save credential
	cred := wincred.NewGenericCredential(fmt.Sprintf("TERMSRV/%v", f.HostName))
	cred.Persist = wincred.PersistEnterprise
	cred.UserName = f.UserName
	cred.CredentialBlob = blob
	return cred.Write()
}

const (
	// maximum time to wait for mstsc.exe to open its TCP connection.
	tcpWaitTimeout = 10 * time.Second
	// polling interval for the TCP connection check.
	tcpPollInterval = 100 * time.Millisecond
	// extra grace period after the connection is detected.
	credentialGracePeriod = 500 * time.Millisecond
)

func (f *DefaultConnector) Connect() error {
	// invoke mstsc
	cmd := exec.Command("mstsc", fmt.Sprintf("/v:%v:%v", f.HostName, f.Port), "/f")
	if f.WaitFor {
		// mstsc exit codes are not meaningful, only report failure to start.
		if err := cmd.Run(); err != nil {
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				return fmt.Errorf("failed to run mstsc.exe: %w", err)
			}
		}
		return nil
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start mstsc.exe: %w", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	// mstsc reads the TERMSRV/<host> credential before it opens its TCP connection,
	// so the credential must not be deleted (by PostConnect) before that.
	// An ESTABLISHED TCP connection owned by the mstsc process is the signal.
	// On timeout or early exit we just proceed (mstsc may prompt for credentials).
	if waitForEstablishedTCP(uint32(cmd.Process.Pid), exited, tcpWaitTimeout, tcpPollInterval) {
		time.Sleep(credentialGracePeriod)
	}
	return nil
}

func (f *DefaultConnector) PostConnect() error {
	//cmd := exec.Command("cmdkey", fmt.Sprintf("/delete:TERMSRV/%v", f.HostName))
	//cmd.Run()

	// delete credential
	cred, err := wincred.GetGenericCredential(fmt.Sprintf("TERMSRV/%v", f.HostName))
	if err != nil {
		return err
	}
	return cred.Delete()
}

func (f *DefaultConnector) ClientName() string {
	return "mstsc.exe"
}

func (f *DefaultConnector) CredentialTarget() string {
	return fmt.Sprintf("TERMSRV/%v", f.HostName)
}
