*** Settings ***
Documentation       Run native unit tests for the golang code and serves to aggregate
...                 all test results into one report, also generating a coverage report.
...                 Each Go test appears as an individual Robot Framework test using go test -json.
...                 Tests are discovered dynamically at runtime using --prerunmodifier.

Resource            resources/resource.resource
Resource            resources/keywords.resource
Library             resources.GoTestListener.GoTestLibrary

Suite Setup         Setup Go Test Suite
Suite Teardown      Teardown Go Test Suite


*** Variables ***
${SUITE_COV_DIR}    ${EMPTY}


*** Test Cases ***
Placeholder - Will Be Replaced By Go Tests
    [Documentation]    This test is replaced by GoTestSuiteBuilder pre-run modifier
    [Tags]    placeholder
    Log    This should never run - tests are dynamically generated
    Fail    If you see this, the pre-run modifier did not work



*** Keywords ***
Setup Go Test Suite
    [Documentation]    Setup test suite - create coverage directory and configure library
    ${suite_basename}=    Get Suite Basename
    ${cov_dir}=    Set Variable    ${OUTPUT_DIR}/${suite_basename}_coverage
    Create Directory    ${cov_dir}
    VAR    ${SUITE_COV_DIR}=    ${cov_dir}    scope=SUITE
    Set Coverage Directory    ${cov_dir}

Execute All Go Tests
    [Documentation]    Execute all Go unit tests once with coverage collection
    ${lib}=    Get Library Instance    resources.GoTestListener.GoTestLibrary
    Call Method    ${lib}    execute_all_go_tests

Verify Go Test Result
    [Documentation]    Verify that a specific Go test passed (called by dynamically generated tests)
    [Arguments]    ${package}    ${go_test_name}
    ${lib}=    Get Library Instance    resources.GoTestListener.GoTestLibrary
    Call Method    ${lib}    verify_go_test_result    ${package}    ${go_test_name}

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
