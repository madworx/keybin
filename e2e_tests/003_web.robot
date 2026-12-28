*** Settings ***
Documentation       This test suite performs testing of the full flow.

Resource            resources/resource.resource
Resource            resources/keywords.resource

Suite Setup         Setup Suite
Suite Teardown      Teardown Suite


*** Variables ***
${DOWNLOADED_FILE}      ${None}
${DATAFILE_HASH}        ${None}
${_SUITE_VIDEO}         ${None}
# Fingerprint of the key in resources/openpgp-alice-public.pem
${ALICE_FINGERPRINT}    EB85BB5FA33A75E15E944E63F231550C4F47E38E


*** Test Cases ***
Build binaries
    [Documentation]    Build the application binaries
    [Tags]    build
    Make Target    all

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
    VAR    ${DATAFILE_HASH}=    ${datafile_hash}    scope=SUITE    # noqa: VAR05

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
    ${downloaded_file}=    Wait For    ${dl_promise}
    VAR    ${DOWNLOADED_FILE}=    ${downloaded_file}    scope=SUITE    # noqa: VAR05

Import Alice's Private PGP Key
    [Documentation]    Import Alice's private PGP key
    ${res}=    Run Process    gpg
    ...    --homedir    ${OUTPUT_DIR}/.gnupg
    ...    --import    e2e_tests/resources/openpgp-alice-private.pem
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    0

Dowloaded data should be able to be decrypted
    [Documentation]    Dowloaded data should be able to be decrypted
    ${res}=    Run Process    gpg
    ...    --decrypt
    ...    --homedir    ${OUTPUT_DIR}/.gnupg
    ...    --output    -
    ...    ${DOWNLOADED_FILE.saveAs}
    ...    |    sha256sum    -
    ...    shell=True
    Should Be Equal As Strings    ${res.rc}    0
    Should Be Equal As Strings    ${res.stdout.split(' ')[0]}    ${DATAFILE_HASH}

Only GET and POST should be allowed for root
    [Documentation]    Only GET and POST should be allowed for root
    PUT    http://localhost:9898    expected_status=405
    HEAD    http://localhost:9898    expected_status=405
    DELETE    http://localhost:9898    expected_status=405
    OPTIONS    http://localhost:9898    expected_status=405
    PATCH    http://localhost:9898    expected_status=405

Prometheus: Connect to metrics endpoint
    [Documentation]    Connect to the Prometheus metrics endpoint
    Connect To Prometheus    http://localhost:9898/metrics

Prometheus: Basic metrics validation
    [Documentation]    Verify basic Prometheus metrics structure
    ${metrics}=    Get Raw Metrics
    Should Contain    ${metrics}    HELP
    Should Contain    ${metrics}    TYPE

Prometheus: HTTP request metrics should be present
    [Documentation]    Verify HTTP request metrics are being collected
    Metric Should Exist    http_requests_total
    Metric Should Have Type    http_requests_total    counter
    Metric Should Have Label    http_requests_total    method
    Metric Should Have Label    http_requests_total    endpoint
    Metric Should Have Label    http_requests_total    status
    Metric Should Exist    http_request_duration_seconds
    Metric Should Have Type    http_request_duration_seconds    histogram

Prometheus: Storage operation metrics should be present
    [Documentation]    Verify storage operation metrics are being collected
    Metric Should Exist    storage_operations_total
    Metric Should Have Type    storage_operations_total    counter
    Metric Should Exist    storage_operation_duration_seconds
    Metric Should Have Type    storage_operation_duration_seconds    histogram
    # Verify we have successful store_key operations from earlier tests
    Counter Should Be Greater Than    storage_operations_total    0
    ...    labels={'operation': 'store_key', 'status': 'success'}

Prometheus: Keys and data files stored counters should increment
    [Documentation]    Verify keys_stored_total and data_files_stored_total counters
    Metric Should Exist    keys_stored_total
    Metric Should Have Type    keys_stored_total    counter
    Counter Should Be Greater Than    keys_stored_total    0
    Metric Should Exist    data_files_stored_total
    Metric Should Have Type    data_files_stored_total    counter
    Counter Should Be Greater Than    data_files_stored_total    0

Prometheus: Business metrics should be present
    [Documentation]    Verify business metrics (expiration, sizes) are present
    Metric Should Exist    key_expiration_duration_seconds
    Metric Should Have Type    key_expiration_duration_seconds    histogram
    Histogram Should Have Buckets    key_expiration_duration_seconds
    Histogram Should Have Samples    key_expiration_duration_seconds
    Metric Should Exist    key_size_bytes
    Metric Should Have Type    key_size_bytes    histogram
    Metric Should Exist    data_file_size_bytes
    Metric Should Have Type    data_file_size_bytes    histogram

