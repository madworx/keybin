# The base image is pinned by digest. To update it, look up the current digest of the tag:
#   docker buildx imagetools inspect mcr.microsoft.com/devcontainers/go:1.27
FROM mcr.microsoft.com/devcontainers/go:1.27@sha256:74f45fc4c2abe0de9a9acdb4225ffb3e58e6b28f9af2e209afaa8920a3d3b623

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

RUN apt-get update \
    && apt-get install --assume-yes --no-install-recommends \
    python3-pip python3-venv libmagick++-dev libgtk-3-0 libx11-xcb1 libasound2 \
    asciinema xz-utils \
    && rm -rf /var/lib/apt/lists/*

# Go: the base image is not rebuilt for every Go patch release, so install the
# version required by go.mod. Checksums are found at https://go.dev/dl/
ARG GO_VERSION=1.27.5
ARG GO_SHA256_AMD64=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
ARG GO_SHA256_ARM64=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb
RUN if [ "$(go env GOVERSION)" != "go${GO_VERSION}" ]; then \
        arch="$(dpkg --print-architecture)" \
        && case "${arch}" in \
            amd64) sha256="${GO_SHA256_AMD64}" ;; \
            arm64) sha256="${GO_SHA256_ARM64}" ;; \
            *) echo "unsupported architecture: ${arch}" >&2; exit 1 ;; \
        esac \
        && curl -fsSL -o /tmp/go.tar.gz "https://go.dev/dl/go${GO_VERSION}.linux-${arch}.tar.gz" \
        && echo "${sha256}  /tmp/go.tar.gz" | sha256sum --check --quiet \
        && owner="$(stat -c '%U:%G' /usr/local/go)" \
        && rm -rf /usr/local/go \
        && tar -C /usr/local -xzf /tmp/go.tar.gz \
        && chown -R "${owner}" /usr/local/go \
        && chmod 2775 /usr/local/go \
        && rm /tmp/go.tar.gz; \
    fi \
    && go version

# Node.js (needed by the Robot Framework Browser library), from the official
# binaries. Checksums are found in https://nodejs.org/dist/v<version>/SHASUMS256.txt
ARG NODE_VERSION=26.15.1
ARG NODE_SHA256_X64=382e7f8a496c242fcfa2063d23d7904cb5b0629a6cb059e26548f047511e41ae
ARG NODE_SHA256_ARM64=47740c479c839dec174bfffccda8207540211c4d33031759fa168472f2fa6420
RUN arch="$(dpkg --print-architecture)" \
    && case "${arch}" in \
        amd64) node_arch=x64; sha256="${NODE_SHA256_X64}" ;; \
        arm64) node_arch=arm64; sha256="${NODE_SHA256_ARM64}" ;; \
        *) echo "unsupported architecture: ${arch}" >&2; exit 1 ;; \
    esac \
    && curl -fsSL -o /tmp/node.tar.xz "https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-${node_arch}.tar.xz" \
    && echo "${sha256}  /tmp/node.tar.xz" | sha256sum --check --quiet \
    && top="node-v${NODE_VERSION}-linux-${node_arch}" \
    && tar -C /usr/local -xJf /tmp/node.tar.xz --strip-components=1 --no-same-owner --anchored \
        --exclude="${top}/CHANGELOG.md" --exclude="${top}/LICENSE" --exclude="${top}/README.md" \
    && rm /tmp/node.tar.xz \
    && node --version && npm --version

# Grype vulnerability scanner, from the release archive. Checksums are found in
# https://github.com/anchore/grype/releases/download/v<version>/grype_<version>_checksums.txt
ARG GRYPE_VERSION=0.124.0
ARG GRYPE_SHA256_AMD64=eac3d7bfde660dcf286c32da3e470e1dd957fe5fe31bf4b32967587b35fb28fe
ARG GRYPE_SHA256_ARM64=aa47fcf12b17facbb55c7d620ce2eb819e2bc4a2fd3f1b5a67c416532cb5f145
RUN arch="$(dpkg --print-architecture)" \
    && case "${arch}" in \
        amd64) sha256="${GRYPE_SHA256_AMD64}" ;; \
        arm64) sha256="${GRYPE_SHA256_ARM64}" ;; \
        *) echo "unsupported architecture: ${arch}" >&2; exit 1 ;; \
    esac \
    && curl -fsSL -o /tmp/grype.tar.gz "https://github.com/anchore/grype/releases/download/v${GRYPE_VERSION}/grype_${GRYPE_VERSION}_linux_${arch}.tar.gz" \
    && echo "${sha256}  /tmp/grype.tar.gz" | sha256sum --check --quiet \
    && tar -C /usr/local/bin -xzf /tmp/grype.tar.gz --no-same-owner grype \
    && rm /tmp/grype.tar.gz \
    && grype version

# Use a virtualenv, since pip cannot upgrade Python packages installed by Debian
RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:${PATH}"

# requirements.txt pins all packages, with hashes (see requirements.in)
COPY e2e_tests/resources/requirements.txt /tmp/
RUN pip install --require-hashes -r /tmp/requirements.txt
RUN rfbrowser init firefox

# Login shells reset PATH, so add the virtualenv there as well
RUN echo 'export PATH="/opt/venv/bin:${PATH}"' > /etc/profile.d/venv.sh

# Mount point for the volume in devcontainer.json. A new volume takes over the
# ownership of this directory; without it, the volume would belong to root.
RUN mkdir -p /home/vscode/.claude && chown vscode:vscode /home/vscode/.claude
