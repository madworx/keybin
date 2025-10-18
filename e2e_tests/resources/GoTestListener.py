"""
Robot Framework library and pre-run modifier for dynamically discovering and running Go tests.
"""

import json
import os
import subprocess
from robot.api import SuiteVisitor, logger


class GoTestSuiteBuilder(SuiteVisitor):
    """
    Pre-run modifier that discovers Go tests and creates Robot Framework test cases.
    Usage: robot --prerunmodifier GoTestSuiteBuilder e2e_tests/002_unit_tests.robot
    """

    def __init__(self):
        self.suite_to_modify = '002_unit_tests'  # Only modify this suite

    def start_suite(self, suite):
        """Called when a test suite is encountered."""
        logger.info(f"GoTestSuiteBuilder: Checking suite '{suite.name}' with source '{suite.source}'")

        # Only modify the unit tests suite - check both source and name
        # This handles both running the file directly and as part of a suite
        is_unit_test_suite = (
            (suite.source and self.suite_to_modify in str(suite.source)) or
            (suite.name and self.suite_to_modify in suite.name.lower().replace(' ', '_'))
        )

        if is_unit_test_suite:
            logger.info(f"GoTestSuiteBuilder: Discovering Go tests for suite: {suite.name} (source: {suite.source})")

            # Get the module name to trim from package paths
            module_name = self._get_module_name()
            logger.info(f"GoTestSuiteBuilder: Module name: {module_name}")

            # Discover all Go tests
            go_tests = self._discover_go_tests()

            logger.info(f"GoTestSuiteBuilder: Found {len(go_tests)} Go tests")

            # Clear existing tests
            suite.tests.clear()

            # Group tests by package first
            tests_by_package = {}
            for pkg, test_name in go_tests:
                if pkg not in tests_by_package:
                    tests_by_package[pkg] = []
                tests_by_package[pkg].append(test_name)

            # Create a setup suite that runs all tests first
            setup_suite = suite.suites.create(
                name='Setup',
                doc='Execute all Go tests once'
            )
            setup_suite.resource.imports.library('resources.GoTestListener.GoTestLibrary')

            run_all_test = setup_suite.tests.create(
                name='Run All Go Tests',
                doc='Execute all Go unit tests once with coverage'
            )
            run_all_test.tags.add('golang')
            run_all_test.tags.add('setup')
            run_all_test.body.create_keyword(
                name='Execute All Go Tests'
            )

            # Create nested suites for each package
            for pkg in sorted(tests_by_package.keys()):
                # Trim the module name prefix from the package path
                pkg_path = pkg
                if module_name and pkg.startswith(module_name + '/'):
                    pkg_path = pkg[len(module_name) + 1:]  # +1 for the slash

                short_pkg = pkg.split('/')[-1]
                test_names = tests_by_package[pkg]

                # Create a child suite for this package
                pkg_suite = suite.suites.create(
                    name=f'Package: {pkg_path}',
                    doc=f'Unit tests for {pkg}'
                )

                # Import the library for the child suite
                pkg_suite.resource.imports.library('resources.GoTestListener.GoTestLibrary')

                # Create individual test cases for each Go test
                for test_name in sorted(test_names):
                    test_case = pkg_suite.tests.create(
                        name=test_name,
                        doc=f'Go test: {pkg}.{test_name}'
                    )
                    test_case.tags.add(short_pkg)
                    test_case.tags.add('unit')
                    test_case.tags.add('golang')

                    # Add keyword to verify this specific test result
                    test_case.body.create_keyword(
                        name='Verify Go Test Result',
                        args=[pkg, test_name]
                    )

            logger.info(f"GoTestSuiteBuilder: Created 1 test + {len(tests_by_package)} package suites with {len(go_tests)} total tests")

    def _get_module_name(self):
        """Get the Go module name from go.mod file."""
        try:
            result = subprocess.run(
                ['go', 'list', '-m'],
                capture_output=True,
                text=True,
                timeout=10,
                check=True
            )
            return result.stdout.strip()
        except Exception as e:
            logger.warning(f"Failed to get module name: {e}")
            return None

    def _discover_go_tests(self):
        """
        Discover all Go tests in the project.
        Returns list of (package, test_name) tuples.
        """
        tests = []

        try:
            # Get list of packages
            result = subprocess.run(
                ['go', 'list', './...'],
                capture_output=True,
                text=True,
                timeout=30,
                check=True
            )

            packages = [p.strip() for p in result.stdout.strip().split('\n') if p.strip()]

            # For each package, list tests
            for package in packages:
                pkg_result = subprocess.run(
                    ['go', 'test', package, '-list', '.'],
                    capture_output=True,
                    text=True,
                    timeout=30
                )

                if pkg_result.returncode == 0:
                    for line in pkg_result.stdout.split('\n'):
                        line = line.strip()
                        if line.startswith('Test'):
                            tests.append((package, line))

        except Exception as e:
            logger.error(f"Failed to discover Go tests: {e}")

        return tests


