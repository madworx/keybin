*** Settings ***
Documentation       Client testing suite
...                 This test suite validates the keybin client error handling
...                 and argument validation without requiring a running server.

Resource            resources/resource.resource
Resource            resources/keywords.resource

Suite Setup         Suite Setup Client Tests
Suite Teardown      Suite Teardown Client Tests
Test Teardown       Test Teardown


*** Variables ***
${TEST_FILE}                ${OUTPUT_DIR}/test_upload.txt
${NONEXISTENT_FILE}         ${OUTPUT_DIR}/does_not_exist.txt
${INVALID_SERVER}           https://example.com
${INSECURE_SERVER}          http://example.com

# Exit codes (must match cmd/client/main.go)
${EXIT_USAGE_ERROR}         1
${EXIT_FILE_NOT_FOUND}      2
${EXIT_NETWORK_ERROR}       3
${EXIT_INVALID_SERVER}      4


*** Test Cases ***
Client: Fail when URL is missing
    [Documentation]    Test client fails with usage error when no URL is provided
    Create File    ${TEST_FILE}    Test content

    ${res}=    Run Client With Coverage
    ...    -filename    ${TEST_FILE}
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    ${EXIT_USAGE_ERROR}
    Should Contain    ${res.stdout}    Usage:

Client: Fail when filename is missing
    [Documentation]    Test client fails with usage error when no filename is provided
    ${res}=    Run Client With Coverage
    ...    -url    http://localhost:9898/some-uuid
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    ${EXIT_USAGE_ERROR}
    Should Contain    ${res.stdout}    Usage:

Client: Fail when file does not exist
    [Documentation]    Test client fails with file not found error when specified file doesn't exist
    ${res}=    Run Client With Coverage
    ...    -url    http://localhost:9898/some-uuid
    ...    -filename    ${NONEXISTENT_FILE}
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    ${EXIT_FILE_NOT_FOUND}
    Should Contain    ${res.stdout}    File does not exist

Client: Fail when connecting to non-keybin server
    [Documentation]    Test client fails with invalid server error when server is not a keybin server
    Create File    ${TEST_FILE}    Test content

    ${res}=    Run Client With Coverage
    ...    -url    ${INVALID_SERVER}
    ...    -filename    ${TEST_FILE}
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    ${EXIT_INVALID_SERVER}

Client: Refuse plain HTTP to a remote server
    [Documentation]    Test client refuses to fetch the key over unencrypted HTTP, unless it is the local machine
    Create File    ${TEST_FILE}    Test content

    ${res}=    Run Client With Coverage
    ...    -url    ${INSECURE_SERVER}
    ...    -filename    ${TEST_FILE}
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    ${EXIT_USAGE_ERROR}
    Should Contain    ${res.stdout}    refusing to use plain HTTP

Client: Fail when server is unreachable
    [Documentation]    Test client fails with network error when server cannot be reached
    Create File    ${TEST_FILE}    Test content

    ${res}=    Run Client With Coverage
    ...    -url    http://localhost:9999
    ...    -filename    ${TEST_FILE}
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    ${EXIT_NETWORK_ERROR}


*** Keywords ***
Suite Setup Client Tests
    [Documentation]    Setup suite - build client binary
    Suite Setup
    Make Target    dist/client-coverage

Suite Teardown Client Tests
    [Documentation]    Teardown suite and generate coverage
    Suite Teardown

Test Teardown
    [Documentation]    Clean up test files after each test
    Remove Files    ${TEST_FILE}

Run Client With Coverage
    [Documentation]    Run client with coverage collection
    [Arguments]    @{args}
    ${suite_basename}=    Get Suite Basename
    Create Directory    ${OUTPUT_DIR}/${suite_basename}-client.coverage.new

    ${res}=    Run Process    ./dist/client-coverage
    ...    @{args}
    ...    env:GOCOVERDIR=${OUTPUT_DIR}/${suite_basename}-client.coverage.new
    ...    shell=False

    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    RETURN    ${res}
