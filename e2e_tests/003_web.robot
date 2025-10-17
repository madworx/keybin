*** Settings ***
Documentation     This test suite performs testing of the full flow.

Resource          resources/resource.resource
Resource          resources/keywords.resource

Suite Setup       Setup Suite
Suite Teardown    Teardown Suite


*** Variables ***
${DOWNLOADED_FILE}    ${None}
${DATAFILE_HASH}      ${None}


*** Test Cases ***
Server: Start
    [Documentation]    Start web server
    Start Server

Browser: Go to index page
    [Documentation]    Get index page
    Go To    http://localhost:9898
    Take Screenshot

Browser: Submit Alice's PGP key
    [Documentation]    Submit Alice's PGP key
    ${publicKey}=    Get File    e2e_tests/resources/openpgp-alice-public.pem
    Fill Text    id=publicKey    ${publicKey}
    Select Options By    id=duration    label    2 days from now
    Click    id=submit

Browser: Ensure we landed on a status page
    [Documentation]    Ensure we landed on a status page and it's UUID based.
    Get Element    //p[contains(text(),'Your file is not yet ready for download.')]
    ${href}=    Get URL
    ${m}=    Get Regexp Matches
    ...    ${href}
    ...    /([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})/$
    ...    1
    Should Not Be Empty    ${m}

Client: Encrypt and upload data file
    [Documentation]    Encrypt and upload data file
    ${datafile}    ${datafile_hash}=    Generate Random Data For Payload Upload
    VAR   ${DATAFILE_HASH}    ${datafile_hash}    scope=SUITE  # noqa: VAR05

    ${suite_basename}=    Get Suite Basename
    ${submit_url_base}=    Get URL

    Make Target    dist/client-coverage
    Upload Using Client With Coverage    ${submit_url_base}    ${datafile}    ${suite_basename}
    Generate GIF From Asciinema
    ...    ${OUTPUT_DIR}/${suite_basename}-client.asciinema
    ...    ${OUTPUT_DIR}/${suite_basename}-client.gif
    Set Suite Metadata    Client Output    [${suite_basename}-client.gif|Animated GIF]
    Remove File    ${datafile}

Browser: Data should now be available for download by client
    [Documentation]    Data should now be available for download by client
    Reload
    Take Screenshot
    ${dl_promise}=    Promise To Wait For Download
    Click    //a[text()='Download file here']
    ${downloaded_file}=    Wait For  ${dl_promise}
    VAR    ${DOWNLOADED_FILE}    ${downloaded_file}    scope=SUITE  # noqa: VAR05

Import Alice's Private PGP Key
    [Documentation]    Import Alice's private PGP key
    ${res}=    Run Process         gpg
    ...    --homedir  ${OUTPUT_DIR}/.gnupg
    ...    --import   e2e_tests/resources/openpgp-alice-private.pem
    Log Many  ${res}    ${res.stdout}    ${res.stderr}   ${res.rc}
    Should Be Equal As Strings    ${res.rc}    0

Dowloaded data should be able to be decrypted
    [Documentation]    Dowloaded data should be able to be decrypted
    ${res}=    Run Process         gpg
    ...    --decrypt
    ...    --homedir  ${OUTPUT_DIR}/.gnupg
    ...    --output   -
    ...    ${DOWNLOADED_FILE.saveAs}
    ...    |  sha256sum  -
    ...    shell=True
    Should Be Equal As Strings    ${res.rc}    0
    Should Be Equal As Strings    ${res.stdout.split(' ')[0]}    ${DATAFILE_HASH}

Only GET and POST should be allowed for root
    [Documentation]    Only GET and POST should be allowed for root
    PUT        http://localhost:9898    expected_status=405
    HEAD       http://localhost:9898    expected_status=405
    DELETE     http://localhost:9898    expected_status=405
    OPTIONS    http://localhost:9898    expected_status=405
    PATCH      http://localhost:9898    expected_status=405

Web: Console log should be Empty
    [Documentation]    Ensure web console log is empty
    ${log}=    Get Console Log    full=True
    Should Be Empty    ${log}


*** Keywords ***
Setup Suite
    [Documentation]    Setup web browser
    Suite Setup
    New Browser    firefox
    ${suite_basename}=    Get Suite Basename
    ${har}=    Create Dictionary  # noqa: DEPR06
    ...    path=${OUTPUT_DIR}/${suite_basename}.har
    ...    omitContent=True
    New Context    ignoreHTTPSErrors=True
    ...    viewport={"width": 640, "height":480}
    ...    recordHar=${har}
    ...    recordVideo={'dir': '${OUTPUT_DIR}'}
    ${page}=    New Page    about:blank
    Set Suite Variable    $_suite_video     ${page['video_path']}  # noqa: DEPR05,VAR05
    Set Browser Timeout    20

Teardown Suite
    [Documentation]    Teardown web browser

    Stop Server
    ${suite_basename}=    Get Suite Basename
    ${p}=   Join Path    ${_suite_video}  ..  ${suite_basename}.webm
    Move File    ${_suite_video}    ${p}
    Set Suite Metadata    Video recording    [${suite_basename}.webm|📹⏵]
    Set Suite Metadata    HTTP Archive Format    [${suite_basename}.har|Download HAR]
    Suite Teardown

Upload Using Client With Coverage
    [Documentation]    Upload using client with coverage
    [Arguments]    ${submit_url_base}    ${datafile}    ${suite_basename}
    Create Directory         ${OUTPUT_DIR}/${suite_basename}-client.coverage.new
    ${res}=    Run Process    asciinema   rec  --overwrite   -c
    ...    ./dist/client-coverage -url ${submit_url_base} -filename ${datafile}
    ...    ${OUTPUT_DIR}/${suite_basename}-client.asciinema
    ...    env:GOCOVERDIR=${OUTPUT_DIR}/${suite_basename}-client.coverage.new
    ...    shell=True
    Log Many  ${res}    ${res.stdout}    ${res.stderr}   ${res.rc}
    Should Be Equal As Strings    ${res.rc}    0
