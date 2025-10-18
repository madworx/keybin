*** Settings ***
Documentation       This test suite performs code linting for different languages.

Resource            resources/resource.resource
Resource            resources/keywords.resource


*** Test Cases ***
Lint go code
    [Documentation]    Lint go code using staticcheck
    Make Target    lint-go

Lint Robot Framework code
    [Documentation]    Lint Robot Framework code using robotframework-lint
    Make Target    lint-robot
