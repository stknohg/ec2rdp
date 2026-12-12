# ec2rdp

Remote Desktop Utility for Amazon EC2.  

This tool helps you easily connect to your EC2 instances with a Remote Desktop client.

## Prerequisites

* Windows, (Experimental) macOS
* [Parallels Client](https://www.parallels.com/products/ras/capabilities/rdp-client/) 19+ is required on macOS
* (Optional) [Session Manager plugin](https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html)
    * Required for the `ec2rdp ssm` command

### Required IAM actions

* `ec2:DescribeInstances`
* `ec2:GetPasswordData`
* `ec2:DescribeInstanceConnectEndpoints`
* `ssm:DescribeInstanceInformation`
* `ssm:StartSession`
* `ssm:TerminateSession`
* `ec2-instance-connect:OpenTunnel`
* `ssm:GetParameter`
    * Required only when reading the private key or the credential from SSM Parameter Store (`-p ssm:...` or `-c ssm:...`)
    * `kms:Decrypt` is also needed when the parameter is a SecureString encrypted with a customer managed key

Sample IAM policies are [here](./samples/cloudformation/README.md).

## How to install

Download the [ec2rdp binary](https://github.com/stknohg/ec2rdp/releases/latest) and set up the [AWS CLI credential file](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-files.html).  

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

Connect to a public EC2 instance with a Remote Desktop client.

```powershell
ec2rdp public -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

#### Example

```powershell
# Connect to EC2
PS C:\> $env:AWS_PROFILE='your_profile'
PS C:\> ec2rdp public -i i-01234567890abcdef -p C:\project\example.pem
```

### ec2rdp ssm

Connect to an EC2 instance with a Remote Desktop client via SSM port forwarding.

```powershell
ec2rdp ssm -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

#### Example

```powershell
# Connect to EC2
PS C:\> $env:AWS_PROFILE='your_profile'
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p C:\project\example.pem
```

### ec2rdp eice

Connect to an EC2 instance with a Remote Desktop client via an EC2 Instance Connect Endpoint.

The tunnel is built into ec2rdp, so the AWS CLI is not required.

```powershell
ec2rdp eice -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

You can also use the `--endpointid` (`-e`) flag to specify an EC2 Instance Connect Endpoint ID.  

```powershell
ec2rdp eice -e 'Endpoint ID' -i 'EC2 instance ID' -p 'Path to private key file (.pem)'
```

#### Example

```powershell
# Connect to EC2 via an endpoint in the same VPC
PS C:\> $env:AWS_PROFILE='your_profile'
PS C:\> ec2rdp eice -i i-01234567890abcdef -p C:\project\example.pem

# Connect to EC2 via the specified endpoint
PS C:\> ec2rdp eice -e eice-xxxxxxxxxx -i i-01234567890abcdef -p C:\project\example.pem
```

### Reading the private key (`--pemfile`)

The `--pemfile` (`-p`) flag specifies where ec2rdp reads the private key of the EC2 key pair from. The private key is used to decrypt the EC2 password data.  
Each source uses its most familiar form, so a local file path needs no prefix.

| Scheme | Reference | Description |
| --- | --- | --- |
| (none) | file path | Local private key file (.pem) |
| `ssm:` | SSM parameter name | SSM Parameter Store parameter (must be a SecureString) |
| `op://` | `<vault>/<item>/<field>` | 1Password secret reference |

```powershell
# Local file
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p C:\project\example.pem

# SSM Parameter Store
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p ssm:/ec2/keypair/key-0123456789abcdef0

# 1Password
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p "op://Private/my-ec2-key/private key"
```

The private key must be an RSA key in PEM format, either PKCS#1 (`BEGIN RSA PRIVATE KEY`) or PKCS#8 (`BEGIN PRIVATE KEY`). Encrypted keys and keys in OpenSSH format are not supported.

**SSM Parameter Store**

The text after `ssm:` is the parameter name. The parameter must be a SecureString (it is decrypted when it is read). Otherwise, ec2rdp fails before it uses the value.  
For example, AWS CloudFormation (`AWS::EC2::KeyPair`) stores the private key of a new EC2 key pair as a SecureString parameter named `/ec2/keypair/key-xxxxxxxxxxxxxxxxx`.

**1Password**

The value is a [secret reference](https://developer.1password.com/docs/cli/secret-references/) `op://<vault>/<item>/<field>`, which you can copy from the 1Password app. ec2rdp reads it with `op read` of the [1Password CLI](https://developer.1password.com/docs/cli/) and receives the key from the standard output of `op`, so the private key is never written to disk or put on a command line.

* The 1Password CLI (`op`) must be in your `PATH`, and the [1Password desktop app integration](https://developer.1password.com/docs/cli/app-integration/) must be enabled.
* Store the private key as an SSH Key item and use `op://<vault>/<item>/private key`. 1Password returns the private key of an SSH Key item in PKCS#8 format, which ec2rdp accepts.
* Other item types (e.g. a Document item or a file attachment) are not covered here.
* `op` may show a Touch ID, Windows Hello or password prompt of the 1Password app.

### Getting the username and password from a vault (`--credential`)

The `--credential` (`-c`) flag gets **both** the username and the password from a vault instead of decrypting the EC2 password data. The value is a scheme followed by a reference.  
`--pemfile`, `--password` and `--credential` are mutually exclusive, and exactly one of them is required.

| Scheme | Reference | Description |
| --- | --- | --- |
| `wincred:` | target name | Windows Credential Manager generic credential (Windows only) |
| `keychain:` | service name | macOS Keychain generic password (macOS only) |
| `ssm:` | SSM parameter name | SSM Parameter Store parameter (must be a SecureString) |
| `op://` | `<vault>/<item>` | 1Password Login item (`username` and `password` fields) |

```powershell
# Windows Credential Manager (Windows only)
PS C:\> ec2rdp ssm -i i-01234567890abcdef -c wincred:my-ec2-admin

# macOS Keychain (macOS only)
$ ec2rdp ssm -i i-01234567890abcdef -c keychain:my-ec2-admin

# SSM Parameter Store
PS C:\> ec2rdp ssm -i i-01234567890abcdef -c ssm:/ec2rdp/admin

# 1Password
PS C:\> ec2rdp ssm -i i-01234567890abcdef -c "op://Private/my-ec2-admin"
```

**Windows Credential Manager**

The username and the password are read from a generic credential. You can create one with `cmdkey /generic:<target> /user:<user> /pass:<password>` or in Credential Manager in Control Panel.  
Targets starting with `TERMSRV/` cannot be used, because ec2rdp itself overwrites and deletes `TERMSRV/<host>` credentials while it connects.

**macOS Keychain**

The username and the password are read from a generic password item whose service name (`svce`) is `<service>`, in your login keychain (the default keychain search list). The password is the password of the item, and the username is its account (`acct`). If the account is empty, the username falls back to `--user` or `Administrator`.  
ec2rdp runs the macOS `security` command (`security find-generic-password -s <service> -w`) without a shell, so the password is never put on a command line.

```bash
# -w is the last option and has no value, so security prompts for the password (it is not put on the command line)
$ security add-generic-password -s my-ec2-admin -a Administrator -w
```

You can also create the item in the Keychain Access app (Name = service, Account = account).  
macOS may ask whether to allow `security` to access the item. Choose Allow (or Always Allow) to continue.  
Known limitation: `security -w` may print the password as a hex string when it contains non-ASCII or non-printable characters, and ec2rdp does not decode it. Use an ASCII password with this feature.

**SSM Parameter Store**

The parameter must be a SecureString (String and StringList parameters are rejected). Its value must be JSON like the following. `password` is required and `username` is optional. Other fields are ignored.

```json
{"username": "Administrator", "password": "your-password"}
```

```powershell
# Save the JSON above to credential.json first, so that the password is not put on the command line
PS C:\> aws ssm put-parameter --name /ec2rdp/admin --type SecureString --value file://credential.json
```

The IAM principal needs `ssm:GetParameter` on the parameter, and `kms:Decrypt` on the key if the parameter is encrypted with a customer managed key.

**1Password**

The value is `op://<vault>/<item>`: it refers to an item, not a field. ec2rdp reads `op://<vault>/<item>/password` and `op://<vault>/<item>/username` of a Login item with the 1Password CLI. `password` is required. `username` is optional: if it is missing or empty, the username falls back to `--user` or `Administrator` (run with `--verbose` to see why).  
The requirements are the same as for `--pemfile` (see [Reading the private key](#reading-the-private-key---pemfile)). The values are received from the standard output of `op`, so they are never written to disk or put on a command line.

**Username precedence**

1. `--user`, when it is specified explicitly
2. The username in the vault
3. `Administrator`

The password is never displayed, even with `--verbose`.

### Customization

You can use the `--profile` and `--region` flags.

```powershell
PS C:\> ec2rdp public -i i-01234567890abcdef -p C:\project\example.pem --profile your_profile --region ap-northeast-1
```

You can use the `--verbose` (`-v`) flag to show detailed information (e.g. the AWS credential source, the selected local port, the SSM session ID and the EC2 Instance Connect tunnel). The password and the private key are never displayed.

```powershell
PS C:\> ec2rdp ssm -i i-01234567890abcdef -p C:\project\example.pem --verbose
```

You can override the RDP connection settings with the `--port`, `--user` and `--password` (or `--credential`) flags.

```powershell
PS C:\> ec2rdp ssm -i i-01234567890abcdef --port 3390 --user MyAdmin --password
```

## License

* [MIT](./LICENSE)

The license texts of bundled third-party software are listed in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).
