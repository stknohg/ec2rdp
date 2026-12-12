package ec2

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/smithy-go"
)

type MockAPI struct {
	DescribeInstancesOutput                *ec2.DescribeInstancesOutput
	DescribeInstanceConnectEndpointsOutput *ec2.DescribeInstanceConnectEndpointsOutput
	GetPasswordDataOutput                  *ec2.GetPasswordDataOutput
	Error                                  error
}

func (m *MockAPI) DescribeInstances(ctx context.Context, params *ec2.DescribeInstancesInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	return m.DescribeInstancesOutput, m.Error
}

func (m *MockAPI) DescribeInstanceConnectEndpoints(ctx context.Context, params *ec2.DescribeInstanceConnectEndpointsInput, optFns ...func(*ec2.Options)) (*ec2.DescribeInstanceConnectEndpointsOutput, error) {
	return m.DescribeInstanceConnectEndpointsOutput, m.Error
}

func (m *MockAPI) GetPasswordData(ctx context.Context, params *ec2.GetPasswordDataInput, optFns ...func(*ec2.Options)) (*ec2.GetPasswordDataOutput, error) {
	return m.GetPasswordDataOutput, m.Error
}

func Test_IsInstanceExist(t *testing.T) {
	// when instance exists
	var instanceId = "i-1234567890"
	var mock = &MockAPI{
		DescribeInstancesOutput: &ec2.DescribeInstancesOutput{
			Reservations: []types.Reservation{{Instances: []types.Instance{{InstanceId: &instanceId}}}},
		},
		Error: nil,
	}
	if exists, _ := IsInstanceExist(mock, context.Background(), instanceId); !exists {
		t.Error("Instance exists")
	}

	// when instance not exists
	mock = &MockAPI{
		DescribeInstancesOutput: &ec2.DescribeInstancesOutput{},
		Error:                   &smithy.GenericAPIError{Code: "InvalidInstanceID.Malformed"},
	}
	if exists, _ := IsInstanceExist(mock, context.Background(), instanceId); exists {
		t.Error("Instance exists")
	}
}

func Test_GetPublicHostName(t *testing.T) {
	var instanceId = "i-1234567890"
	var publicDNSName = "public.example.com"
	var publicIP = "1.2.3.4"

	// when public DNS name exists
	var mock = &MockAPI{
		DescribeInstancesOutput: &ec2.DescribeInstancesOutput{
			Reservations: []types.Reservation{{Instances: []types.Instance{{InstanceId: &instanceId, PublicDnsName: &publicDNSName, PublicIpAddress: &publicIP}}}},
		},
		Error: nil,
	}
	var result, err = GetPublicHostName(mock, context.Background(), instanceId)
	if err != nil {
		t.Error("Failed to get public DNS name")
	}
	if result != publicDNSName {
		t.Error("Invalid public DNS name")
	}

	// when public IP exists
	mock = &MockAPI{
		DescribeInstancesOutput: &ec2.DescribeInstancesOutput{
			Reservations: []types.Reservation{{Instances: []types.Instance{{InstanceId: &instanceId, PublicIpAddress: &publicIP}}}},
		},
		Error: nil,
	}
	result, err = GetPublicHostName(mock, context.Background(), instanceId)
	if err != nil {
		t.Error("Failed to get public IP address")
	}
	if result != publicIP {
		t.Error("Invalid public IP address")
	}

	// when instance stopped
	mock = &MockAPI{
		DescribeInstancesOutput: &ec2.DescribeInstancesOutput{
			Reservations: []types.Reservation{{Instances: []types.Instance{{InstanceId: &instanceId}}}},
		},
		Error: nil,
	}
	_, err = GetPublicHostName(mock, context.Background(), instanceId)
	if err == nil {
		t.Error("Failed to get public DNS name or IP address")
	}
	if err.Error() != "failed to find public hostname" {
		t.Error("Invalid error message")
	}
}

