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
./dist/client -url <url> -filename <file> -fingerprint <fingerprint>  # Upload encrypted file
```

### Command-Line Client

```bash
# Upload a file, encrypted with the public key stored at the URL
./dist/client -url https://keybin.example.com/<uuid>/ -filename myfile.txt \
    -fingerprint "EB85 BB5F A33A 75E1 5E94  4E63 F231 550C 4F47 E38E"

# Client exit codes:
# 0=success, 1=usage error, 2=file not found, 3=network error,
# 4=invalid server, 5=encryption error, 6=upload error,
# 7=recipient's key not verified, 99=unknown
```

The public key is downloaded from the server, so the server (or anyone able to
tamper with the connection) decides who can read the file. The client therefore:

- **Verifies the key.** Pass the fingerprint you got from the recipient (who can
  show it with `gpg --fingerprint`) using `-fingerprint`; the upload is aborted if
  it does not match. Without it, the client shows the fingerprint and asks for
  confirmation. `-yes` skips the question, and with it the protection.
- **Requires HTTPS**, except for `localhost`. `-allow-http` overrides this.
- **Does not compress** the file, since the size of compressed data reveals
  information about the content. `-compress` enables compression.

### Server Options

| Flag | Default | Description |
|------|---------|-------------|
| `-http.bind` | `:9898` | Address to listen on |
| `-http.tls.cert`, `-http.tls.key` | | Certificate and private key (PEM). Enables HTTPS |
| `-http.transferTimeout` | `1h` | Maximum duration of a data file upload or download (`0` = no limit) |
| `-upload.maxSize` | `1GiB` | Maximum size of an uploaded data file, e.g. `500MB` (`0` = no limit) |
| `-storage` | `filesystem` | Storage provider (`filesystem` or `dummy`) |
| `-storage.filesystem.baseDir` | `./.data` | Directory for stored keys and data files (must exist) |
| `-debug` | `false` | Enable `/debug/` endpoints. Development only |

Uploaded keys must be a single ASCII armored OpenPGP public key that can be used
for encryption; anything else is rejected.

Keybin is meant to run behind a reverse proxy that terminates TLS (unless
`-http.tls.*` is used), limits request rates, and restricts access to `/metrics`,
which is served on the same port as everything else.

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

- Go 1.27.5+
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
make lint-go        # Lint Go code
make lint-robot     # Lint Robot Framework tests
```

### Security & Vulnerability Scanning

Keybin includes integrated vulnerability scanning with [Grype](https://github.com/anchore/grype):

```bash
make vuln-check             # govulncheck: Go code, dependencies and Go standard library
make vuln-scan              # Scan source code and dependencies (table output)
make vuln-scan-json         # Generate JSON vulnerability report  
```

**Vulnerability scanning features:**
- Scans Go dependencies for known CVEs
- Multiple output formats (table, JSON)
- Integrated into E2E test suite
- Automatic database updates
- Fails on medium or higher severity vulnerabilities

A Grype scan of the source directory does not know which Go version the
binaries are built with. `make vuln-check` covers vulnerabilities in the Go
standard library, which are fixed by upgrading Go (see `go.mod`).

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
4. Run `make test test-e2e lint-go vuln-check` to verify
5. Commit with clear messages
6. Push and open a Pull Request

## References

- OpenPGP Samples: https://www.ietf.org/archive/id/draft-bre-openpgp-samples-01.html
- Repository: https://github.com/madworx/keybin

## License

MIT License - see [LICENSE](LICENSE) file for details.