Prometheus: Cleanup metrics should be present
    [Documentation]    Verify cleanup metrics exist
    Metric Should Exist    cleanup_runs_total
    Metric Should Have Type    cleanup_runs_total    counter
    Metric Should Exist    cleanup_duration_seconds
    Metric Should Have Type    cleanup_duration_seconds    histogram
    Metric Should Exist    cleanup_errors_total
    Metric Should Have Type    cleanup_errors_total    counter

Prometheus: HTTP status codes should be tracked
    [Documentation]    Verify different HTTP status codes are being tracked
    # Should have 200 responses from successful requests
    Counter Should Be Greater Than    http_requests_total    0
    ...    labels={'status': '200'}
    # Should have 405 responses from method not allowed tests
    Counter Should Be Greater Than    http_requests_total    0
    ...    labels={'status': '405'}

Prometheus: Endpoint normalization should work
    [Documentation]    Verify endpoints are normalized for cardinality control
    # Should have normalized endpoints (at least root and UUID paths)
    Metric Should Have Label Value    http_requests_total    endpoint    /
    Metric Should Have Label Value    http_requests_total    endpoint    /:uuid/
    # Should NOT have raw UUIDs in endpoint labels
    VAR    ${uuid_pattern}=    [0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}
    Label Value Should Not Match Pattern    http_requests_total    endpoint    ${uuid_pattern}

Prometheus: Validate exact HTTP request counts
    [Documentation]    Verify HTTP request counts match actual requests made during testing
    # At this point in the test suite we have made:
    # - Multiple GET requests (index page, status page, reload, download, method tests)
    # - 1 POST request (form submission with PGP key)
    # - 5 failed method attempts (PUT, HEAD, DELETE, OPTIONS, PATCH) via RequestsLibrary

    # Verify we have GET requests with 200 status (browser may cache some)
    Counter Should Be Greater Than    http_requests_total    0
    ...    labels={'method': 'GET', 'status': '200'}

    # Verify we have POST request with 200 status (form submission)
    Counter Should Be At Least    http_requests_total    1
    ...    labels={'method': 'POST', 'status': '200'}

    # Verify we have 405 status responses (method not allowed)
    # Each method (PUT, HEAD, DELETE, OPTIONS, PATCH) should have generated one
    ${put_405}=    Get Metric Value    http_requests_total
    ...    labels={'method': 'PUT', 'status': '405'}
    Should Be Equal As Numbers    ${put_405}    1

    ${head_405}=    Get Metric Value    http_requests_total
    ...    labels={'method': 'HEAD', 'status': '405'}
    Should Be Equal As Numbers    ${head_405}    1

    ${delete_405}=    Get Metric Value    http_requests_total
    ...    labels={'method': 'DELETE', 'status': '405'}
    Should Be Equal As Numbers    ${delete_405}    1

    ${options_405}=    Get Metric Value    http_requests_total
    ...    labels={'method': 'OPTIONS', 'status': '405'}
    Should Be Equal As Numbers    ${options_405}    1

    ${patch_405}=    Get Metric Value    http_requests_total
    ...    labels={'method': 'PATCH', 'status': '405'}
    Should Be Equal As Numbers    ${patch_405}    1

    # Verify total successful requests (200 status) - at least GET and POST
    Counter Should Be At Least    http_requests_total    1
    ...    labels={'status': '200'}

Prometheus: Validate storage operation counts
    [Documentation]    Verify storage operations match what we did in the test suite
    # We stored exactly 1 key and 1 data file
    ${store_key_count}=    Get Metric Value    storage_operations_total
    ...    labels={'operation': 'store_key', 'status': 'success'}
    Should Be Equal As Numbers    ${store_key_count}    1

    ${store_data_count}=    Get Metric Value    storage_operations_total
    ...    labels={'operation': 'store_data', 'status': 'success'}
    Should Be Equal As Numbers    ${store_data_count}    1

    # Verify counters match
    ${keys_stored}=    Get Metric Value    keys_stored_total
    Should Be Equal As Numbers    ${keys_stored}    1

    ${data_files_stored}=    Get Metric Value    data_files_stored_total
    Should Be Equal As Numbers    ${data_files_stored}    1

    # We retrieved the key at least once (when viewing status page)
    Counter Should Be At Least    storage_operations_total    1
    ...    labels={'operation': 'retrieve_key', 'status': 'success'}

    # We retrieved the data file when downloading
    Counter Should Be At Least    storage_operations_total    1
    ...    labels={'operation': 'retrieve_data', 'status': 'success'}

