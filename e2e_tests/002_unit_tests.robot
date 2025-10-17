*** Settings ***
Documentation     Run native unit tests for the golang code and serves to aggregate
...               all test results into one report, also generating a coverage report.

Resource          resources/resource.resource
Resource          resources/keywords.resource


*** Test Cases ***
Unit tests
    [Documentation]    Execute golang unit tests
    ${cov_path}    ${_}=    Get Coverage Filename From Suite Source
    ${suite_basename}=    Get Suite Basename
    ${result}=    Run Process
    ...    go test ./... -v -covermode\=set -coverprofile\=${cov_path}
    ...    shell=True
    Log Many    ${result.stdout}    ${result.stderr}
    Should Be Equal As Integers    ${result.rc}    0
    Generate Coverage Report And Set Meta    ${suite_basename}

Build binaries
    [Documentation]    Build the application binaries
    Make Target   all
