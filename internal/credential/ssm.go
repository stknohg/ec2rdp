package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/stknohg/ec2rdp/internal/aws/ssm"
)

var ssmScheme = scheme{
	validate: func(ref string) error {
		if ref == "" {
			return errors.New("ssm: SSM parameter name is empty")
		}
		return nil
	},
	new: func(ref string, deps Deps) Provider {
		return &ssmProvider{name: ref, api: deps.SSM}
	},
}

type ssmProvider struct {
	name string
	api  func() ssm.SSMAPI
}

func (p *ssmProvider) Get(ctx context.Context) (*Credential, error) {
	if p.api == nil {
		return nil, errors.New("ssm: SSM client is not available")
	}
	value, err := ssm.GetSecureStringValue(p.api(), ctx, p.name)
	if err != nil {
		return nil, fmt.Errorf("ssm: failed to get parameter %v: %w", p.name, err)
	}
	cred, err := parseSSMValue(value)
	if err != nil {
		return nil, fmt.Errorf("ssm: parameter %v: %w", p.name, err)
	}
	return cred, nil
}

// parseSSMValue parses {"username": "...", "password": "..."}.
// Errors never include the value because it contains a password.
func parseSSMValue(value string) (*Credential, error) {
	var v struct {
		UserName string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal([]byte(value), &v); err != nil {
		return nil, errors.New(`value is not valid JSON of the form {"username": "...", "password": "..."}`)
	}
	if v.Password == "" {
		return nil, errors.New(`"password" is missing or empty`)
	}
	return &Credential{UserName: v.UserName, Password: v.Password}, nil
}
