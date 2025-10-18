# Keybin

Secure, time-limited file sharing using OpenPGP encryption. Upload your public key, receive encrypted files from others.

## What is Keybin?

Keybin enables secure file transfer between parties:

1. **Sender** uploads their OpenPGP public key with an expiration time (1-30 days)
2. **Receiver** uploads encrypted data files to the sender's unique URL
3. **Sender** downloads and decrypts files using their private key
4. All data automatically expires and is deleted after the specified time

## Quick Start

### Building from Source

```bash
make all                    # Build server and client binaries
./dist/server              # Start server (default: :9898)
./dist/client <url> <file> # Upload encrypted file
```

### Command-Line Client

```bash
# Upload a file (automatically encrypted with server's public key)
./dist/client https://keybin.example.com/abc123 myfile.txt

# Client exit codes:
# 0=success, 1=usage error, 2=file not found, 3=network error,
# 4=invalid server, 5=encryption error, 6=upload error, 99=unknown
```

## API Endpoints

- `GET /` - Upload page (submit public key)
- `POST /` - Create new key (returns redirect to `/<uuid>/`)
- `GET /<uuid>/` - Status page for a key
- `GET /<uuid>/key` - Download public key
- `POST /<uuid>/data` - Upload encrypted data file
- `GET /static/*` - Static assets
- `GET /metrics` - Prometheus metrics

## Design Decisions

1. **Public keys are immutable** - Once uploaded, a key cannot be updated for a given UUID
2. **Data files are mutable** - Files can be updated/replaced while the key is valid (enables corrections)
3. **Multiple key downloads allowed** - Prevents UX issues from temporary network failures, though theoretically enables timing attacks (low risk with UUIDs)
4. **Automatic expiration** - All data is deleted after the specified time period (1-30 days)

## Development

### Prerequisites

- Go 1.24+
- VSCode with Dev Containers extension (recommended)

### Dev Container Setup

```bash
# Open in VSCode
code .
# Cmd/Ctrl+Shift+P → "Dev Containers: Reopen in Container"
```

The dev container includes:

- Go toolchain and language server
- Node.js for web testing
- Python + Robot Framework for E2E tests
- All required extensions pre-configured

### Testing

```bash
make test           # Unit tests
make test-e2e       # End-to-end tests (56 tests including Go unit tests)
make lint           # Lint Go code
make lint-robot     # Lint Robot Framework tests
```

### Security & Vulnerability Scanning

Keybin includes integrated vulnerability scanning with [Grype](https://github.com/anchore/grype):

```bash
make vuln-scan              # Scan source code and dependencies (table output)
make vuln-scan-json         # Generate JSON vulnerability report  
```

**Vulnerability scanning features:**
- Scans Go dependencies for known CVEs
- Multiple output formats (table, JSON)
- Integrated into E2E test suite
- Automatic database updates
- Fails on medium or higher severity vulnerabilities

### Project Structure

- `cmd/` - Binary entry points (server, client, benchmark)
- `internal/` - Core packages (crypto, server, storage, client)
- `e2e_tests/` - Robot Framework E2E test suite

## Technology Stack

- **Backend**: Go with [templ](https://templ.guide/) templates
- **Crypto**: [ProtonMail/go-crypto](https://github.com/ProtonMail/go-crypto) (OpenPGP)
- **Metrics**: Prometheus client
- **Testing**: Go tests + Robot Framework with Browser library
- **Storage**: Filesystem (pluggable interface)

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Make your changes with tests
4. Run `make test test-e2e lint` to verify
5. Commit with clear messages
6. Push and open a Pull Request

## References

- OpenPGP Samples: https://www.ietf.org/archive/id/draft-bre-openpgp-samples-01.html
- Repository: https://github.com/madworx/keybin

## License

MIT License - see [LICENSE](LICENSE) file for details.
