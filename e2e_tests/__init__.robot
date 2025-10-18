*** Settings ***
Documentation       E2E Tests
...
...                 This test suite performs end-to-end testing of the keybin application.

Resource            resources/keywords.resource

Suite Setup         Setup E2E Tests
Suite Teardown      Collect E2E Test Artifacts


*** Keywords ***
Setup E2E Tests
    [Documentation]    Initialize E2E test suite
    Log    Starting E2E test suite    level=INFO

Collect E2E Test Artifacts
    [Documentation]    Collect and display all test artifacts at top level

    # Overall coverage
    Set Suite Metadata    📊 Total Coverage    [007_summary.coverage.html|HTML Report]
    Set Suite Metadata    📊 Total Coverage    ([007_summary.coverage|raw data])    append=True

    # Web test artifacts
    Set Suite Metadata    🎬 Web Recording    [003_web.webm|Video]
    Set Suite Metadata    🎞️ Client Demo    [003_web-client.gif|Animated GIF]
    Set Suite Metadata    📦 HTTP Archive    [003_web.har|HAR File]