func Test_GetInstanceMetadataForEICE(t *testing.T) {
	var instanceId = "i-1234567890"
	var state = types.InstanceState{Code: aws.Int32(16), Name: types.InstanceStateNameRunning}
	var privateIp = "1.2.3.4"
	var vpcId = "vpc-1234567890"

	// when public DNS name exists
	var mock = &MockAPI{
		DescribeInstancesOutput: &ec2.DescribeInstancesOutput{
			Reservations: []types.Reservation{{Instances: []types.Instance{{InstanceId: &instanceId, State: &state, PrivateIpAddress: &privateIp, VpcId: &vpcId}}}},
		},
		Error: nil,
	}
	var result, err = GetInstanceMetadataForEICE(mock, context.Background(), instanceId)
	if err != nil {
		t.Error("Failed to get public DNS name")
	}
	if result.State.Code != state.Code {
		t.Error("Invalid instance state code")
	}
	if result.State.Name != state.Name {
		t.Error("Invalid instance state name")
	}
	if result.PrivateIpAddress != privateIp {
		t.Error("Invalid private ip address")
	}
	if result.VpcId != vpcId {
		t.Error("Invalid private ip address")
	}
}

func Test_FetchEICEndpointById(t *testing.T) {
	var endpointId = "eice-1234567890"
	var dnsName = "eice-1234567890.11111111.ec2-instance-connect-endpoint.ap-northeast-1.amazonaws.com"
	var mock = &MockAPI{
		DescribeInstanceConnectEndpointsOutput: &ec2.DescribeInstanceConnectEndpointsOutput{
			InstanceConnectEndpoints: []types.Ec2InstanceConnectEndpoint{{
				InstanceConnectEndpointId: &endpointId,
				DnsName:                   &dnsName,
			}},
		},
		Error: nil,
	}
	var result, err = FetchEICEndpointById(mock, context.Background(), endpointId)
	if err != nil {
		t.Error("Failed to get EIC Endpoint")
	}
	if result.EndpointId != endpointId {
		t.Error("Invalid EIC Endpoint id")
	}
	if result.DnsName != dnsName {
		t.Error("Invalid EIC Endpoint DNS name")
	}
	if result.FipsDnsName != "" {
		t.Error("Invalid EIC Endpoint FIPS DNS name")
	}
}

func Test_FetchEICEndpointByVpc(t *testing.T) {
	var vpcId = "vpc-12345678"
	var endpointId = "eice-1234567890"
	var dnsName = "eice-1234567890.11111111.ec2-instance-connect-endpoint.ap-northeast-1.amazonaws.com"
	var mock = &MockAPI{
		DescribeInstanceConnectEndpointsOutput: &ec2.DescribeInstanceConnectEndpointsOutput{
			InstanceConnectEndpoints: []types.Ec2InstanceConnectEndpoint{{
				InstanceConnectEndpointId: &endpointId,
				DnsName:                   &dnsName,
			}},
		},
		Error: nil,
	}
	var result, err = FetchEICEndpointByVpc(mock, context.Background(), vpcId)
	if err != nil {
		t.Error("Failed to get EIC Endpoint")
	}
	if result.EndpointId != endpointId {
		t.Error("Invalid EIC Endpoint id")
	}
	if result.DnsName != dnsName {
		t.Error("Invalid EIC Endpoint DNS name")
	}
	if result.FipsDnsName != "" {
		t.Error("Invalid EIC Endpoint FIPS DNS name")
	}
}

func Test_GetAdministratorPassword(t *testing.T) {
	pemKey, err := os.ReadFile("./testdata/test.pem")
	if err != nil {
		t.Fatalf("Failed to read test.pem : %v", err)
	}

	// when password data not found
	var instanceId = "i-1234567890"
	var encodedPassword = "" // PassworData is empty
	var expedtedPassword = ""
	var mock = &MockAPI{
		GetPasswordDataOutput: &ec2.GetPasswordDataOutput{
			PasswordData: &encodedPassword,
		},
		Error: nil,
	}
	result, err := GetAdministratorPassword(mock, context.Background(), instanceId, pemKey)
	if err != nil {
		t.Error("Failed to get PasswordData")
	}
	if result != expedtedPassword {
		t.Error("PasswordData is empty")
	}

	// when password data exists
	encodedPassword = "ilVJituy4wak95QClqnC/FcUbQWTZHXaCNR5yMvxL24TDeWaoSlnPxS5eIX07tEAZHmgqINGc1cD5tKMEHgO47+lt1p7vvB5mXYDdrwVAuSA5K8tg7BIA7umYlgVIocNTzUJHEmr10Lx/Vlb3g1AEE9Rl1fnk7FYCl6kBkwpejcCtqLZclt2wt62GkGR5KekHAsw3Fiy4x9uMUkgfjwH7FjFld+FzZUJ1RNrCC7H6dvnk1WIbgnQetwecAFq56heimDD7BKncsAu5R0gOMEGB88KLzjEPJi5c6T73e/W3jvD7us4evRUFIM7tcaQ8RBmBa7eDYmXFIEcmfGRm38Trg=="
	expedtedPassword = "4Hio.kdu40ajlj%p7ZfINkkR5uU6e-zY"
	mock = &MockAPI{
		GetPasswordDataOutput: &ec2.GetPasswordDataOutput{
			PasswordData: &encodedPassword,
		},
		Error: nil,
	}
	result, err = GetAdministratorPassword(mock, context.Background(), instanceId, pemKey)
	if err != nil {
		t.Error("Failed to get PasswordData")
	}
	if result != expedtedPassword {
		t.Error("Dedode password is wrong")
	}
}

