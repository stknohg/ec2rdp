package cmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/aws"
	"github.com/stknohg/ec2rdp/internal/aws/ec2"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/connector"
	"github.com/stknohg/ec2rdp/internal/ui"
)

var publicNoWait bool

// publicCmd represents the public command
var publicCmd = &cobra.Command{
	Use:   "public",
	Short: "Connect to public EC2 instance",
	Long:  `Connect to public EC2 instance`,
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
		return invokePublicCommand(cmd, args)
	},
}

func init() {
	rootCmd.AddCommand(publicCmd)
	publicCmd.Flags().StringVarP(&cpInstanceId, "instance", "i", "", "EC2 instance ID")
	publicCmd.Flags().StringVarP(&cpPemFile, "pemfile", "p", "", `.pem file path, SSM parameter name with "ssm:" prefix (e.g. ssm:/ec2/keypair/key-xxx), or 1Password secret reference (e.g. op://vault/item/private key)`)
	publicCmd.Flags().IntVar(&cpPort, "port", 3389, "RDP port no")
	publicCmd.Flags().StringVar(&cpUserName, "user", defaultUserName, "RDP username")
	publicCmd.Flags().BoolVarP(&cpUserPassword, "password", "P", false, "RDP password")
	publicCmd.Flags().StringVarP(&cpCredential, "credential", "c", "", credentialFlagUsage)
	publicCmd.Flags().StringVar(&cpProfileName, "profile", "", "AWS profile name")
	publicCmd.Flags().StringVar(&cpRegionName, "region", "", "AWS region name")
	// original parameters
	publicCmd.Flags().BoolVar(&publicNoWait, "nowait", false, "")
	//
	publicCmd.MarkFlagRequired("instance")
	publicCmd.MarkFlagFilename("pemfile", "pem")
	publicCmd.MarkFlagsMutuallyExclusive("pemfile", "password", "credential")
	// custom completion
	publicCmd.RegisterFlagCompletionFunc("region", invokeRegionCompletion)
}

func invokePublicCommand(cmd *cobra.Command, _ []string) error {
	// get aws config
	cfg := aws.GetConfig(cpProfileName, cpRegionName, newMFATokenProvider(ui.PromptVisible))
	ec2api := ec2.NewAPI(cfg)
	ssmapi := ssm.NewAPI(cfg)
	ctx := context.Background()
	printHeader("public", cfg.Region, cpProfileName)

	// load credentials first (no spinner, so an MFA prompt is visible)
	if err := stepAWSCredentials(ctx, cfg); err != nil {
		return err
	}

	// check if connector application installed
	con := &connector.DefaultConnector{}
	if err := stepClientInstalled(con); err != nil {
		return err
	}

	// check instance exists
	if err := stepInstanceExists(ec2api, ctx); err != nil {
		return err
	}

	// get public hostname
	s := ui.Progress("Resolving public hostname…", "Public hostname resolved")
	hostName, err := ec2.GetPublicHostName(ec2api, ctx, cpInstanceId)
	if err != nil {
		return s.Fail(err)
	}
	s.Done(hostName)

	// test port is open
	s = ui.Progress(fmt.Sprintf("Checking port %v…", cpPort), fmt.Sprintf("Port %v is reachable", cpPort))
	if !isPortOpen(hostName, cpPort) {
		return s.Fail(fmt.Errorf("failed to test TCP connection. (Port=%v)", cpPort))
	}
	s.Done(hostName)

	// get administrator password
	userName, password, err := stepCredential(cmd, ec2api, ssmapi, ctx)
	if err != nil {
		return err
	}

	// connect
	con.HostName = hostName
	con.Port = cpPort
	con.UserName = userName
	con.PlainPassword = password
	con.WaitFor = !publicNoWait
	ui.Verbose("RDP target %v:%v (user=%v, wait=%v)", con.HostName, con.Port, con.UserName, con.WaitFor)
	return runConnection(con, con.WaitFor, "Connected. Close the Remote Desktop window to remove the saved credential.", nil)
}