class GoTestLibrary:
    """
    Robot Framework library for running Go tests with JSON output.
    Runs all tests once and caches results for individual test lookups.
    Uses GLOBAL scope so all suites share the same instance and cached results.
    """
    ROBOT_LIBRARY_SCOPE = 'GLOBAL'

    def __init__(self):
        self.coverage_dir = None
        self.test_results = {}  # Cache of test results: {(package, test_name): result_dict}
        self.all_tests_run = False

    def set_coverage_directory(self, directory):
        """Set the directory where coverage files will be stored."""
        self.coverage_dir = directory
        logger.info(f"Coverage directory set to: {directory}")

    def execute_all_go_tests(self):
        """
        Execute all Go tests once and cache results.
        This should be called as a separate test case.
        """
        if self.all_tests_run:
            logger.info("All Go tests already executed, skipping re-execution")
            return

        self._run_all_go_tests()

        # Log summary
        total_tests = len(self.test_results)
        passed = sum(1 for r in self.test_results.values() if r['status'] == 'pass')
        failed = sum(1 for r in self.test_results.values() if r['status'] == 'fail')
        skipped = sum(1 for r in self.test_results.values() if r['status'] == 'skip')

        logger.info(f"Go tests completed: {passed} passed, {failed} failed, {skipped} skipped out of {total_tests} total")

        if failed > 0:
            raise AssertionError(f"{failed} Go test(s) failed")

    def _run_all_go_tests(self):
        """
        Run all Go tests once and parse the JSON output.
        Stores results in self.test_results cache.
        """
        if self.all_tests_run:
            return  # Already ran tests

        logger.info("Running all Go tests once with coverage...")

        # Build coverage command for all packages
        # -count=1 disables test caching to ensure fresh results
        cmd = ['go', 'test', '-count=1', '-json', '-v', '-covermode=set', './...']

        # If coverage directory is set, use a combined coverage file
        if self.coverage_dir:
            combined_coverage = os.path.join(self.coverage_dir, 'all_tests.coverage')
            cmd.append(f'-coverprofile={combined_coverage}')

        logger.info(f"Running: {' '.join(cmd)}")

        try:
            result = subprocess.run(
                cmd,
                capture_output=True,
                text=True,
                timeout=300  # 5 minutes timeout for all tests
            )

            # Parse JSON output
            events = []
            for line in result.stdout.split('\n'):
                if not line.strip():
                    continue
                try:
                    events.append(json.loads(line))
                except json.JSONDecodeError:
                    pass

            # Process events to build test results cache
            self._process_all_json_events(events)

            self.all_tests_run = True
            logger.info(f"Completed running all Go tests. Cached {len(self.test_results)} test results")

        except subprocess.TimeoutExpired:
            logger.error("Go test execution timed out after 5 minutes")
            self.all_tests_run = True
            raise
        except Exception as e:
            logger.error(f"Failed to run Go tests: {e}")
            self.all_tests_run = True
            raise

    def _process_all_json_events(self, events):
        """
        Process JSON events from go test -json output for all tests.
        Populates self.test_results cache.
        """
        # Track test data by (package, test_name)
        test_data_map = {}

        for event in events:
            action = event.get('Action')
            test_name = event.get('Test', '')
            package = event.get('Package', '')
            elapsed = event.get('Elapsed', 0)
            output = event.get('Output', '')

            # Skip package-level events (no Test field)
            if not test_name:
                continue

            key = (package, test_name)

            # Initialize test data if not exists
            if key not in test_data_map:
                test_data_map[key] = {
                    'package': package,
                    'name': test_name,
                    'status': 'unknown',
                    'elapsed': 0,
                    'output': []
                }

            test_data = test_data_map[key]

            if action == 'run':
                test_data['status'] = 'running'
            elif action == 'output':
                test_data['output'].append(output.rstrip())
            elif action == 'pass':
                test_data['status'] = 'pass'
                test_data['elapsed'] = elapsed
            elif action == 'fail':
                test_data['status'] = 'fail'
                test_data['elapsed'] = elapsed
            elif action == 'skip':
                test_data['status'] = 'skip'
                test_data['elapsed'] = elapsed

        # Convert output lists to strings and store in cache
        for key, data in test_data_map.items():
            data['output_text'] = '\n'.join(data['output'])
            self.test_results[key] = data

    def verify_go_test_result(self, package, test_name):
        """
        Verify result for a single Go test from cached results.
        Requires execute_all_go_tests to be called first.

        Args:
            package: The Go package path
            test_name: The test function name

        Raises:
            AssertionError if test failed or not found
        """
        # Ensure tests have been run
        if not self.all_tests_run:
            raise AssertionError("execute_all_go_tests must be called before verifying individual tests")

        # Look up cached result
        key = (package, test_name)
        result = self.test_results.get(key)

        if not result:
            raise AssertionError(f"Test {package}::{test_name} not found in test results")

        # Log the result
        logger.info(f"Test {package}::{test_name} - Status: {result['status']}, Elapsed: {result['elapsed']}s")

        # Log output if verbose
        if result['output_text']:
            logger.debug(f"Test output:\n{result['output_text']}")

        # Check status
        if result['status'] == 'fail':
            raise AssertionError(
                f"Go test {package}::{test_name} failed (took {result['elapsed']}s):\n{result['output_text']}"
            )
        elif result['status'] == 'skip':
            logger.warn(f"Test {package}::{test_name} was skipped")
        elif result['status'] != 'pass':
            raise AssertionError(
                f"Go test {package}::{test_name} has unexpected status: {result['status']}"
            )

    def run_single_go_test(self, package, test_name, coverage_file=None):
        """
        DEPRECATED: Get result for a single Go test from cached results.
        Use execute_all_go_tests followed by verify_go_test_result instead.

        Args:
            package: The Go package path
            test_name: The test function name
            coverage_file: Optional coverage file path (currently unused, coverage collected for all tests)

        Returns:
            Dictionary with test result including status, elapsed time, and output
        """
        # Run all tests once if not already done
        if not self.all_tests_run:
            self._run_all_go_tests()

        # Look up cached result
        key = (package, test_name)
        result = self.test_results.get(key)

        if result:
            logger.info(f"Test {package}::{test_name} - Status: {result['status']}, Elapsed: {result['elapsed']}s")
            return result
        else:
            # Test not found in results
            logger.warn(f"Test {package}::{test_name} not found in test results")
            return {
                'package': package,
                'name': test_name,
                'status': 'fail',
                'elapsed': 0,
                'output_text': f'Test {test_name} not found in package {package}',
            }
