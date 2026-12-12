package ec2

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
)

type EC2API interface {
	DescribeInstances(ctx context.Context, params *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error)

	DescribeInstanceConnectEndpoints(ctx context.Context, params *ec2.DescribeInstanceConnectEndpointsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstanceConnectEndpointsOutput, error)

	GetPasswordData(ctx context.Context, params *ec2.GetPasswordDataInput, optFns ...func(*ec2.Options)) (*ec2.GetPasswordDataOutput, error)
}

type InstanceMetadataForEICE struct {
	State            types.InstanceState
	PrivateIpAddress string
	VpcId            string
}

type EICEndpointMetadata struct {
	EndpointId  string
	DnsName     string
	FipsDnsName string
}

func NewAPI(cfg aws.Config) EC2API {
	return ec2.NewFromConfig(cfg)
}

func IsInstanceExist(api EC2API, ctx context.Context, instanceId string) (bool, error) {
	input := &ec2.DescribeInstancesInput{InstanceIds: []string{instanceId}}
	_, err := api.DescribeInstances(ctx, input)
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) {
			if apiErr.ErrorCode() == "InvalidInstanceID.Malformed" {
				return false, fmt.Errorf("instance %v not found", instanceId)
			}
		}
		return false, err
	}
	return true, nil
}

func GetPublicHostName(api EC2API, ctx context.Context, instanceId string) (string, error) {
	input := &ec2.DescribeInstancesInput{InstanceIds: []string{instanceId}}
	output, err := api.DescribeInstances(ctx, input)
	if err != nil {
		return "", err
	}
	for _, r := range output.Reservations {
		for _, i := range r.Instances {
			hostname := i.PublicDnsName
			if hostname != nil && *hostname != "" {
				return *hostname, nil
			}
			publicIP := i.PublicIpAddress
			if publicIP != nil && *publicIP != "" {
				return *publicIP, nil
			}
		}
	}
	return "", errors.New("failed to find public hostname")
}

func GetInstanceMetadataForEICE(api EC2API, ctx context.Context, instanceId string) (*InstanceMetadataForEICE, error) {
	input := &ec2.DescribeInstancesInput{InstanceIds: []string{instanceId}}
	output, err := api.DescribeInstances(ctx, input)
	if err != nil {
		return nil, err
	}
	if len(output.Reservations) == 0 {
		return nil, fmt.Errorf("failed to find instance reservation")
	}
	if len(output.Reservations[0].Instances) == 0 {
		return nil, fmt.Errorf("failed to find instance")
	}
	return &InstanceMetadataForEICE{
		State:            *output.Reservations[0].Instances[0].State,
		PrivateIpAddress: *output.Reservations[0].Instances[0].PrivateIpAddress,
		VpcId:            *output.Reservations[0].Instances[0].VpcId,
	}, nil
}

func fetchEICEndpoint(api EC2API, ctx context.Context, input *ec2.DescribeInstanceConnectEndpointsInput) (*EICEndpointMetadata, error) {
	output, err := api.DescribeInstanceConnectEndpoints(ctx, input)
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) {
			if apiErr.ErrorCode() == "InvalidInstanceConnectEndpointId.NotFound" {
				return nil, fmt.Errorf("EC2 Instance Connect Endpoint ID is invalid")
			}
		}
		return nil, err
	}
	if len(output.InstanceConnectEndpoints) == 0 {
		return nil, fmt.Errorf("EC2 Instance Connect Endpoint is not found")
	}
	result := EICEndpointMetadata{
		EndpointId: *output.InstanceConnectEndpoints[0].InstanceConnectEndpointId,
		DnsName:    *output.InstanceConnectEndpoints[0].DnsName,
	}
	if output.InstanceConnectEndpoints[0].FipsDnsName != nil {
		result.FipsDnsName = *output.InstanceConnectEndpoints[0].FipsDnsName
	}
	return &result, nil
}

