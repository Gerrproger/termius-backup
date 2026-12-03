# tb - Termius Backup & Restore

Backup and restore your [Termius](https://termius.com/) hosts, SSH keys, snippets, and settings across machines.

Works on **macOS**, **Windows**, and **Linux**. The backup file (`.tbk`) is portable between all three.

## Install

### Release binary

For a manual bootstrap on a machine without `tb`, download an installer from an
explicit release tag and review it before running it. The tagged URL pins the
installer script; the script then discovers the repository's latest release.
Use a real release tag in place of `v1.0.0`, and do not fetch an installer from
`master`.

**macOS / Linux (amd64 or arm64):**

```bash
TAG='v1.0.0'
curl -fsSLo install.sh "https://raw.githubusercontent.com/Gerrproger/termius-backup/${TAG}/install.sh"
bash install.sh
```

**Windows (PowerShell, amd64 or arm64):**

```powershell
$tag = 'v1.0.0'
Invoke-WebRequest "https://raw.githubusercontent.com/Gerrproger/termius-backup/$tag/install.ps1" -OutFile install.ps1
.\install.ps1
```

The installer selects the binary for the detected supported OS and
architecture from a release of `Gerrproger/termius-backup`. It validates the
release URLs and redirects, downloads that same release's `checksums.txt`, and
verifies the binary's SHA-256 digest before staging and replacing the installed
file.

### From source

This installs a binary built from the current `master` branch; it is not the
release-binary workflow:

```bash
go install github.com/Gerrproger/termius-backup@master
```

Choose a workflow for future updates: use `tb update` for release binaries, or
rerun the same `go install ...@master` command for source-managed
installations. The two commands install or replace the executable reachable at
their respective destination, so source installs should be kept separate from
the release installer's destination unless replacement is intentional.

## Update

Run the self-updater when `tb` is already installed and you want to move to the
latest release:

```bash
# macOS / Linux
tb update
tb --version
```

```powershell
# Windows
tb update
tb --version
```

`tb update` checks the latest GitHub release in
`Gerrproger/termius-backup`, rejects a version downgrade, and selects the
release binary matching the running process's OS and architecture. Supported
targets are macOS, Linux, and Windows on amd64 or arm64. If the installed
semantic version is already current, it leaves the executable unchanged.

Before replacement, the updater validates the release asset URL and every
redirect, reads `checksums.txt` from the same release, and verifies the
downloaded binary's SHA-256 digest. It stages the verified payload beside the
running executable and first attempts an atomic filesystem rename. When the
platform cannot replace an existing destination by rename, it moves the old
executable aside, installs the staged file, and restores the old executable if
that second rename fails. This is SHA-256 integrity checking, not
release-signature verification; `tb` does not verify a digital signature.

After an update, `tb --version` prints the installed version as `tb vX.Y.Z`.
For a source-managed executable, rerun
`go install github.com/Gerrproger/termius-backup@master` to update from the
branch. `tb update` operates on release versions: when the latest release has
the same semantic version as the installed source build, it reports that the
installation is already current and does not replace it with that release
asset.

## Usage

```bash
tb                            # Backup (auto-named file)
tb my-hosts.tbk               # Backup to specific file
tb restore my-hosts.tbk       # Restore from backup
tb list my-hosts.tbk          # Show backup contents
tb update                     # Update tb to latest version
tb --version                  # Show version
tb help                       # Show help
```

### Example: sync between two machines

```bash
# Machine A
tb

# Copy the .tbk file to Machine B (USB, AirDrop, scp, etc.)

# Machine B (close Termius first!)
tb restore termius-hostname-2026-03-28.tbk

# Open Termius — done.
```

## What gets backed up

- Hosts (labels, addresses, ports, credentials)
- SSH keys and identities
- Snippets and scripts
- Groups and folders
- Terminal settings and preferences

## Security

Backup files contain your Termius data **and encryption key**. Treat them like a password export — keep them safe and delete after use.

Both the installer and updater check release binaries against the
`checksums.txt` published with the same GitHub release. Release URLs and
redirects are restricted to the expected GitHub repository and GitHub-owned
asset hosts. SHA-256 detects a changed or mismatched payload, but neither
workflow verifies a publisher signature. Protecting the repository and its
release credentials remains part of the trust model.

## Contributing

Contributions are welcome! Here's how you can help:

1. **Fork** the repository
2. **Create a branch** for your feature or fix (`git checkout -b my-feature`)
3. **Commit** your changes (`git commit -m "Add my feature"`)
4. **Push** to your branch (`git push origin my-feature`)
5. **Open a Pull Request**

### Ideas for improvement

- Support for selective backup/restore (e.g., only hosts, only keys)
- Encrypted `.tbk` files with a user-provided password
- Automatic scheduled backups
- Support for more Termius data (port forwarding rules, known hosts)
- Better error messages and edge case handling

### Reporting issues

Found a bug or have a suggestion? [Open an issue](https://github.com/Gerrproger/termius-backup/issues) and include:

- Your OS and version
- Termius version
- What you expected vs. what happened
- Any error output

## Development

### Requirements

- [Go](https://go.dev/dl/) 1.21 or later
- [Git](https://git-scm.com/)
- `make` (included on macOS/Linux; on Windows use [Git Bash](https://gitforwindows.org/) or [WSL](https://learn.microsoft.com/en-us/windows/wsl/))

No external Go dependencies — the project uses only the standard library.

### Building from source

```bash
git clone https://github.com/Gerrproger/termius-backup.git
cd termius-backup
make test             # Run tests
make build            # Build for current platform
make build-all        # Build for all platforms (output in dist/)
make install          # Install to /usr/local/bin
make clean            # Remove build artifacts
```

### Running locally

```bash
go run . help                # Run without building
go run . backup              # Test backup
go run . list my-backup.tbk  # Test list
```

## License

[MIT](LICENSE)
