*** Settings ***
Documentation     Shared keywords and utilities for test automation
Library    OperatingSystem
Library    Process
Library    RequestsLibrary


*** Variables ***
${_SERVER}    ${None}
# Each server gets an empty data directory, instead of the one used for development
${SERVER_DATA_DIR}    ${TEMPDIR}/keybin-e2e-data


*** Keywords ***
Make Target
    [Documentation]    Runs `make` with the given target and logs the output.
    [Arguments]    ${target}
    ${res}=    Run Process    make  ${target}
    Log Many   ${res}   ${res.rc}   ${res.stdout}   ${res.stderr}    level=DEBUG
    Should Be Equal As Integers    ${res.rc}    0

Start Server
    [Documentation]    Starts the server and sets the
    ...   server process to a suite variable.
    [Arguments]    ${coverage}=${True}    @{server_args}

    ${suite_basename}=    Get Suite Basename

    VAR    ${binary}    dist/server
    IF  ${coverage}
        VAR    ${binary}    ${binary}-coverage
        Create Directory    ${OUTPUT_DIR}/${suite_basename}-server.coverage.new
    END

    Make Target    ${binary}

    Remove Directory    ${SERVER_DATA_DIR}    recursive=True
    Create Directory    ${SERVER_DATA_DIR}

    # The tests read the metrics from the main listener
    ${process}=   Start Process   ${binary}   -debug\=true   -metrics.bind\=main
    ...    -storage.filesystem.baseDir\=${SERVER_DATA_DIR}   @{server_args}
    ...    env:GOCOVERDIR=${OUTPUT_DIR}/${suite_basename}-server.coverage.new
    ...    shell=True

    VAR    ${_SERVER}    ${process}  # noqa: VAR02

Stop Server
    [Documentation]    Stops the server process and generate old
    ...    style coverage file.
    POST    http://localhost:9898/debug/shutdown

    ${res}=    Wait For Process    ${_SERVER}    timeout=5s
    Log Many   ${res}   ${res.rc}   ${res.stdout}   ${res.stderr}
    Should Be Equal As Integers    ${res.rc}    0
    Remove Directory    ${SERVER_DATA_DIR}    recursive=True

Get Coverage Filename From Suite Source
    [Documentation]    Splits `${SUITE SOURCE}` into path and filename. Constructs a
    ...    path to the coverage file in `${OUTPUT DIR}`. Returns the coverage full file
    ...    path and the coverage filename separately.
    ${suite_base_name}=    Get Suite Basename
    ${cov_path}=    Join Path    ${OUTPUT DIR}    ${suite_base_name}.coverage
    RETURN    ${cov_path}    ${suite_base_name}.coverage

Get Suite Basename
    [Documentation]    Returns the basename of the suite source.
    ${_}    ${suite_filename}=    Split Path    ${SUITE SOURCE}
    ${suite_base_name}    ${_}=    Split Extension    ${suite_filename}
    RETURN    ${suite_base_name}

Generate Random Data For Payload Upload
    [Documentation]    Generates random data for payload upload
    ${res}=    Run Process
    ...    ./e2e_tests/resources/generate-random.bash 8M 64 3 > ${OUTPUT_DIR}/datafile
    ...    shell=True
    Log Many  ${res}   ${res.rc}   ${res.stdout}   ${res.stderr}
    Should Be Equal As Strings    ${res.rc}    0
    ${res}=    Run Process
    ...    sha256sum   ${OUTPUT_DIR}/datafile
    Should Be Equal As Strings    ${res.rc}    0
    RETURN    ${OUTPUT_DIR}/datafile   ${res.stdout.split(' ')[0]}

Merge New Style Coverage Files And Generate Aggregated Report
    [Documentation]    Merge new style coverage files and generate aggregated report
    ${suite_basename}=    Get Suite Basename
    ${covs}=     List Directories In Directory
    ...    path=${OUTPUT_DIR}
    ...    pattern=${suite_basename}*.coverage.new
    ${covsstr}=    Catenate    SEPARATOR=,    @{covs}
    ${res}=    Run Process    go
    ...    tool  covdata   textfmt  -i\=${covsstr}  -o\=${suite_basename}.coverage
    ...    cwd=${OUTPUT_DIR}
    Log Many  ${res}    ${res.stdout}    ${res.stderr}   ${res.rc}
    Should Be Equal As Integers    ${res.rc}    0

    Generate Coverage Report And Set Meta    ${suite_basename}

    @{dirs}=  List Directories In Directory  ${OUTPUT_DIR}    ${suite_basename}*.coverage.new
    FOR  ${dir}  IN  @{dirs}
        Remove Directory  ${OUTPUT_DIR}/${dir}  recursive=True
    END

Generate Coverage Report And Set Meta
    [Documentation]    Generate coverage report and set metadata
    [Arguments]    ${suite_basename}
    ${res}=    Run Process    go
    ...    tool  cover  -html  ${suite_basename}.coverage  -o  ${suite_basename}.coverage.html
    ...    cwd=${OUTPUT_DIR}
    Log Many  ${res}    ${res.stdout}    ${res.stderr}   ${res.rc}
    Should Be Equal As Integers    ${res.rc}    0

    ${res}=    Run Process    go
    ...    tool  cover  -func\=${suite_basename}.coverage  |
    ...    tail  -n1  |  awk  {print \\$3}
    ...    shell=True
    ...    cwd=${OUTPUT_DIR}
    Log Many   ${res}   ${res.rc}   ${res.stdout}   ${res.stderr}
    Should Be Equal As Integers    ${res.rc}    0

    Set Suite Metadata    Coverage   ${res.stdout}
    Set Suite Metadata    Coverage   [${suite_basename}.coverage.html|Report]    append=True
    Set Suite Metadata    Coverage   ([${suite_basename}.coverage|raw data])     append=True

Generate GIF From Asciinema
    [Documentation]    Generate animated GIF from asciinema
    [Arguments]    ${asciinema_file}    ${gif_output_file}
    ${res}=    Run Process
    ...    ./e2e_tests/resources/agg
    ...    --font-size   10
    ...    --rows        12
    ...    ${asciinema_file}
    ...    ${gif_output_file}
    ...    shell=True
    Log Many  ${res}    ${res.stdout}    ${res.stderr}   ${res.rc}
    Should Be Equal As Strings    ${res.rc}    0

Suite Teardown
    [Documentation]   Suite teardown
    Merge New Style Coverage Files And Generate Aggregated Report
    Log      message

Suite Setup
    [Documentation]    Suite setup
    ${suite_base_name}=    Get Suite Basename
    ${cov_path}=    Join Path    ${OUTPUT DIR}    ${suite_base_name}.coverage.new
    Create Directory    ${cov_path}
