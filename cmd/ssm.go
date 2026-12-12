package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/aws"
	"github.com/stknohg/ec2rdp/internal/aws/ec2"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/connector"
	"github.com/stknohg/ec2rdp/internal/ui"
)

// ssmCmd represents the ssm command
var ssmCmd = &cobra.Command{
	Use:   "ssm",
	Short: "Connect to EC2 instance via SSM Session Manager",
	Long:  `Connect to EC2 instance via SSM Session Manager`,
	Args: func(cmd *cobra.Command, args []string) error {
		if err := validateAuthOptions(cpPemFile, cpUserPassword, cpCredential); err != nil {
			return err
		}
		err := validatePort(cpPort)
		if err != nil {
			return err
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		return invokeSSMCommand(cmd, args)
	},
}

func init() {
	rootCmd.AddCommand(ssmCmd)
	ssmCmd.Flags().StringVarP(&cpInstanceId, "instance", "i", "", "EC2 Instance ID")
	ssmCmd.Flags().StringVarP(&cpPemFile, "pemfile", "p", "", `.pem file path, SSM parameter name with "ssm:" prefix (e.g. ssm:/ec2/keypair/key-xxx), or 1Password secret reference (e.g. op://vault/item/private key)`)
	ssmCmd.Flags().IntVar(&cpPort, "port", 3389, "RDP port no")
	ssmCmd.Flags().StringVar(&cpUserName, "user", defaultUserName, "RDP username")
	ssmCmd.Flags().BoolVarP(&cpUserPassword, "password", "P", false, "RDP password")
	ssmCmd.Flags().StringVarP(&cpCredential, "credential", "c", "", credentialFlagUsage)
	ssmCmd.Flags().StringVar(&cpProfileName, "profile", "", "AWS profile name")
	ssmCmd.Flags().StringVar(&cpRegionName, "region", "", "AWS region name")
	//
	ssmCmd.MarkFlagRequired("instance")
	ssmCmd.MarkFlagFilename("pemfile", "pem")
	ssmCmd.MarkFlagsMutuallyExclusive("pemfile", "password", "credential")
	// custom completion
	ssmCmd.RegisterFlagCompletionFunc("region", invokeRegionCompletion)
}

func invokeSSMCommand(cmd *cobra.Command, _ []string) error {
	// get aws config
	cfg := aws.GetConfig(cpProfileName, cpRegionName, newMFATokenProvider(ui.PromptVisible))
	ec2api := ec2.NewAPI(cfg)
	ssmapi := ssm.NewAPI(cfg)
	ctx := context.Background()
	printHeader("ssm", cfg.Region, cpProfileName)

	// load credentials first (no spinner, so an MFA prompt is visible)
	if err := stepAWSCredentials(ctx, cfg); err != nil {
		return err
	}

	// check if connector application installed
	con := &connector.DefaultConnector{}
	if err := stepClientInstalled(con); err != nil {
		return err
	}
	if err := stepSessionManagerPlugin(); err != nil {
		return err
	}

	// check instance exists
	if err := stepInstanceExists(ec2api, ctx); err != nil {
		return err
	}

	// check instance status
	s := ui.Progress("Checking SSM agent…", "SSM agent is online")
	if _, err := ssm.IsInstanceOnline(ssmapi, ctx, cpInstanceId); err != nil {
		return s.Fail(err)
	}
	s.Done("")

	// get administrator password
	userName, password, err := stepCredential(cmd, ec2api, ssmapi, ctx)
	if err != nil {
		return err
	}

	// get hostname and local port
	var localHostName = "localhost"
	localPort, err := selectLocalPort(localHostName, 33389)
	if err != nil {
		return err
	}

	// start port forwarding with SSM Session Manager Plugin
	var ssmRegion = cfg.Region
	var ssmProfile = getSSMProfileName(cpProfileName)
	s = ui.Progress("Starting port forwarding…", "Port forwarding ready")
	ssmResult, err := ssm.StartSSMSessionPortForward(ssmapi, ctx, cpInstanceId, cpPort, localPort, "ec2rdp ssm", ssmRegion, ssmProfile)
	if ssmResult != nil && ssmResult.SessionId != "" {
		ui.Verbose("SessionId=%v pid=%v", ssmResult.SessionId, ssmResult.ProcessId)
	}
	if err != nil {
		err = s.Fail(err)
		if ssmResult != nil && ssmResult.SessionId != "" {
			stepTerminateSSMSession(ssmResult)
		}
		return err
	}
	if err := waitForPort(localHostName, localPort); err != nil {
		err = s.Fail(err)
		stepTerminateSSMSession(ssmResult)
		return err
	}
	s.Done(fmt.Sprintf("%v:%v → %v", localHostName, localPort, cpPort))

	// connect
	con.HostName = localHostName
	con.Port = localPort
	con.UserName = userName
	con.PlainPassword = password
	con.WaitFor = true // always true
	ui.Verbose("RDP target %v:%v (user=%v)", con.HostName, con.Port, con.UserName)
	return runConnection(con, true, "Connected. Close the Remote Desktop window to end the session.", func() {
		stepTerminateSSMSession(ssmResult)
	})
}

// stepTerminateSSMSession terminates the SSM session. A failure is displayed but not returned.
func stepTerminateSSMSession(ret *ssm.StartSSMSessionPluginResult) {
	s := ui.Progress("Terminating SSM session…", "SSM session terminated")
	if err := ssm.TerminateSSMSession(ret.API, context.Background(), ret.SessionId); err != nil {
		s.Fail(err)
		return
	}
	s.Done("")
}

func getSSMProfileName(input string) string {
	if input != "" {
		return input
	}
	return os.Getenv("AWS_PROFILE")
}

func isSessionManagerPluginInstalled() (string, error) {
	path, err := exec.LookPath("session-manager-plugin")
	if err != nil {
		// ref : https://github.com/aws/aws-cli/blob/2.11.16/awscli/customizations/sessionmanager.py#L23-L28
		return "", errors.New(`SessionManagerPlugin is not found.
Please refer to SessionManager Documentation here: https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-troubleshooting.html#plugin-not-found`)
	}
	return path, nil
}

// stepSessionManagerPlugin checks the Session Manager plugin is installed.
func stepSessionManagerPlugin() error {
	const title = "Session Manager plugin found"
	path, err := isSessionManagerPluginInstalled()
	if err != nil {
		return ui.StepFail(title, err)
	}
	ui.StepDone(title, path)
	return nil
}
