*** Settings ***
Documentation       Summarize results of testing

Resource            resources/resource.resource
Resource            resources/keywords.resource


*** Test Cases ***
Summarize golang test coverage
    [Documentation]    Summarize golang testing code coverage

    ${suite_basename}=    Get Suite Basename

    ${res}=    Run Process    gocovmerge
    ...    *.coverage    >    ${suite_basename}.coverage
    ...    shell=True
    ...    cwd=${OUTPUT_DIR}
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    # Note: gocovmerge may print OVERLAP warnings to stderr but still succeeds
    # We check that the output file was created instead of checking return code
    File Should Not Be Empty    ${OUTPUT_DIR}/${suite_basename}.coverage

    Generate Coverage Report And Set Meta    ${suite_basename}

Collect Test Artifacts
    [Documentation]    Collect and display links to all test artifacts
    [Tags]    summary

    # Add overall coverage to summary
    Set Suite Metadata    📊 Total Coverage    [007_summary.coverage.html|View Report]
    Set Suite Metadata    📊 Total Coverage    ([007_summary.coverage|raw data])    append=True

    # Add web test artifacts
    Set Suite Metadata    🎬 Web Test Recording    [003_web.webm|Video]
    Set Suite Metadata    🎞️ Client Interaction    [003_web-client.gif|Animated GIF]
    Set Suite Metadata    📦 HTTP Archive    [003_web.har|HAR file]
