package cmd

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/hashicorp/go-version"
	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/aws"
	"github.com/stknohg/ec2rdp/internal/aws/ec2"
	"github.com/stknohg/ec2rdp/internal/aws/ec2instanceconnect"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/connector"
	"github.com/stknohg/ec2rdp/internal/ui"
)

var (
	eiceEndpointId string
)

// eiceCmd represents the ssm command
var eiceCmd = &cobra.Command{
	Use:   "eice",
	Short: "Connect to EC2 instance via EC2 Instance Connect Endpoint",
	Long:  `Connect to EC2 instance via EC2 Instance Connect Endpoint`,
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
		return invokeEICECommand(cmd, args)
	},
}

func init() {
	rootCmd.AddCommand(eiceCmd)
	eiceCmd.Flags().StringVarP(&cpInstanceId, "instance", "i", "", "EC2 Instance ID")
	eiceCmd.Flags().StringVarP(&cpPemFile, "pemfile", "p", "", `.pem file path, or SSM parameter name with "ssm:" prefix (e.g. ssm:/ec2/keypair/key-xxx)`)
	eiceCmd.Flags().IntVar(&cpPort, "port", 3389, "RDP port no")
	eiceCmd.Flags().StringVar(&cpUserName, "user", defaultUserName, "RDP username")
	eiceCmd.Flags().BoolVarP(&cpUserPassword, "password", "P", false, "RDP password")
	eiceCmd.Flags().StringVarP(&cpCredential, "credential", "c", "", credentialFlagUsage)
	eiceCmd.Flags().StringVar(&cpProfileName, "profile", "", "AWS profile name")
	eiceCmd.Flags().StringVar(&cpRegionName, "region", "", "AWS region name")
	eiceCmd.Flags().StringVarP(&eiceEndpointId, "endpointid", "e", "", "EC2 Instance Connect Endpoint ID")
	//
	eiceCmd.MarkFlagRequired("instance")
	eiceCmd.MarkFlagFilename("pemfile", "pem")
	eiceCmd.MarkFlagsMutuallyExclusive("pemfile", "password", "credential")
	// custom completion
	eiceCmd.RegisterFlagCompletionFunc("region", invokeRegionCompletion)
}

func invokeEICECommand(cmd *cobra.Command, _ []string) error {
	// get aws config
	cfg := aws.GetConfig(cpProfileName, cpRegionName)
	ec2api := ec2.NewAPI(cfg)
	ssmapi := ssm.NewAPI(cfg)
	ctx := context.Background()
	printHeader("eice", cfg.Region, cpProfileName)

	// check if connector application installed
	con := &connector.DefaultConnector{}
	if err := stepClientInstalled(con); err != nil {
		return err
	}
	if err := stepAWSCLI(); err != nil {
		return err
	}

	// check instance exists
	if err := stepInstanceExists(ec2api, ctx); err != nil {
		return err
	}

	// get instance metadata information
	s := ui.Progress("Checking instance state…", "Instance is running")
	metadata, err := ec2.GetInstanceMetadataForEICE(ec2api, ctx, cpInstanceId)
	if err != nil {
		return s.Fail(err)
	}
	if metadata.State.Name != types.InstanceStateNameRunning {
		return s.Fail(fmt.Errorf("instance %v is %v (status code=%d)", cpInstanceId, metadata.State.Name, *metadata.State.Code))
	}
	s.Done("")
	ui.Verbose("private ip=%v vpc=%v", metadata.PrivateIpAddress, metadata.VpcId)

	// get EC2 Instance Connect Endpoint information
	s = ui.Progress("Finding EC2 Instance Connect Endpoint…", "EC2 Instance Connect Endpoint found")
	var fetchResult *ec2.EICEndpointMetadata
	if eiceEndpointId != "" {
		fetchResult, err = ec2.FetchEICEndpointById(ec2api, ctx, eiceEndpointId)
	} else {
		fetchResult, err = ec2.FetchEICEndpointByVpc(ec2api, ctx, metadata.VpcId)
	}
	if err != nil {
		return s.Fail(err)
	}
	s.Done(fetchResult.EndpointId)
	ui.Verbose("endpoint dns=%v", fetchResult.DnsName)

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

	// Open WebSocket tunnel with AWS CLI
	s = ui.Progress("Opening WebSocket tunnel…", "WebSocket tunnel ready")
	wspid, err := ec2instanceconnect.OpenTunnel(cfg, ctx, fetchResult.EndpointId, fetchResult.DnsName, metadata.PrivateIpAddress, localPort, cpPort)
	if err != nil {
		return s.Fail(err)
	}
	ui.Verbose("WebSocket tunnel pid=%v", wspid)
	if err := waitForPort(localHostName, localPort); err != nil {
		err = s.Fail(err)
		stepCloseTunnel(wspid)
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
		stepCloseTunnel(wspid)
	})
}

// stepCloseTunnel closes the WebSocket tunnel. A failure is displayed but not returned.
func stepCloseTunnel(wspid int) {
	s := ui.Progress("Closing WebSocket tunnel…", "WebSocket tunnel closed")
	if err := ec2instanceconnect.CloseTunnel(wspid); err != nil {
		s.Fail(err)
		return
	}
	s.Done("")
}

// stepAWSCLI checks the AWS CLI is installed.
func stepAWSCLI() error {
	const title = "AWS CLI found"
	v, err := isAWSCLIInstalled()
	if err != nil {
		return ui.StepFail(title, err)
	}
	ui.StepDone(title, "v"+v)
	return nil
}

func isAWSCLIInstalled() (string, error) {
	_, err := exec.LookPath("aws")
	if err != nil {
		return "", errors.New("AWS CLI is not found")
	}
	output, err := exec.Command("aws", "--version").Output()
	if err != nil {
		return "", errors.New("failed to get AWS CLI version")
	}
	cliVersion, err := version.NewVersion(strings.Split(strings.Split(string(output), " ")[0], "/")[1])
	if err != nil {
		return "", errors.New("failed to get AWS CLI version")
	}
	constraint, _ := version.NewConstraint(">=2.12.0")
	result := constraint.Check(cliVersion)
	if !result {
		return "", fmt.Errorf("AWS CLI 2.12.0 later is required (current version=%s)", cliVersion)
	}
	return cliVersion.String(), nil
}
