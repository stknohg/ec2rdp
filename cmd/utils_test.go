package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

func Test_isPortOpen(t *testing.T) {
	// Fail when invalid port is specified
	if isPortOpen("localhost", 0) {
		t.Error("Valid port range is 1 to 65535")
	}
	if isPortOpen("localhost", 65536) {
		t.Error("Valid port range is 1 to 65535")
	}
	// Fail when non-existent hostname
	if isPortOpen("non-existent.local", 80) {
		t.Error("Must fail when non-existent hostname is specified")
	}
}

type mockSSMAPI struct {
	GetParameterOutput *ssm.GetParameterOutput
	Error              error
	RequestedName      string
}

func (m *mockSSMAPI) DescribeInstanceInformation(ctx context.Context, params *ssm.DescribeInstanceInformationInput, optFns ...func(*ssm.Options)) (*ssm.DescribeInstanceInformationOutput, error) {
	return nil, errors.New("not implemented")
}

func (m *mockSSMAPI) StartSession(ctx context.Context, params *ssm.StartSessionInput, optFns ...func(*ssm.Options)) (*ssm.StartSessionOutput, error) {
	return nil, errors.New("not implemented")
}

func (m *mockSSMAPI) TerminateSession(ctx context.Context, params *ssm.TerminateSessionInput, optFns ...func(*ssm.Options)) (*ssm.TerminateSessionOutput, error) {
	return nil, errors.New("not implemented")
}

func (m *mockSSMAPI) GetParameter(ctx context.Context, params *ssm.GetParameterInput, optFns ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	m.RequestedName = *params.Name
	return m.GetParameterOutput, m.Error
}

func Test_readPemKey(t *testing.T) {
	// when ssm: prefix is specified
	var value = "dummy-pem-content"
	var mock = &mockSSMAPI{
		GetParameterOutput: &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value, Type: types.ParameterTypeSecureString}},
	}
	result, err := readPemKey(mock, context.Background(), "ssm:/ec2/keypair/key-0123456789abcdef0")
	if err != nil {
		t.Error("Failed to read key from SSM parameter")
	}
	if string(result) != value {
		t.Error("Invalid key value")
	}
	if mock.RequestedName != "/ec2/keypair/key-0123456789abcdef0" {
		t.Errorf("Invalid parameter name : %v", mock.RequestedName)
	}

	// when parameter is not a SecureString
	for _, paramType := range []types.ParameterType{types.ParameterTypeString, types.ParameterTypeStringList} {
		mock = &mockSSMAPI{
			GetParameterOutput: &ssm.GetParameterOutput{Parameter: &types.Parameter{Value: &value, Type: paramType}},
		}
		result, err = readPemKey(mock, context.Background(), "ssm:/ec2/keypair/key-0123456789abcdef0")
		if err == nil || result != nil {
			t.Errorf("%v parameter must be rejected", paramType)
		} else if strings.Contains(err.Error(), value) {
			t.Errorf("error must not include the value: %v", err)
		}
	}

	// when SSM API returns error
	mock = &mockSSMAPI{Error: errors.New("access denied")}
	if _, err = readPemKey(mock, context.Background(), "ssm:/key"); err == nil {
		t.Error("SSM error must be returned")
	}

	// when file path is specified (SSM API must not be called)
	mock = &mockSSMAPI{Error: errors.New("must not be called")}
	fileName := filepath.Join(t.TempDir(), "test.pem")
	if err = os.WriteFile(fileName, []byte("file-pem-content"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err = readPemKey(mock, context.Background(), fileName)
	if err != nil {
		t.Error("Failed to read key from file")
	}
	if string(result) != "file-pem-content" {
		t.Error("Invalid key value")
	}
	if mock.RequestedName != "" {
		t.Error("SSM API must not be called")
	}

	// when file not exists
	if _, err = readPemKey(mock, context.Background(), filepath.Join(t.TempDir(), "none.pem")); err == nil {
		t.Error("Non-existent file must return error")
	}
}
