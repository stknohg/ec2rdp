package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/aws/ec2"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/connector"
	"github.com/stknohg/ec2rdp/internal/credential"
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

// newMFATokenProvider returns an MFA token provider for aws.GetConfig which asks the user with prompt.
// It may be called again later (e.g. when the credentials expire during the session).
func newMFATokenProvider(prompt func(label string) string) func() (string, error) {
	return func() (string, error) {
		code := strings.TrimSpace(prompt("MFA token code:"))
		if code == "" {
			return "", errors.New("MFA token code is required")
		}
		return code, nil
	}
}

// stepAWSCredentials retrieves the AWS credentials eagerly, with no spinner running,
// so that a prompt (e.g. MFA token code) is visible. The SDK caches the result.
func stepAWSCredentials(ctx context.Context, cfg aws.Config) error {
	const title = "AWS credentials loaded"
	if cfg.Credentials == nil {
		return ui.StepFail(title, errors.New("no AWS credentials provider is configured"))
	}
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return ui.StepFail(title, err)
	}
	ui.StepDone(title, "")
	ui.Verbose("credential source: %v", creds.Source)
	if creds.CanExpire {
		ui.Verbose("credentials expire at %v", creds.Expires.Local().Format(time.RFC3339))
	}
	return nil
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

// stepCredential gets the RDP username and password.
// --credential : from the vault, --password : prompt, --pemfile : decrypting the password data.
// The password is never displayed.
func stepCredential(cmd *cobra.Command, ec2api ec2.EC2API, ssmapi ssm.SSMAPI, ctx context.Context) (string, string, error) {
	userChanged := cmd.Flags().Changed("user")
	if cpCredential != "" {
		if credential.IsExperimental(cpCredential) {
			name, _, _ := strings.Cut(cpCredential, ":")
			ui.Warn(name + ": is an experimental feature")
		}
		s := ui.Progress("Retrieving credential…", "Credential retrieved")
		provider, err := credential.New(cpCredential, credential.Deps{SSM: func() ssm.SSMAPI { return ssmapi }, Verbose: ui.Verbose})
		if err != nil {
			return "", "", s.Fail(err)
		}
		cred, err := provider.Get(ctx)
		if err != nil {
			return "", "", s.Fail(err)
		}
		userName := resolveUserName(userChanged, cpUserName, cred.UserName)
		if userChanged && cred.UserName != "" && cred.UserName != cpUserName {
			ui.Verbose("--user %v overrides the username in the vault (%v)", cpUserName, cred.UserName)
		}
		s.Done(fmt.Sprintf("%v (user: %v)", cpCredential, userName))
		return userName, cred.Password, nil
	}
	userName := resolveUserName(userChanged, cpUserName, "")
	if cpUserPassword {
		// no spinner while the prompt is shown
		password, err := getAdministratorPasswordWithPrompt(ec2api, ssmapi, ctx, cpInstanceId, cpPemFile, true)
		if err != nil {
			return "", "", ui.StepFail("Password entered", err)
		}
		ui.StepDone("Password entered", "")
		return userName, password, nil
	}
	s := ui.Progress("Retrieving Administrator password…", "Administrator password retrieved")
	ui.Verbose("private key source: %v", cpPemFile)
	password, err := getAdministratorPasswordWithPrompt(ec2api, ssmapi, ctx, cpInstanceId, cpPemFile, false)
	if err != nil {
		return "", "", s.Fail(err)
	}
	s.Done("")
	return userName, password, nil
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
