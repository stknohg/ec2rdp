package cmd

import (
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/stknohg/ec2rdp/internal/ui"
)

// Common parameters
var (
	cpInstanceId   string
	cpPemFile      string
	cpPort         int
	cpUserName     string
	cpUserPassword bool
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
	if name, ok := strings.CutPrefix(value, ssmParameterPrefix); ok {
		return name, true
	}
	return "", false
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
	_, err := os.Stat(filePath)
	if err != nil {
		return errors.New(".pem file does not exist")
	}
	return nil
}

func validatePort(portNo int) error {
	if portNo < 1 || portNo > 65535 {
		return errors.New("set port number between 1 and 65535")
	}
	return nil
}
