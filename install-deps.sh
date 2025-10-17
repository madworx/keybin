#!/bin/sh

set -eE

go install github.com/a-h/templ/cmd/templ@latest
go install github.com/air-verse/air@latest
go install github.com/wadey/gocovmerge@latest

curl -s -C - -L https://github.com/asciinema/agg/releases/download/v1.4.3/agg-x86_64-unknown-linux-gnu -o e2e_tests/resources/agg
echo "4bca1d7fc211876f6f70d4b629bcf1c67cd4872925284ac30bf7d636be6a37ca e2e_tests/resources/agg" | sha256sum --quiet --check
chmod +x e2e_tests/resources/agg

