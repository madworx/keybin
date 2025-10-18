*** Settings ***
Documentation       Summarize results of testing

Resource            resources/resource.resource
Resource            resources/keywords.resource

Suite Teardown      Suite Teardown


*** Test Cases ***
Server: Start
    [Documentation]    Start server with dummy storage
    Start Server    coverage=False    server_args=-storage\=dummy

Use instrumented benchmark client to pre-heat the server
    [Documentation]    Use instrumented benchmark client to pre-heat the server
    ${suite_basename}=    Get Suite Basename
    Create Directory    ${OUTPUT_DIR}/${suite_basename}-benchmark.coverage.new

    Make Target    dist/benchmark-coverage
    ${res}=    Run Process    dist/benchmark-coverage
    ...    -url\=http://localhost:9898
    ...    -iterations\=100
    ...    -clients\=10
    ...    timeout=5s
    ...    env:GOCOVERDIR=${OUTPUT_DIR}/${suite_basename}-benchmark.coverage.new
    Log Many    ${res.rc}    ${res.stdout}    ${res.stderr}
    Should Be Equal As Integers    ${res.rc}    0

Server: Stop
    [Documentation]    Stop server
    Stop Server
