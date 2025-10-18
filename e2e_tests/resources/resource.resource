*** Settings ***
Documentation     Common libraries and settings for test automation
Library           OperatingSystem
Library           Process
Library           String
Library           Browser  auto_closing_level=SUITE
Library           ${CURDIR}/PrometheusLibrary.py
