package credential

import (
	"context"
	"errors"
	"strings"
	"testing"

	awsssm "github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
	"github.com/stknohg/ec2rdp/internal/aws/ssm"
)

type mockSSM struct {
	value *string
	typ   types.ParameterType
	err   error
	name  string
}

func (m *mockSSM) DescribeInstanceInformation(ctx context.Context, params *awsssm.DescribeInstanceInformationInput, optFns ...func(*awsssm.Options)) (*awsssm.DescribeInstanceInformationOutput, error) {
	return nil, errors.New("not implemented")
}
func (m *mockSSM) StartSession(ctx context.Context, params *awsssm.StartSessionInput, optFns ...func(*awsssm.Options)) (*awsssm.StartSessionOutput, error) {
	return nil, errors.New("not implemented")
}
func (m *mockSSM) TerminateSession(ctx context.Context, params *awsssm.TerminateSessionInput, optFns ...func(*awsssm.Options)) (*awsssm.TerminateSessionOutput, error) {
	return nil, errors.New("not implemented")
}
func (m *mockSSM) GetParameter(ctx context.Context, params *awsssm.GetParameterInput, optFns ...func(*awsssm.Options)) (*awsssm.GetParameterOutput, error) {
	m.name = *params.Name
	if m.err != nil {
		return nil, m.err
	}
	return &awsssm.GetParameterOutput{Parameter: &types.Parameter{Value: m.value, Type: m.typ}}, nil
}

func getFromSSM(t *testing.T, mock *mockSSM) (*Credential, error) {
	t.Helper()
	p, err := New("ssm:/ec2rdp/admin", Deps{SSM: func() ssm.SSMAPI { return mock }})
	if err != nil {
		t.Fatal(err)
	}
	return p.Get(context.Background())
}

func strPtr(s string) *string { return &s }

// newMock returns a mock for a SecureString parameter.
func newMock(value string) *mockSSM {
	return &mockSSM{value: strPtr(value), typ: types.ParameterTypeSecureString}
}

func Test_ssmProvider(t *testing.T) {
	// valid, unknown fields ignored
	mock := newMock(`{"username":"MyAdmin","password":"p@ss","note":"x","n":1}`)
	cred, err := getFromSSM(t, mock)
	if err != nil || cred.UserName != "MyAdmin" || cred.Password != "p@ss" {
		t.Errorf("valid: (%+v, %v)", cred, err)
	}
	if mock.name != "/ec2rdp/admin" {
		t.Errorf("parameter name = %q", mock.name)
	}

	// username is optional
	cred, err = getFromSSM(t, newMock(`{"password":"p"}`))
	if err != nil || cred.UserName != "" || cred.Password != "p" {
		t.Errorf("missing username: (%+v, %v)", cred, err)
	}

	// password is required
	for _, v := range []string{`{"username":"a"}`, `{"username":"a","password":""}`, `{}`, `null`} {
		if _, err := getFromSSM(t, newMock(v)); err == nil || !strings.Contains(err.Error(), "password") {
			t.Errorf("%v: password error expected, got %v", v, err)
		}
	}

	// invalid JSON does not leak the value
	for _, v := range []string{`SuperSecret123`, `{"password":"SuperSecret123"`, `["SuperSecret123"]`, `{"password":123,"x":"SuperSecret123"}`} {
		_, err := getFromSSM(t, newMock(v))
		if err == nil {
			t.Errorf("%v: error expected", v)
			continue
		}
		if strings.Contains(err.Error(), "SuperSecret123") || strings.Contains(err.Error(), "Secret") {
			t.Errorf("error leaks the value: %v", err)
		}
		if !strings.Contains(err.Error(), "not valid JSON") {
			t.Errorf("unexpected error: %v", err)
		}
	}

	// non-SecureString parameter is rejected before the value is used
	for _, typ := range []types.ParameterType{types.ParameterTypeString, types.ParameterTypeStringList} {
		_, err = getFromSSM(t, &mockSSM{value: strPtr(`{"username":"a","password":"SuperSecret123"}`), typ: typ})
		if err == nil || !strings.Contains(err.Error(), "ssm: ") || !strings.Contains(err.Error(), "parameter /ec2rdp/admin must be a SecureString (current type: "+string(typ)+")") {
			t.Errorf("%v: SecureString error expected, got %v", typ, err)
		} else if strings.Contains(err.Error(), "SuperSecret123") {
			t.Errorf("error leaks the value: %v", err)
		}
	}

	// API error is wrapped and includes the parameter name
	apiErr := errors.New("AccessDeniedException")
	_, err = getFromSSM(t, &mockSSM{err: apiErr})
	if !errors.Is(err, apiErr) || !strings.Contains(err.Error(), "/ec2rdp/admin") {
		t.Errorf("API error: %v", err)
	}
}
