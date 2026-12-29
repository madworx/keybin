#!/bin/sh

set -eE

# Versions are pinned for reproducible builds; they need the Go version in .devcontainer/Dockerfile

# Keep the templ generator at the same version as the runtime library in go.mod
templ_version=$(go list -m -f '{{.Version}}' github.com/a-h/templ)
go install "github.com/a-h/templ/cmd/templ@${templ_version}"
go install github.com/air-verse/air@v1.68.0
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
go install mvdan.cc/gofumpt@v0.12.0

# gocovmerge has no go.mod, so "go install" would use the latest golang.org/x/tools.
# Build it from a temporary module instead, to be able to pin that dependency.
tmpdir=$(mktemp -d)
(
    cd "$tmpdir"
    go mod init tools
    go get github.com/wadey/gocovmerge@b5bfa59ec0ad golang.org/x/tools@v0.54.0
    go install github.com/wadey/gocovmerge
)
rm -rf "$tmpdir"

# Download to a temporary file, so that an existing (older) binary is replaced as a whole
curl -sSfL https://github.com/asciinema/agg/releases/download/v1.9.0/agg-x86_64-unknown-linux-gnu -o e2e_tests/resources/agg.download
echo "f111e315cd71056b116302342553dd765b7297579ed511f111d0cedb442aeda6 e2e_tests/resources/agg.download" | sha256sum --quiet --check
chmod +x e2e_tests/resources/agg.download
mv e2e_tests/resources/agg.download e2e_tests/resources/agg

# Grype vulnerability scanner: the dev container image already has it (same
# version and checksums as in .devcontainer/Dockerfile). Elsewhere, install
# the release archive after verifying its checksum.
grype_version=0.124.0
if ! grype version 2>/dev/null | grep -q "^Version: *${grype_version}\$"; then
    case "$(uname -m)" in
        x86_64) grype_arch=amd64; grype_sha256=eac3d7bfde660dcf286c32da3e470e1dd957fe5fe31bf4b32967587b35fb28fe ;;
        aarch64 | arm64) grype_arch=arm64; grype_sha256=aa47fcf12b17facbb55c7d620ce2eb819e2bc4a2fd3f1b5a67c416532cb5f145 ;;
        *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
    esac
    tmpdir=$(mktemp -d)
    curl -sSfL "https://github.com/anchore/grype/releases/download/v${grype_version}/grype_${grype_version}_linux_${grype_arch}.tar.gz" -o "$tmpdir/grype.tar.gz"
    echo "${grype_sha256}  $tmpdir/grype.tar.gz" | sha256sum --quiet --check
    tar -C "$tmpdir" -xzf "$tmpdir/grype.tar.gz" grype
    sudo install -m 0755 "$tmpdir/grype" /usr/local/bin/grype
    rm -rf "$tmpdir"
fi
