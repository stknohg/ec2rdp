package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/stknohg/ec2rdp/internal/aws/ec2"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/connector"
	"github.com/stknohg/ec2rdp/internal/ui"
)

// printHeader prints the command header and the settings used (verbose only).
func printHeader(mode string, region string, profile string) {
	if region != "" {
		ui.Header("ec2rdp %v → %v (%v)", mode, cpInstanceId, region)
	} else {
		ui.Header("ec2rdp %v → %v", mode, cpInstanceId)
	}
	ui.Verbose("profile=%v region=%v", valueOrDefault(profile, "(default)"), valueOrDefault(region, "(default)"))
}

func valueOrDefault(value string, def string) string {
	if value == "" {
		return def
	}
	return value
}

// stepClientInstalled checks the Remote Desktop client.
func stepClientInstalled(con connector.Connector) error {
	const title = "Remote Desktop client found"
	if _, err := con.IsInstalled(); err != nil {
		return ui.StepFail(title, err)
	}
	ui.StepDone(title, con.ClientName())
	return nil
}

// stepInstanceExists checks the instance exists.
func stepInstanceExists(ec2api ec2.EC2API, ctx context.Context) error {
	s := ui.Progress("Checking instance…", "Instance found")
	if _, err := ec2.IsInstanceExist(ec2api, ctx, cpInstanceId); err != nil {
		return s.Fail(err)
	}
	s.Done("")
	return nil
}

// stepPassword gets the RDP password (--password prompt or decrypting the password data).
func stepPassword(ec2api ec2.EC2API, ssmapi ssm.SSMAPI, ctx context.Context) (string, error) {
	if cpUserPassword {
		// no spinner while the prompt is shown
		password, err := getAdministratorPasswordWithPrompt(ec2api, ssmapi, ctx, cpInstanceId, cpPemFile, true)
		if err != nil {
			return "", ui.StepFail("Password entered", err)
		}
		ui.StepDone("Password entered", "")
		return password, nil
	}
	s := ui.Progress("Retrieving Administrator password…", "Administrator password retrieved")
	ui.Verbose("private key source: %v", cpPemFile)
	password, err := getAdministratorPasswordWithPrompt(ec2api, ssmapi, ctx, cpInstanceId, cpPemFile, false)
	if err != nil {
		return "", s.Fail(err)
	}
	s.Done("")
	return password, nil
}

// waitForPort waits until the TCP port is open (up to about 5 seconds).
func waitForPort(hostName string, port int) error {
	for i := 1; ; i++ {
		if isPortOpen(hostName, port) {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
		if i >= 10 {
			return fmt.Errorf("%v port %v is not open", hostName, port)
		}
	}
}

// selectLocalPort finds a free local port.
func selectLocalPort(hostName string, startPort int) (int, error) {
	port, err := getLocalRDPPort(hostName, startPort)
	if err != nil {
		return 0, ui.StepFail("Local port selected", err)
	}
	ui.Verbose("local port %v selected (searched from %v)", port, startPort)
	return port, nil
}

// runConnection saves the credential, launches the Remote Desktop client and cleans up.
// teardown (may be nil) is run before the credential is removed, and also when a step before the
// connection fails. Cleanup failures are displayed as failed steps but never change the returned error.
func runConnection(con connector.Connector, wait bool, connectedMessage string, teardown func()) error {
	if teardown == nil {
		teardown = func() {}
	}
	if target := con.CredentialTarget(); target != "" {
		s := ui.Progress("Saving credential…", "Credential saved")
		if err := con.PreConnect(); err != nil {
			err = s.Fail(err)
			teardown()
			return err
		}
		s.Done(target)
	} else if err := con.PreConnect(); err != nil {
		err = ui.StepFail("Preparing connection", err)
		teardown()
		return err
	}

	// launch the client. (Connect blocks until the client exits when wait is true)
	var connectErr error
	if wait {
		ui.Info(connectedMessage)
		if err := con.Connect(); err != nil {
			connectErr = ui.StepFail("Remote Desktop client finished", err)
		}
	} else {
		s := ui.Progress("Launching Remote Desktop client…", "Remote Desktop client launched")
		if err := con.Connect(); err != nil {
			connectErr = s.Fail(err)
		} else {
			s.Done("")
		}
	}

	// cleanup
	ui.Blank()
	teardown()
	if con.CredentialTarget() != "" {
		s := ui.Progress("Removing credential…", "Credential removed")
		if err := con.PostConnect(); err != nil {
			s.Fail(err)
		} else {
			s.Done("")
		}
	} else {
		con.PostConnect()
	}
	return connectErr
}
