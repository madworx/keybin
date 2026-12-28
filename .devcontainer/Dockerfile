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
ARG NODE_VERSION=24.24.0
ARG NODE_SHA256_X64=e18f625c59096773a08eabc889e41a9b44a265478ca3ad36441b66f8216dde17
ARG NODE_SHA256_ARM64=1d72b6c0f94bed300f455af7a57c373b1b899cf6768c51176b336a200db5de31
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

# Install Grype vulnerability scanner
ARG GRYPE_VERSION=v0.124.0
RUN curl -sSfL "https://raw.githubusercontent.com/anchore/grype/${GRYPE_VERSION}/install.sh" | sh -s -- -b /usr/local/bin "${GRYPE_VERSION}"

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
