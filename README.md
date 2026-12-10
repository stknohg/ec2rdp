# ec2rdp

Remote Desktop Utility for Amazon EC2.  

This tool assists you to easily connet to your EC2 instances with Remote Desktop Client.

## Prerequisites

* Windows, (Experimental) macOS
* [Parallels Client](https://www.parallels.com/products/ras/capabilities/rdp-client/) 19+ is needed on macOS
* (Optional) [Session Manager plugin](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html)
    * Required when using `ec2rdp ssm` command

### Required IAM actions

* `ec2:DescribeInstances`
* `ec2:GetPasswordData`
* `ec2:DescribeInstanceConnectEndpoints`
* `ssm:DescribeInstanceInformation`
* `ssm:StartSession`
* `ssm:TerminateSession`
* `ec2-instance-connect:OpenTunnel`
* `ssm:GetParameter`
    * Required only when reading the private key from SSM Parameter Store (`-p ssm:...`)
    * `kms:Decrypt` is also needed when the parameter is a SecureString encrypted with a customer managed key

Sample IAM policies are [here](./samples/cloudformation/README.md).

## How to install

Download [ec2rdp binary](https://github.com/stknohg/ec2rdp/releases/latest) and setup [AWS CLI credential file](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-files.html).  

### Windows

You can use [Scoop](https://scoop.sh/) on Windows.

```PowerShell
# Windows only
scoop bucket add stknohg https://github.com/stknohg/scoop-bucket
scoop install ec2rdp
```

### macOS

You can use [Homebrew Taps](https://docs.brew.sh/Taps) on macOS.

```bash
# macOS only
brew install stknohg/tap/ec2rdp
```

## Commands

### ec2rdp public

Connect to public EC2 instance with Remote Desktop Client.

```powershell
ec2rdp public -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```
#### example

```powershell
# Connect to EC2
PS C:\> $env:AWS_PROFILE='your_profile'
PS C:\> ec2rdp public -i i-01234567890abcdef -p C:\project\example.pem
```

### ec2rdp ssm

Connect to EC2 instance with Remote Desktop Client via SSM port forwarding.

```powershell
ec2rdp ssm -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

#### example

```powershell
# Connect to EC2
PS C:\> $env:AWS_PROFILE='your_profile'
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p C:\project\example.pem
```

### ec2rdp eice

Connect to EC2 instance with Remote Desktop Client via EC2 Instance Connect Endpoint.

The tunnel is built into ec2rdp, so AWS CLI is not required.

```powershell
ec2rdp eice -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

You can also use `--endpointid`(`-e`) flag to specify EC2 Instance Connect Endpoint ID.  

```powershell
ec2rdp eice -e 'Endpoint ID' -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

#### example

```powershell
# Connect to EC2 via endpoint in the same VPC
PS C:\> $env:AWS_PROFILE='your_profile'
PS C:\> ec2rdp eice -i i-01234567890abcdef -p C:\project\example.pem

# Connect to EC2 via spcecified endpoint
PS C:\> ec2rdp eice -e eice-xxxxxxxxxx -i i-01234567890abcdef -p C:\project\example.pem
```

### Reading the private key from SSM Parameter Store

If the `--pemfile`(`-p`) value starts with `ssm:`, ec2rdp reads the private key from SSM Parameter Store instead of a local file.  
The text after `ssm:` is used as the parameter name. The parameter must be a SecureString (it is decrypted when read), otherwise ec2rdp fails before using the value.  
For example, the private key of an EC2 key pair created with AWS CloudFormation (`AWS::EC2::KeyPair`) is stored as `/ec2/keypair/key-xxxxxxxxxxxxxxxxx`, and these parameters are SecureString.

```powershell
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p ssm:/ec2/keypair/key-0123456789abcdef0
```

### Getting the username and password from a vault

The `--credential`(`-c`) flag gets **both** the username and the password from a vault instead of decrypting the EC2 password data. The value is `<scheme>:<reference>`.  
`--pemfile`, `--password` and `--credential` are mutually exclusive, and exactly one of them is required.

| Scheme | Reference | Description |
| --- | --- | --- |
| `ssm:` | SSM parameter name | SSM Parameter Store parameter (must be a SecureString) |
| `wincred:` | target name | Windows Credential Manager generic credential (Windows only) |
| `keychain:` | service name | macOS Keychain generic password (macOS only, Experimental) |

```powershell
# SSM Parameter Store
PS C:\> ec2rdp ssm -i i-01234567890abcdef -c ssm:/ec2rdp/admin

# Windows Credential Manager (generic credential)
PS C:\> ec2rdp ssm -i i-01234567890abcdef -c wincred:my-ec2-admin

# macOS Keychain (macOS only, Experimental)
$ ec2rdp ssm -i i-01234567890abcdef -c keychain:my-ec2-admin
```

**SSM Parameter Store**

The parameter type must be SecureString (String and StringList are rejected). The parameter value must be JSON like the following. `username` is optional. `password` is required. Other fields are ignored.

```json
{"username": "Administrator", "password": "your-password"}
```

```powershell
# Save the JSON above to credential.json, then (avoid putting the password on the command line)
PS C:\> aws ssm put-parameter --name /ec2rdp/admin --type SecureString --value file://credential.json
```

The IAM principal needs `ssm:GetParameter` on the parameter, and `kms:Decrypt` on the key if the parameter is encrypted with a customer managed key.

**Windows Credential Manager**

The username and the password are read from a generic credential (you can create it with `cmdkey /generic:<target> /user:<user> /pass:<password>` or the Credential Manager control panel).  
Targets starting with `TERMSRV/` cannot be used because ec2rdp itself overwrites and deletes `TERMSRV/<host>` credentials while connecting.

**macOS Keychain (Experimental)**

> [!WARNING]
> This feature is experimental and has not been tested on a real macOS machine yet. ec2rdp prints a warning when it is used.

The password and the username are read from a generic password item in your login keychain (default keychain search list) whose service name (`svce`) is `<service>`. The password is the item's password and the username is the item's account (`acct`). If the account is empty, the username falls back to `--user`/`Administrator`.  
ec2rdp runs the macOS `security` command (`security find-generic-password -s <service> -w`) without a shell, so the password is never put on a command line.

```bash
# -w is the last option and has no value, so security prompts for the password (it is not put on the command line)
$ security add-generic-password -s my-ec2-admin -a Administrator -w
```

You can also create the item with the Keychain Access app (Name = service, Account = account).  
macOS may show a dialog asking whether to allow `security` to access the item. Choose Allow (or Always Allow) to continue.  
Known limitation: `security -w` may print the password as a hex string when it contains non-ASCII or non-printable characters, and ec2rdp does not decode it. Use ASCII passwords with this feature.

**Username precedence**

1. `--user` when it is specified explicitly
2. The username in the vault
3. `Administrator`

The password is never displayed, even with `--verbose`.

### Customization

You can use `--profile`, `--region` parameters.

```powershell
PS C:\> ec2rdp public -i i-01234567890abcdef -p C:\project\example.pem --profile your_profile --region ap-northeast-1
```

You can use `--verbose`(`-v`) flag to show detailed information (resolved local port, SSM session ID, WebSocket tunnel pid, etc.). The password and the private key are never displayed.

```powershell
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p C:\project\example.pem --verbose
```

You can override RDP connection settings by `--port`, `--user`, `--password` (or `--credential`) parameters.

```powershell
PS C:\> ec2rdp ssm -i i-01234567890abcdef --port 3390 --user MyAdmin --password
```

## License

* [MIT](./LICENSE)

The license texts of bundled third-party software are listed in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).
