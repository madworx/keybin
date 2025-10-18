*** Settings ***
Documentation     Run native unit tests for the golang code and serves to aggregate
...               all test results into one report, also generating a coverage report.
...               Each Go test appears as an individual Robot Framework test using go test -json.
...               Tests are discovered dynamically at runtime using --prerunmodifier.

Resource          resources/resource.resource
Resource          resources/keywords.resource
Library           resources.GoTestListener.GoTestLibrary

Suite Setup       Setup Go Test Suite
Suite Teardown    Teardown Go Test Suite


*** Variables ***
${SUITE_COV_DIR}  ${EMPTY}


*** Test Cases ***
Placeholder - Will Be Replaced By Go Tests
    [Documentation]    This test is replaced by GoTestSuiteBuilder pre-run modifier
    [Tags]    placeholder
    Log    This should never run - tests are dynamically generated
    Fail    If you see this, the pre-run modifier did not work


*** Keywords ***
Setup Go Test Suite
    [Documentation]    Setup test suite - create coverage directory
    ${suite_basename}=    Get Suite Basename
    ${cov_dir}=    Set Variable    ${OUTPUT_DIR}/${suite_basename}_coverage
    Create Directory    ${cov_dir}
    VAR    ${SUITE_COV_DIR}    ${cov_dir}    scope=SUITE
    Set Coverage Directory    ${cov_dir}

Execute All Go Tests
    [Documentation]    Execute all Go unit tests once with coverage collection
    # This calls the Python library method
    ${lib}=    Get Library Instance    resources.GoTestListener.GoTestLibrary
    Call Method    ${lib}    execute_all_go_tests

Verify Go Test Result
    [Documentation]    Verify that a specific Go test passed
    [Arguments]    ${package}    ${go_test_name}
    # This calls the Python library method
    ${lib}=    Get Library Instance    resources.GoTestListener.GoTestLibrary
    Call Method    ${lib}    verify_go_test_result    ${package}    ${go_test_name}

Run Individual Go Test
    [Documentation]    DEPRECATED: Get result for a single Go test (all tests run once on first call)
    [Arguments]    ${package}    ${go_test_name}

    # Get the test result from cached results (go test runs once for all tests)
    ${result}=    Run Single Go Test    ${package}    ${go_test_name}

    # Log the output
    Log    ${result}[output_text]
    Log    Test: ${result}[name]    level=INFO
    Log    Package: ${result}[package]    level=INFO
    Log    Status: ${result}[status]    level=INFO
    Log    Duration: ${result}[elapsed]s    level=INFO

    # Check if test passed
    Should Be Equal As Strings    ${result}[status]    pass
    ...    msg=Go test ${package}::${go_test_name} failed:\n${result}[output_text]

Teardown Go Test Suite
    [Documentation]    Copy coverage file for later aggregation
    ${suite_basename}=    Get Suite Basename

    # The coverage file was created during test execution
    ${coverage_file}=    Set Variable    ${SUITE_COV_DIR}/all_tests.coverage

    # Check if coverage file exists
    ${file_exists}=    Run Keyword And Return Status    File Should Exist    ${coverage_file}

    IF    ${file_exists}
        # Copy to output directory with proper name
        Copy File    ${coverage_file}    ${OUTPUT_DIR}/${suite_basename}.coverage
        Log    Coverage file saved to ${OUTPUT_DIR}/${suite_basename}.coverage    INFO
    ELSE
        Log    No coverage file found, skipping coverage report    WARN
    END