func FetchEICEndpointById(api EC2API, ctx context.Context, endpointId string) (*EICEndpointMetadata, error) {
	input := &ec2.DescribeInstanceConnectEndpointsInput{}
	if endpointId != "" {
		input.InstanceConnectEndpointIds = []string{endpointId}
	}
	filters := []types.Filter{}
	filters = append(filters, types.Filter{Name: aws.String("state"), Values: []string{"create-complete"}})
	input.Filters = filters
	return fetchEICEndpoint(api, ctx, input)
}

func FetchEICEndpointByVpc(api EC2API, ctx context.Context, vpcId string) (*EICEndpointMetadata, error) {
	input := &ec2.DescribeInstanceConnectEndpointsInput{}
	filters := []types.Filter{}
	filters = append(filters, types.Filter{Name: aws.String("state"), Values: []string{"create-complete"}})
	filters = append(filters, types.Filter{Name: aws.String("vpc-id"), Values: []string{vpcId}})
	input.Filters = filters
	return fetchEICEndpoint(api, ctx, input)
}

func GetAdministratorPassword(api EC2API, ctx context.Context, instanceId string, pemKey []byte) (string, error) {
	input := &ec2.GetPasswordDataInput{InstanceId: &instanceId}
	result, err := api.GetPasswordData(ctx, input)
	if err != nil {
		return "", err
	}

	// decrypt password
	password, err := decodePassword(*result.PasswordData, pemKey)
	if err != nil {
		return "", err
	}
	return password, nil
}

func decodePassword(passwordData string, pemKey []byte) (string, error) {
	if passwordData == "" {
		return "", nil
	}

	// ref : https://github.com/tomrittervg/decrypt-windows-ec2-passwd/blob/master/decrypt-windows-ec2-passwd.go

	// base64 decode
	encPassword, err := base64.StdEncoding.DecodeString(passwordData)
	if err != nil {
		return "", err
	}

	// get private key
	privateKey, err := getPemKey(pemKey)
	if err != nil {
		return "", err
	}

	// decrypt password
	binPassword, err := rsa.DecryptPKCS1v15(nil, privateKey, encPassword)
	if err != nil {
		return "", err
	}
	return string(binPassword), nil
}

// errNotRSAKey is returned for a private key which is not RSA.
var errNotRSAKey = errors.New("private key is not an RSA key (EC2 Windows password decryption requires RSA)")

// parsePrivateKeyBlock parses the RSA private key by the PEM block type.
//   - "RSA PRIVATE KEY" : PKCS#1 (e.g. a key pair created by EC2)
//   - "PRIVATE KEY"     : PKCS#8 (e.g. an SSH Key item of 1Password, OpenSSL 3.x default)
func parsePrivateKeyBlock(block *pem.Block) (*rsa.PrivateKey, error) {
	switch block.Type {
	case "RSA PRIVATE KEY":
		if _, encrypted := block.Headers["DEK-Info"]; encrypted {
			return nil, errors.New("encrypted private key is not supported")
		}
		key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse PKCS#1 private key: %w", err)
		}
		return key, nil
	case "PRIVATE KEY":
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse PKCS#8 private key: %w", err)
		}
		key, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, errNotRSAKey
		}
		return key, nil
	case "ENCRYPTED PRIVATE KEY":
		return nil, errors.New("encrypted private key is not supported")
	case "EC PRIVATE KEY", "DSA PRIVATE KEY":
		return nil, errNotRSAKey
	case "OPENSSH PRIVATE KEY":
		return nil, errors.New(`OpenSSH format private key is not supported (use PKCS#1 "RSA PRIVATE KEY" or PKCS#8 "PRIVATE KEY")`)
	default:
		return nil, fmt.Errorf(`unsupported PEM type %q (PKCS#1 "RSA PRIVATE KEY" or PKCS#8 "PRIVATE KEY" is expected)`, block.Type)
	}
}

func getPemKey(pemKey []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemKey)
	if block == nil {
		return &rsa.PrivateKey{}, errors.New("failed to decode private key: no valid PEM data found")
	}

	key, err := parsePrivateKeyBlock(block)
	if err != nil {
		return &rsa.PrivateKey{}, err
	}
	if err := key.Validate(); err != nil {
		return &rsa.PrivateKey{}, err
	}
	return key, nil
}
