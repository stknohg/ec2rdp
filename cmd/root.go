package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/credential"
	"github.com/stknohg/ec2rdp/internal/source"
	"github.com/stknohg/ec2rdp/internal/ui"
)

// Common parameters
var (
	cpInstanceId   string
	cpPemFile      string
	cpPort         int
	cpUserName     string
	cpUserPassword bool
	cpCredential   string
	cpProfileName  string
	cpRegionName   string
	cpVerbose      bool
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:          "ec2rdp",
	Short:        "Remote Desktop utility for Amazon EC2",
	Long:         `Remote Desktop utility for Amazon EC2.`,
	SilenceUsage: true,
	// errors are printed by Execute (once, under the failed step when it was reported by a step)
	SilenceErrors: true,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		ui.SetVerbose(cpVerbose)
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		if !ui.IsReported(err) {
			ui.Error(err)
		}
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().BoolVarP(&cpVerbose, "verbose", "v", false, "Show detailed progress information")
}

// ssmParameterPrefix is the prefix of the --pemfile value which indicates an SSM parameter name.
const ssmParameterPrefix = "ssm:"

// parseSSMParameterName returns the SSM parameter name and whether the value has the "ssm:" prefix.
func parseSSMParameterName(value string) (string, bool) {
	_, name, ok := source.Split(value, "ssm")
	return name, ok
}

// parseOnePasswordReference returns the 1Password secret reference and whether the value is one ("op://" prefix).
// The secret reference is used as is because it is the form 1Password itself uses.
func parseOnePasswordReference(value string) (string, bool) {
	if !strings.HasPrefix(value, "op://") {
		return "", false
	}
	return value, true
}

// validateOnePasswordReference checks that ref is op://<vault>/<item>/<field>.
func validateOnePasswordReference(ref string) error {
	errInvalid := errors.New("1Password secret reference must be op://<vault>/<item>/<field>")
	path, ok := strings.CutPrefix(ref, "op://")
	if !ok {
		return errInvalid
	}
	segments := strings.Split(path, "/")
	if len(segments) < 3 {
		return errInvalid
	}
	for _, s := range segments {
		if s == "" {
			return errInvalid
		}
	}
	return nil
}

// credentialFlagUsage is the help text of the --credential flag.
const credentialFlagUsage = "Get username and password from a vault: ssm:<parameter-name> or wincred:<target> (Windows only), or keychain:<service> (macOS only), or op://<vault>/<item> (1Password)"

// defaultUserName is the default value of the --user flag.
const defaultUserName = "Administrator"

// validateAuthOptions checks that exactly one of --pemfile, --password and --credential is specified
// and that the specified value is valid.
func validateAuthOptions(pemFile string, password bool, credentialSource string) error {
	count := 0
	if pemFile != "" {
		count++
	}
	if password {
		count++
	}
	if credentialSource != "" {
		count++
	}
	if count == 0 {
		return errors.New("--pemfile, --password or --credential flag is required")
	}
	if count > 1 {
		return errors.New("--pemfile, --password and --credential flags are mutually exclusive")
	}
	if pemFile != "" {
		return validatePemFile(pemFile)
	}
	if credentialSource != "" {
		if _, _, err := credential.Parse(credentialSource); err != nil {
			return err
		}
	}
	return nil
}

// resolveUserName decides the RDP username.
// precedence: --user explicitly set > vault username > default value of --user.
func resolveUserName(userFlagChanged bool, flagUserName string, vaultUserName string) string {
	if userFlagChanged || vaultUserName == "" {
		return flagUserName
	}
	return vaultUserName
}

// Common validations
func validatePemFile(filePath string) error {
	if filePath == "" {
		return errors.New(".pem file path is empty")
	}
	if name, ok := parseSSMParameterName(filePath); ok {
		if name == "" {
			return errors.New("SSM parameter name is empty")
		}
		return nil
	}
	if ref, ok := parseOnePasswordReference(filePath); ok {
		return validateOnePasswordReference(ref)
	}
	_, err := os.Stat(filePath)
	if err != nil {
		return fmt.Errorf(".pem file %v does not exist", filePath)
	}
	return nil
}

func validatePort(portNo int) error {
	if portNo < 1 || portNo > 65535 {
		return errors.New("set port number between 1 and 65535")
	}
	return nil
}
