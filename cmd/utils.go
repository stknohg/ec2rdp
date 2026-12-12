package cmd

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/aws/ec2"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
	"github.com/stknohg/ec2rdp/internal/onepassword"
	"github.com/stknohg/ec2rdp/internal/ui"
)

func isPortOpen(hostName string, port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(hostName, strconv.Itoa(port)), time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func getLocalRDPPort(localHost string, startPort int) (int, error) {
	listener, port, err := listenLocalRDPPort(localHost, startPort)
	if err != nil {
		return 65535, err
	}
	listener.Close()
	return port, nil
}

// listenLocalRDPPort listens on the first free local port at or above startPort and returns the open listener,
// so the caller keeps the port without a find-then-close race.
func listenLocalRDPPort(localHost string, startPort int) (net.Listener, int, error) {
	for i := startPort; i <= 65535; i++ {
		listener, err := net.Listen("tcp", net.JoinHostPort(localHost, strconv.Itoa(i)))
		if err == nil {
			return listener, i, nil
		}
	}
	return nil, 0, fmt.Errorf("failed to find local proxy port")
}

// readPemKey reads the private key from SSM Parameter Store ("ssm:" prefix), 1Password (secret reference "op://...") or a file.
func readPemKey(ssmapi ssm.SSMAPI, ctx context.Context, pemFile string) ([]byte, error) {
	if name, ok := parseSSMParameterName(pemFile); ok {
		value, err := ssm.GetSecureStringValue(ssmapi, ctx, name)
		if err != nil {
			return nil, err
		}
		return []byte(value), nil
	}
	if ref, ok := parseOnePasswordReference(pemFile); ok {
		return onepassword.Read(ctx, ref)
	}
	return os.ReadFile(pemFile)
}

func getAdministratorPasswordWithPrompt(ec2api ec2.EC2API, ssmapi ssm.SSMAPI, ctx context.Context, instanceId string, pemFile string, prompt bool) (string, error) {
	if prompt {
		return ui.Prompt("Enter password:"), nil
	}
	pemKey, err := readPemKey(ssmapi, ctx, pemFile)
	if err != nil {
		return "", err
	}
	password, err := ec2.GetAdministratorPassword(ec2api, ctx, instanceId, pemKey)
	if err != nil {
		return "", err
	}
	if password == "" {
		return "", fmt.Errorf("EC2 PasswordData is empty. Use --password flag instead")
	}
	return password, nil
}

func invokeRegionCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	// generate from : aws ec2 describe-regions --all-regions --query "sort_by(Regions,&RegionName)[].RegionName" --output json
	regions := []string{
		"af-south-1",
		"ap-east-1",
		"ap-east-2",
		"ap-northeast-1",
		"ap-northeast-2",
		"ap-northeast-3",
		"ap-south-1",
		"ap-south-2",
		"ap-southeast-1",
		"ap-southeast-2",
		"ap-southeast-3",
		"ap-southeast-4",
		"ap-southeast-5",
		"ap-southeast-6",
		"ap-southeast-7",
		"ca-central-1",
		"ca-west-1",
		"eu-central-1",
		"eu-central-2",
		"eu-north-1",
		"eu-south-1",
		"eu-south-2",
		"eu-west-1",
		"eu-west-2",
		"eu-west-3",
		"il-central-1",
		"me-central-1",
		"me-south-1",
		"mx-central-1",
		"sa-east-1",
		"us-east-1",
		"us-east-2",
		"us-west-1",
		"us-west-2",
	}
	return regions, cobra.ShellCompDirectiveDefault
}