func Test_getPemKey_Formats(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8RSA, err := x509.MarshalPKCS8PrivateKey(rsaKey)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8EC, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	sec1EC, err := x509.MarshalECPrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	pkcs1RSA := x509.MarshalPKCS1PrivateKey(rsaKey)

	tests := []struct {
		name    string
		block   *pem.Block
		wantErr string // empty: success
	}{
		{"PKCS#1 RSA", &pem.Block{Type: "RSA PRIVATE KEY", Bytes: pkcs1RSA}, ""},
		{"PKCS#8 RSA", &pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8RSA}, ""},
		{"PKCS#8 EC", &pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8EC}, "not an RSA key"},
		{"SEC1 EC", &pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1EC}, "not an RSA key"},
		{"PKCS#8 bytes labeled PKCS#1", &pem.Block{Type: "RSA PRIVATE KEY", Bytes: pkcs8RSA}, "failed to parse PKCS#1"},
		{"PKCS#1 bytes labeled PKCS#8", &pem.Block{Type: "PRIVATE KEY", Bytes: pkcs1RSA}, "failed to parse PKCS#8"},
		{"encrypted PKCS#1", &pem.Block{Type: "RSA PRIVATE KEY", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-128-CBC,00"}, Bytes: pkcs1RSA}, "encrypted"},
		{"encrypted PKCS#8", &pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte{0}}, "encrypted"},
		{"OpenSSH", &pem.Block{Type: "OPENSSH PRIVATE KEY", Bytes: []byte{0}}, "OpenSSH"},
		{"public key", &pem.Block{Type: "PUBLIC KEY", Bytes: []byte{0}}, "unsupported PEM type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getPemKey(pem.EncodeToMemory(tt.block))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("must be accepted: %v", err)
				}
				if !got.Equal(rsaKey) {
					t.Error("parsed key differs")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func Test_GetAdministratorPassword_InvalidPem(t *testing.T) {
	var instanceId = "i-1234567890"
	var encodedPassword = "ilVJituy4wak95QClqnC/FcUbQWTZHXaCNR5yMvxL24TDeWaoSlnPxS5eIX07tEAZHmgqINGc1cD5tKMEHgO47+lt1p7vvB5mXYDdrwVAuSA5K8tg7BIA7umYlgVIocNTzUJHEmr10Lx/Vlb3g1AEE9Rl1fnk7FYCl6kBkwpejcCtqLZclt2wt62GkGR5KekHAsw3Fiy4x9uMUkgfjwH7FjFld+FzZUJ1RNrCC7H6dvnk1WIbgnQetwecAFq56heimDD7BKncsAu5R0gOMEGB88KLzjEPJi5c6T73e/W3jvD7us4evRUFIM7tcaQ8RBmBa7eDYmXFIEcmfGRm38Trg=="
	var mock = &MockAPI{
		GetPasswordDataOutput: &ec2.GetPasswordDataOutput{
			PasswordData: &encodedPassword,
		},
	}
	for _, invalid := range [][]byte{nil, []byte(""), []byte("not a pem file")} {
		if _, err := GetAdministratorPassword(mock, context.Background(), instanceId, invalid); err == nil {
			t.Errorf("Invalid PEM %q must return error", invalid)
		}
	}
}
