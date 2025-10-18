#!/bin/sh

set -eE

go install github.com/a-h/templ/cmd/templ@latest
go install github.com/air-verse/air@latest
go install github.com/wadey/gocovmerge@latest

curl -s -C - -L https://github.com/asciinema/agg/releases/download/v1.6.0/agg-x86_64-unknown-linux-gnu -o e2e_tests/resources/agg
echo "e160a1d18cd379c34f5797dfd791daba4cb2e0e91b0eb447ea1ebac5b53332ac e2e_tests/resources/agg" | sha256sum --quiet --check
chmod +x e2e_tests/resources/agg

# Install Grype vulnerability scanner
curl -sSfL https://raw.githubusercontent.com/anchore/grype/main/install.sh | sudo sh -s -- -b /usr/local/bin

