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
| `-ratelimit.requests` | `300` | Requests per minute allowed from a single client (`0` = no limit) |
| `-ratelimit.uploads` | `30` | Uploaded keys and data files per minute allowed from a single client (`0` = no limit) |
| `-http.trustedProxies` | `127.0.0.0/8,::1` | Addresses or networks (CIDR) of your reverse proxies, comma separated |
| `-ratelimit.uploadBytes` | `4GiB` | Total size of the data files a single client may upload per day (`0` = no limit) |
| `-metrics.bind` | `127.0.0.1:9899` | Address serving Prometheus metrics at `/metrics` (plain HTTP). `main` serves them on the main address, `off` turns them off |
| `-keys.tokenFile` | | File with an access token that is required to upload a public key. Can also be given in the environment variable `KEYBIN_KEY_TOKEN` |
| `-upload.maxSize` | `1GiB` | Maximum size of an uploaded data file, e.g. `500MB` (`0` = no limit) |
| `-upload.allowAnyData` | `false` | Accept data files that are not OpenPGP messages encrypted for the uploaded key |
| `-upload.allowOverwrite` | `false` | Allow the data file of a key to be replaced by a new upload |
| `-log.requests` | `true` | Log every request (client address, method, shortened path, status) |
| `-http.shutdownTimeout` | `30s` | Time to wait for transfers in progress when the server is stopped (SIGINT, SIGTERM) |
| `-storage` | `filesystem` | Storage provider (`filesystem` or `dummy`) |
| `-storage.maxTotalSize` | `10GiB` | Maximum total size of everything stored; uploads are rejected with 507 when full (`0` = no limit) |
| `-storage.filesystem.baseDir` | `./.data` | Directory for stored keys and data files (must exist) |
| `-debug` | `false` | Enable `/debug/` endpoints. Development only |

Uploaded keys must be a single ASCII armored OpenPGP public key that can be used
for encryption; anything else is rejected.

**Set an access token on any server that others can reach.** Without one,
anyone can upload keys and fill the storage with files that stay until they
expire, up to three weeks. With `-keys.tokenFile`, the upload page asks for
the token; give it to the people who are to receive files. Senders never need
it. The other limits only slow misuse down:

- A data file must be an OpenPGP message (binary or ASCII armored) encrypted
  for the uploaded key. Only the beginning of the file can be checked: what is
  inside is known only to the owner of the key.
- Each key gets one data file. Further uploads are rejected with `409 Conflict`,
  so that someone who gets hold of the link cannot replace the file.
- The storage quota counts whole 4 KiB blocks per file, as the file system does.

The request log holds the first eight characters of each UUID only, since the
UUID is all it takes to download a file.

Clients that exceed a rate limit get `429 Too Many Requests`. A client is an
IPv4 address or an IPv6 /64 network. **Behind a reverse proxy, the proxy must
be listed in `-http.trustedProxies`** (a proxy on the same host is by default),
and it must set the `X-Forwarded-For` header. Otherwise all requests appear to
come from the proxy, and all users share a single allowance.

Keybin is meant to run behind a reverse proxy that terminates TLS (unless
`-http.tls.*` is used), and limits request rates. Metrics are served on an
address of their own, which by default can only be reached from the same host.
With `-metrics.bind=main` they are served at `/metrics` on the main address:
then restrict access to that path in the proxy.

Never use `-debug` on a server that others can reach: its endpoints are
limited to local clients, and the clients of a reverse proxy on the same host
that does not set `X-Forwarded-For` look like local clients.

## API Endpoints

- `GET /` - Upload page (submit public key)
- `POST /` - Create new key (returns redirect to `/<uuid>/`). Form fields: `publicKey`, `duration`, and `token` if the server requires one
- `GET /<uuid>/` - Status page for a key, showing its fingerprint
- `GET /<uuid>/key` - Download public key
- `POST /<uuid>/data` - Upload encrypted data file (once per key)
- `GET /<uuid>/data` - Download encrypted data file
- `GET /metrics` - Prometheus metrics (on the address given by `-metrics.bind`)

## Design Decisions

1. **Public keys are immutable** - Once uploaded, a key cannot be updated for a given UUID
2. **Data files are write-once** - A key gets one file, so that nobody else with the link can replace it. For a correction, upload a new key (or run the server with `-upload.allowOverwrite`)
3. **Multiple key downloads allowed** - Prevents UX issues from temporary network failures, though theoretically enables timing attacks (low risk with UUIDs)
4. **Automatic expiration** - All data is deleted after the specified time period (3 hours to 3 weeks)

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
make fuzz                   # Fuzz the parser for uploaded PGP keys (FUZZTIME=10m for longer)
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

### Pinned Dependencies

Everything the build downloads is pinned, so updates are explicit changes:

| What | Where | How to update |
|------|-------|---------------|
| Go modules | `go.mod`, `go.sum` | `make upgrade-deps` |
| Go toolchain | `go.mod`, `.devcontainer/Dockerfile` (version + checksum) | Checksums at https://go.dev/dl/ |
| Python packages | `e2e_tests/resources/requirements.txt` (hashes) | Edit `requirements.in`, then run the `pip-compile` command at the top of that file |
| Node.js | `.devcontainer/Dockerfile` (version + checksum) | Checksums in `SHASUMS256.txt` of the release |
| Dev container base image | `.devcontainer/Dockerfile` (digest) | `docker buildx imagetools inspect <image>:<tag>` |
| Grype, agg | `install-deps.sh`, `.devcontainer/Dockerfile` (version + checksum) | Checksums in the checksums file of the release |
| govulncheck, staticcheck, gofumpt, air | `install-deps.sh` | Change the version (verified by the Go checksum database) |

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
