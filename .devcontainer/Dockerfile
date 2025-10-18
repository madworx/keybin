FROM mcr.microsoft.com/devcontainers/go:1.25

RUN curl -fsSL https://deb.nodesource.com/setup_21.x \
    | sudo bash - \
    && sudo apt-get install --assume-yes --no-install-recommends nodejs

RUN sudo apt-get update \
    && sudo apt-get install --assume-yes --no-install-recommends \
    python3-pip libmagick++-dev libgtk-3-0 libx11-xcb1 libasound2 \
    asciinema

# Install Grype vulnerability scanner
RUN curl -sSfL https://raw.githubusercontent.com/anchore/grype/main/install.sh | sh -s -- -b /usr/local/bin

ENV PIP_BREAK_SYSTEM_PACKAGES=1

COPY e2e_tests/resources/requirements.txt /tmp/
RUN sudo -E pip3 install -r /tmp/requirements.txt
RUN sudo rfbrowser init firefox
