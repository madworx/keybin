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

# Install Grype vulnerability scanner (same version as in .devcontainer/Dockerfile and .github/workflows/ci.yml)
grype_version=v0.124.0
curl -sSfL "https://raw.githubusercontent.com/anchore/grype/${grype_version}/install.sh" | sudo sh -s -- -b /usr/local/bin "${grype_version}"

