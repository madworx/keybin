*** Settings ***
Documentation     Summarize results of testing

Resource          resources/resource.resource
Resource          resources/keywords.resource


*** Test Cases ***
Summarize golang test coverage
    [Documentation]    Summarize golang testing code coverage

    ${suite_basename}=    Get Suite Basename

    ${res}=   Run Process   gocovmerge
    ...    *.coverage   >   ${suite_basename}.coverage
    ...    shell=True
    ...    cwd=${OUTPUT_DIR}
    Log Many  ${res}    ${res.stdout}    ${res.stderr}   ${res.rc}
    Should Be Equal As Strings    ${res.rc}    0

    Generate Coverage Report And Set Meta    ${suite_basename}