Prometheus: Validate uploaded byte sizes
    [Documentation]    Verify recorded byte sizes match what we uploaded
    # Alice's public key is 752 bytes
    # We need to check that the key_size_bytes histogram recorded a value around 752
    ${key_sum}=    Get Metric Value    key_size_bytes_sum
    # Allow small variance due to encoding/processing
    Should Be True    ${key_sum} >= 750
    Should Be True    ${key_sum} <= 800

    ${key_count}=    Get Metric Value    key_size_bytes_count
    Should Be Equal As Numbers    ${key_count}    1

Prometheus: Validate data file byte size
    [Documentation]    Verify data file size was recorded correctly
    # Data file: generated as 8MB * 64 = 536870912 bytes (512 MiB)
    # BUT: The file is generated with mostly zeros (skip factor 3 means 2/3 are zeros)
    # AND: It gets PGP encrypted which compresses zeros efficiently
    # So we just verify that:
    # 1. We recorded exactly one data file upload
    # 2. The size is substantial (> 100 MB) but less than unencrypted (< 512 MB)
    ${data_sum}=    Get Metric Value    data_file_size_bytes_sum
    ${data_count}=    Get Metric Value    data_file_size_bytes_count
    Should Be Equal As Numbers    ${data_count}    1

    # Encrypted/compressed size should be between 100MB and 512MB
    VAR    ${min_expected}=    ${100 * 1024 * 1024}
    VAR    ${max_expected}=    ${512 * 1024 * 1024}
    Should Be True    ${data_sum} >= ${min_expected}
    Should Be True    ${data_sum} <= ${max_expected}

Prometheus: Validate key expiration duration was recorded
    [Documentation]    Verify key expiration duration histogram has samples
    # We set expiration to "2 days from now" which is 172800 seconds
    ${expiration_count}=    Get Metric Value    key_expiration_duration_seconds_count
    Should Be Equal As Numbers    ${expiration_count}    1

    ${expiration_sum}=    Get Metric Value    key_expiration_duration_seconds_sum
    # Should be approximately 2 days (172800 seconds)
    # Allow some variance for processing time
    Should Be True    ${expiration_sum} >= 172700
    Should Be True    ${expiration_sum} <= 172900

Web: Console log should be Empty
    [Documentation]    Ensure web console log is empty
    ${log}=    Get Console Log    full=True
    Should Be Empty    ${log}


*** Keywords ***
Setup Suite
    [Documentation]    Setup web browser
    Suite Setup
    # Build everything before the video recording starts with the first page.
    # Otherwise the video shows an empty page for as long as the build takes.
    Make Target    all
    Make Target    dist/server-coverage
    Make Target    dist/client-coverage
    New Browser    firefox
    ${suite_basename}=    Get Suite Basename
    ${har}=    Create Dictionary    # noqa: DEPR06
    ...    path=${OUTPUT_DIR}/${suite_basename}.har
    ...    omitContent=True
    New Context    ignoreHTTPSErrors=True
    ...    viewport={"width": 640, "height":480}
    ...    recordHar=${har}
    ...    recordVideo={'dir': '${OUTPUT_DIR}'}
    ${page}=    New Page    about:blank
    Set Suite Variable    ${_SUITE_VIDEO}    ${page['video_path']}    # noqa: DEPR05,VAR05
    Set Browser Timeout    20

Teardown Suite
    [Documentation]    Teardown web browser

    Stop Server
    ${suite_basename}=    Get Suite Basename
    ${p}=    Join Path    ${_SUITE_VIDEO}    ..    ${suite_basename}.webm
    Move File    ${_SUITE_VIDEO}    ${p}
    Set Suite Metadata    Video recording    [${suite_basename}.webm|📹⏵]
    Set Suite Metadata    HTTP Archive Format    [${suite_basename}.har|Download HAR]
    Suite Teardown

Upload Using Client With Coverage
    [Documentation]    Upload using client with coverage
    [Arguments]    ${submit_url_base}    ${datafile}    ${suite_basename}
    Create Directory    ${OUTPUT_DIR}/${suite_basename}-client.coverage.new
    ${client_command}=    Catenate
    ...    ./dist/client-coverage
    ...    -url    ${submit_url_base}
    ...    -filename    ${datafile}
    ...    -fingerprint    ${ALICE_FINGERPRINT}
    ...    -compress
    ${res}=    Run Process    asciinema    rec    --overwrite    -c
    ...    ${client_command}
    ...    ${OUTPUT_DIR}/${suite_basename}-client.asciinema
    ...    env:GOCOVERDIR=${OUTPUT_DIR}/${suite_basename}-client.coverage.new
    ...    shell=True
    Log Many    ${res}    ${res.stdout}    ${res.stderr}    ${res.rc}
    Should Be Equal As Strings    ${res.rc}    0
