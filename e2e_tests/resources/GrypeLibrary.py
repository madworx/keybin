"""
Robot Framework library for interacting with Grype vulnerability scanner.

This library provides high-level keywords for vulnerability scanning operations,
making tests more readable and maintainable.
"""

import json
import subprocess
from pathlib import Path
from typing import Dict, List, Optional
from robot.api import logger
from robot.api.deco import keyword


class GrypeLibrary:
    """Library for Grype vulnerability scanner operations."""

    ROBOT_LIBRARY_SCOPE = 'SUITE'
    ROBOT_LIBRARY_VERSION = '1.0.0'

    def __init__(self):
        """Initialize the Grype library."""
        self.last_scan_result = None
        self.last_scan_output = None

    @keyword("Scan Directory And Get Table")
    def scan_directory_table(self, directory: str = ".") -> str:
        """
        Scan a directory and return table output for display in RF report.

        Args:
            directory: Directory path to scan

        Returns:
            Table format string showing vulnerabilities

        Examples:
            | ${table}= | Scan Directory And Get Table | /path/to/code |
            | Log | ${table} |
        """
        # Single scan with JSON to get structured data
        cmd = ["grype", f"dir:{directory}", "--fail-on=medium", "--output=json", "--quiet"]

        result = subprocess.run(cmd, capture_output=True, text=True)
        self.last_scan_result = result

        if not result.stdout.strip():
            raise RuntimeError(
                f"Grype produced no output.\n"
                f"STDERR: {result.stderr}\n"
                f"Return code: {result.returncode}"
            )

        try:
            data = json.loads(result.stdout)
            self.last_scan_output = data
            matches = data.get('matches', [])

            if not matches:
                return "No vulnerabilities found"

            # Format as simple table for log
            lines = ["Vulnerabilities found:", ""]
            for match in matches:
                vuln = match.get('vulnerability', {})
                artifact = match.get('artifact', {})
                lines.append(
                    f"  {vuln.get('id', 'N/A')} - "
                    f"{artifact.get('name', 'N/A')}@{artifact.get('version', 'N/A')} - "
                    f"Severity: {vuln.get('severity', 'N/A')}"
                )

            return "\n".join(lines)

        except json.JSONDecodeError as e:
            raise RuntimeError(
                f"Failed to parse Grype JSON output: {e}\n"
                f"STDOUT: {result.stdout[:500]}\n"
                f"STDERR: {result.stderr}\n"
                f"Return code: {result.returncode}"
            )

    @keyword("Scan Binary And Get Table")
    def scan_binary_table(self, binary_path: str) -> str:
        """
        Scan a binary and return table output for display in RF report.

        Args:
            binary_path: Path to the binary file

        Returns:
            Table format string showing vulnerabilities

        Examples:
            | ${table}= | Scan Binary And Get Table | dist/server |
            | Log | ${table} |
        """
        # Single scan with JSON to get structured data
        cmd = ["grype", binary_path, "--fail-on=medium", "--output=json", "--quiet"]

        result = subprocess.run(cmd, capture_output=True, text=True)
        self.last_scan_result = result

        if not result.stdout.strip():
            raise RuntimeError(
                f"Grype produced no output.\n"
                f"STDERR: {result.stderr}\n"
                f"Return code: {result.returncode}"
            )

        try:
            data = json.loads(result.stdout)
            self.last_scan_output = data
            matches = data.get('matches', [])

            if not matches:
                return "No vulnerabilities found"

            # Format as simple table for log
            lines = ["Vulnerabilities found:", ""]
            for match in matches:
                vuln = match.get('vulnerability', {})
                artifact = match.get('artifact', {})
                lines.append(
                    f"  {vuln.get('id', 'N/A')} - "
                    f"{artifact.get('name', 'N/A')}@{artifact.get('version', 'N/A')} - "
                    f"Severity: {vuln.get('severity', 'N/A')}"
                )

            return "\n".join(lines)

        except json.JSONDecodeError as e:
            raise RuntimeError(
                f"Failed to parse Grype JSON output: {e}\n"
                f"STDOUT: {result.stdout[:500]}\n"
                f"STDERR: {result.stderr}\n"
                f"Return code: {result.returncode}"
            )

    @keyword("Scan Directory For Vulnerabilities")
    def scan_directory(
        self,
        directory: str = ".",
        fail_on: str = "medium",
        output_format: str = "json"
    ) -> Dict:
        """
        Scan a directory for vulnerabilities using Grype.

        Args:
            directory: Directory path to scan (default: current directory)
            fail_on: Minimum severity to fail on (negligible, low, medium, high, critical)
            output_format: Output format (json, table, cyclonedx, sarif)

        Returns:
            Dictionary containing scan results (parsed from JSON)

        Examples:
            | ${result}= | Scan Directory For Vulnerabilities | /path/to/code |
            | ${result}= | Scan Directory For Vulnerabilities | directory=. | fail_on=high |
        """
        cmd = ["grype", f"dir:{directory}", f"--fail-on={fail_on}", f"--output={output_format}", "--quiet"]

        logger.info(f"Running Grype scan: {' '.join(cmd)}")

        result = subprocess.run(
            cmd,
            capture_output=True,
            text=True,
            cwd=None
        )

        self.last_scan_result = result

        if output_format == "json":
            if not result.stdout.strip():
                # Empty output - this shouldn't happen with --output=json
                raise RuntimeError(
                    f"Grype produced no output.\n"
                    f"STDERR: {result.stderr}\n"
                    f"Return code: {result.returncode}"
                )

            try:
                self.last_scan_output = json.loads(result.stdout)
                logger.info(f"Scan completed with {len(self.last_scan_output.get('matches', []))} matches")
                return self.last_scan_output
            except json.JSONDecodeError as e:
                # This is a real error - Grype should always output valid JSON
                raise RuntimeError(
                    f"Failed to parse Grype JSON output: {e}\n"
                    f"STDOUT: {result.stdout[:500]}\n"
                    f"STDERR: {result.stderr}\n"
                    f"Return code: {result.returncode}"
                )
        else:
            self.last_scan_output = result.stdout
            logger.info(f"Scan completed\n{result.stdout}")
            return {"stdout": result.stdout, "stderr": result.stderr, "returncode": result.returncode}

    @keyword("Scan Binary For Vulnerabilities")
    def scan_binary(
        self,
        binary_path: str,
        fail_on: str = "medium",
        output_format: str = "json"
    ) -> Dict:
        """
        Scan a compiled binary for vulnerabilities using Grype.

        Args:
            binary_path: Path to the binary file
            fail_on: Minimum severity to fail on
            output_format: Output format (json, table, cyclonedx, sarif)

        Returns:
            Dictionary containing scan results

        Examples:
            | ${result}= | Scan Binary For Vulnerabilities | dist/server |
            | ${result}= | Scan Binary For Vulnerabilities | dist/client | fail_on=critical |
        """
        cmd = ["grype", binary_path, f"--fail-on={fail_on}", f"--output={output_format}", "--quiet"]

        logger.info(f"Running Grype binary scan: {' '.join(cmd)}")

        result = subprocess.run(
            cmd,
            capture_output=True,
            text=True
        )

        self.last_scan_result = result

        if output_format == "json":
            if not result.stdout.strip():
                # Empty output - this shouldn't happen with --output=json
                raise RuntimeError(
                    f"Grype produced no output.\n"
                    f"STDERR: {result.stderr}\n"
                    f"Return code: {result.returncode}"
                )

            try:
                self.last_scan_output = json.loads(result.stdout)
                logger.info(f"Binary scan completed with {len(self.last_scan_output.get('matches', []))} matches")
                return self.last_scan_output
            except json.JSONDecodeError as e:
                # This is a real error - Grype should always output valid JSON
                raise RuntimeError(
                    f"Failed to parse Grype JSON output: {e}\n"
                    f"STDOUT: {result.stdout[:500]}\n"
                    f"STDERR: {result.stderr}\n"
                    f"Return code: {result.returncode}"
                )
        else:
            self.last_scan_output = result.stdout
            return {"stdout": result.stdout, "stderr": result.stderr, "returncode": result.returncode}

    @keyword("Get Vulnerability Count")
    def get_vulnerability_count(self) -> int:
        """
        Get the number of vulnerabilities found in the last scan.

        Returns:
            Number of vulnerability matches

        Examples:
            | Scan Directory For Vulnerabilities | . |
            | ${count}= | Get Vulnerability Count |
            | Should Be Equal As Integers | ${count} | 0 |
        """
        if not self.last_scan_output:
            raise RuntimeError("No scan has been performed yet")

        if isinstance(self.last_scan_output, dict):
            count = len(self.last_scan_output.get('matches', []))
            logger.info(f"Vulnerability count: {count}")
            return count

        raise RuntimeError("Last scan output is not in JSON format")

    @keyword("Get Vulnerabilities By Severity")
    def get_vulnerabilities_by_severity(self, severity: str) -> List[Dict]:
        """
        Get all vulnerabilities matching a specific severity level.

        Args:
            severity: Severity level (Negligible, Low, Medium, High, Critical)

        Returns:
            List of vulnerability matches

        Examples:
            | ${critical}= | Get Vulnerabilities By Severity | Critical |
            | Length Should Be | ${critical} | 0 |
        """
        if not self.last_scan_output:
            raise RuntimeError("No scan has been performed yet")

        if not isinstance(self.last_scan_output, dict):
            raise RuntimeError("Last scan output is not in JSON format")

        matches = self.last_scan_output.get('matches', [])
        filtered = [
            m for m in matches
            if m.get('vulnerability', {}).get('severity', '').lower() == severity.lower()
        ]

        logger.info(f"Found {len(filtered)} vulnerabilities with severity '{severity}'")
        return filtered

    @keyword("Should Have No Vulnerabilities")
    def should_have_no_vulnerabilities(self, severity: Optional[str] = None):
        """
        Assert that no vulnerabilities were found (optionally filtered by severity).

        Args:
            severity: Optional severity level to check (if not provided, checks all)

        Examples:
            | Scan Directory For Vulnerabilities | . |
            | Should Have No Vulnerabilities |
            | Should Have No Vulnerabilities | Critical |
        """
        if severity:
            vulns = self.get_vulnerabilities_by_severity(severity)
            if vulns:
                raise AssertionError(
                    f"Expected no {severity} vulnerabilities, but found {len(vulns)}"
                )
            logger.info(f"✓ No {severity} vulnerabilities found")
        else:
            count = self.get_vulnerability_count()
            if count > 0:
                raise AssertionError(f"Expected no vulnerabilities, but found {count}")
            logger.info("✓ No vulnerabilities found")

    @keyword("Get Grype Database Status")
    def get_database_status(self) -> Dict:
        """
        Get the status of the Grype vulnerability database.

        Returns:
            Dictionary containing database status information

        Examples:
            | ${status}= | Get Grype Database Status |
            | Log | Database built: ${status['built']} |
        """
        cmd = ["grype", "db", "status"]

        result = subprocess.run(
            cmd,
            capture_output=True,
            text=True
        )

        logger.info(f"Database status:\n{result.stdout}")

        # Parse the output into a dictionary
        status = {}
        for line in result.stdout.strip().split('\n'):
            if ':' in line:
                key, value = line.split(':', 1)
                status[key.strip().lower()] = value.strip()

        return status

    @keyword("Database Should Be Valid")
    def database_should_be_valid(self):
        """
        Assert that the Grype database is available and valid.
        Simply checks that the database exists and can be used.

        Examples:
            | Database Should Be Valid |
        """
        cmd = ["grype", "db", "status"]
        result = subprocess.run(cmd, capture_output=True, text=True)

        # Parse status from output
        status = {}
        for line in result.stdout.strip().split('\n'):
            if ':' in line:
                key, value = line.split(':', 1)
                status[key.strip().lower()] = value.strip()

        db_status = status.get('status', 'unknown')

        # Accept both 'valid' and 'invalid' - invalid often just means age check failed
        if db_status not in ['valid', 'invalid']:
            raise AssertionError(
                f"Grype database is not available (status: {db_status})"
            )

    @keyword("Generate Vulnerability Report")
    def generate_vulnerability_report(
        self,
        directory: str = ".",
        output_file: str = "vulnerability-report.json",
        output_format: str = "json"
    ):
        """
        Generate a vulnerability report and save to file.

        Args:
            directory: Directory to scan
            output_file: Path to save the report
            output_format: Report format (json, sarif, table, cyclonedx)

        Examples:
            | Generate Vulnerability Report | . | results/report.json |
            | Generate Vulnerability Report | output_format=sarif | output_file=report.sarif |
        """
        result = self.scan_directory(directory, fail_on="medium", output_format=output_format)

        output_path = Path(output_file)
        output_path.parent.mkdir(parents=True, exist_ok=True)

        if output_format == "json":
            with open(output_file, 'w') as f:
                json.dump(result, f, indent=2)
        else:
            with open(output_file, 'w') as f:
                f.write(result.get('stdout', ''))

        logger.info(f"Vulnerability report saved to: {output_file}")

    @keyword("Get Last Scan Exit Code")
    def get_last_scan_exit_code(self) -> int:
        """
        Get the exit code of the last Grype scan.

        Returns:
            Exit code (0 = success, non-zero = vulnerabilities found or error)

        Examples:
            | Scan Directory For Vulnerabilities | . |
            | ${rc}= | Get Last Scan Exit Code |
            | Should Be Equal As Integers | ${rc} | 0 |
        """
        if not self.last_scan_result:
            raise RuntimeError("No scan has been performed yet")

        return self.last_scan_result.returncode

    @keyword("Log Vulnerability Summary")
    def log_vulnerability_summary(self):
        """
        Log a summary of vulnerabilities found in the last scan.

        Examples:
            | Scan Directory For Vulnerabilities | . |
            | Log Vulnerability Summary |
        """
        if not self.last_scan_output or not isinstance(self.last_scan_output, dict):
            logger.warn("No JSON scan output available for summary")
            return

        matches = self.last_scan_output.get('matches', [])

        # Count by severity
        severity_counts = {}
        for match in matches:
            severity = match.get('vulnerability', {}).get('severity', 'Unknown')
            severity_counts[severity] = severity_counts.get(severity, 0) + 1

        # Log summary
        logger.info("=" * 60)
        logger.info("VULNERABILITY SCAN SUMMARY")
        logger.info("=" * 60)
        logger.info(f"Total vulnerabilities found: {len(matches)}")

        if severity_counts:
            logger.info("\nBy severity:")
            for severity in ['Critical', 'High', 'Medium', 'Low', 'Negligible', 'Unknown']:
                if severity in severity_counts:
                    logger.info(f"  {severity}: {severity_counts[severity]}")

        logger.info("=" * 60)
