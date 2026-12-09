package connector

type Connector interface {
	IsInstalled() (bool, error)
	// ClientName returns the display name of the Remote Desktop client.
	ClientName() string
	// CredentialTarget returns the credential target saved by PreConnect.
	// It returns "" when the connector does not save any credential.
	CredentialTarget() string
	PreConnect() error
	Connect() error
	PostConnect() error
}

type DefaultConnector struct {
	HostName      string
	Port          int
	UserName      string
	PlainPassword string
	WaitFor       bool
}
