package cmd

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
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
	eiceCmd.Flags().StringVarP(&cpPemFile, "pemfile", "p", "", `.pem file path, SSM parameter name with "ssm:" prefix (e.g. ssm:/ec2/keypair/key-xxx), or 1Password secret reference (e.g. op://vault/item/private key)`)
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
	cfg := aws.GetConfig(cpProfileName, cpRegionName, newMFATokenProvider(ui.PromptVisible))
	ec2api := ec2.NewAPI(cfg)
	ssmapi := ssm.NewAPI(cfg)
	ctx := context.Background()
	printHeader("eice", cfg.Region, cpProfileName)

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

	// get hostname and local port (the listener is kept open and handed to the tunnel)
	var localHostName = "localhost"
	listener, localPort, err := listenLocalPort(localHostName, 33389)
	if err != nil {
		return err
	}

	// Open EICE tunnel (native implementation, credentials never leave this process)
	params := ec2instanceconnect.TunnelParams{
		EndpointId:        fetchResult.EndpointId,
		EndpointDnsName:   fetchResult.DnsName,
		PrivateIpAddress:  metadata.PrivateIpAddress,
		RemotePort:        cpPort,
		MaxTunnelDuration: ec2instanceconnect.DefaultMaxTunnelDuration,
	}
	ui.Verbose("tunnel endpoint=%v dns=%v target=%v:%v local port=%v max duration=%v",
		params.EndpointId, params.EndpointDnsName, params.PrivateIpAddress, params.RemotePort, localPort, params.MaxTunnelDuration)
	s = ui.Progress("Opening EICE tunnel…", "EICE tunnel ready")
	// preflight: surface auth/permission/endpoint errors before launching the RDP client
	checkCtx, cancelCheck := context.WithTimeout(ctx, 60*time.Second)
	err = ec2instanceconnect.Check(checkCtx, cfg, params)
	cancelCheck()
	if err != nil {
		listener.Close()
		return s.Fail(err)
	}
	tunnel, err := ec2instanceconnect.Open(ctx, cfg, params, listener, ec2instanceconnect.OnError(func(err error) {
		ui.Warn(fmt.Sprintf("EICE tunnel: %v", err))
	}))
	if err != nil {
		listener.Close()
		return s.Fail(err)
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
		stepCloseTunnel(tunnel)
	})
}

// listenLocalPort listens on a free local port.
func listenLocalPort(hostName string, startPort int) (net.Listener, int, error) {
	listener, port, err := listenLocalRDPPort(hostName, startPort)
	if err != nil {
		return nil, 0, ui.StepFail("Local port selected", err)
	}
	ui.Verbose("local port %v selected (searched from %v)", port, startPort)
	return listener, port, nil
}

// stepCloseTunnel closes the EICE tunnel. A failure is displayed but not returned.
func stepCloseTunnel(tunnel *ec2instanceconnect.Tunnel) {
	s := ui.Progress("Closing EICE tunnel…", "EICE tunnel closed")
	if err := tunnel.Close(); err != nil {
		s.Fail(err)
		return
	}
	s.Done("")
}
