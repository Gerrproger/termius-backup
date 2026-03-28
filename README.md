# tb - Termius Backup & Restore

Backup and restore your [Termius](https://termius.com/) hosts, SSH keys, snippets, and settings across machines

Works on **macOS**, **Windows**, and **Linux**. The backup file (`.tbk`) is portable between all three.

## Install

**macOS / Linux:**

```bash
curl -fsSL https://raw.githubusercontent.com/medanosoft/termius-backup/main/install.sh | bash
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/medanosoft/termius-backup/main/install.ps1 | iex
```

**From source:**

```bash
go install github.com/medanosoft/termius-backup@latest
```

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

No personal data is stored in this repository.

## License

[MIT](LICENSE)
