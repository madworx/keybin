FROM mcr.microsoft.com/devcontainers/go:1.27

RUN curl -fsSL https://deb.nodesource.com/setup_24.x \
    | sudo bash - \
    && sudo apt-get install --assume-yes --no-install-recommends nodejs

RUN sudo apt-get update \
    && sudo apt-get install --assume-yes --no-install-recommends \
    python3-pip python3-venv libmagick++-dev libgtk-3-0 libx11-xcb1 libasound2 \
    asciinema

# Install Grype vulnerability scanner
ARG GRYPE_VERSION=v0.124.0
RUN curl -sSfL "https://raw.githubusercontent.com/anchore/grype/${GRYPE_VERSION}/install.sh" | sh -s -- -b /usr/local/bin "${GRYPE_VERSION}"

# Use a virtualenv, since pip cannot upgrade Python packages installed by Debian
RUN python3 -m venv /opt/venv
ENV PATH="/opt/venv/bin:${PATH}"

COPY e2e_tests/resources/requirements.txt /tmp/
RUN pip install -r /tmp/requirements.txt
RUN rfbrowser init firefox

# Login shells reset PATH, so add the virtualenv there as well
RUN echo 'export PATH="/opt/venv/bin:${PATH}"' > /etc/profile.d/venv.sh

# Mount point for the volume in devcontainer.json. A new volume takes over the
# ownership of this directory; without it, the volume would belong to root.
RUN mkdir -p /home/vscode/.claude && chown vscode:vscode /home/vscode/.claude
