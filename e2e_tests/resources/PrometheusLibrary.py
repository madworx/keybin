"""
Robot Framework library for Prometheus metrics validation.

This library provides keywords for polling and validating Prometheus metrics
from an HTTP endpoint. It parses the Prometheus text exposition format and
provides assertion methods for common metric validation scenarios.
"""

import re
import time
from typing import Dict, List, Optional, Tuple, Any
from urllib.request import urlopen
from urllib.error import HTTPError, URLError


class PrometheusLibrary:
    """Robot Framework library for Prometheus metrics validation.

    This library connects to a Prometheus metrics endpoint and provides
    keywords for validating metrics, labels, and values.

    Example:
    | Connect To Prometheus | http://localhost:9898/metrics |
    | Metric Should Exist | http_requests_total |
    | Metric Should Have Label | http_requests_total | method |
    | Counter Should Be Greater Than | http_requests_total | 0 |
    """

    ROBOT_LIBRARY_SCOPE = 'SUITE'
    ROBOT_LIBRARY_VERSION = '1.0'

    def __init__(self):
        """Initialize the library."""
        self._metrics_url: Optional[str] = None
        self._raw_metrics: Optional[str] = None
        self._parsed_metrics: Dict[str, Any] = {}
        self._last_poll_time: float = 0

    def connect_to_prometheus(self, url: str) -> None:
        """Connect to a Prometheus metrics endpoint.

        Args:
            url: The URL of the Prometheus metrics endpoint (e.g., http://localhost:9898/metrics)

        Example:
        | Connect To Prometheus | http://localhost:9898/metrics |
        """
        self._metrics_url = url
        self.poll_metrics()

    def poll_metrics(self) -> str:
        """Poll the metrics endpoint and refresh the cached metrics.

        Returns:
            The raw metrics text

        Raises:
            Exception: If the metrics endpoint cannot be reached or returns an error

        Example:
        | Poll Metrics |
        """
        if not self._metrics_url:
            raise ValueError("Not connected to Prometheus. Call 'Connect To Prometheus' first.")

        try:
            with urlopen(self._metrics_url, timeout=5) as response:
                if response.status != 200:
                    raise Exception(f"Metrics endpoint returned status {response.status}")
                self._raw_metrics = response.read().decode('utf-8')
                self._last_poll_time = time.time()
                self._parse_metrics()
                return self._raw_metrics
        except HTTPError as e:
            raise Exception(f"HTTP error polling metrics: {e.code} {e.reason}")
        except URLError as e:
            raise Exception(f"URL error polling metrics: {e.reason}")
        except Exception as e:
            raise Exception(f"Error polling metrics: {str(e)}")

    def _parse_metrics(self) -> None:
        """Parse the Prometheus metrics text format into a structured dictionary."""
        if not self._raw_metrics:
            return

        self._parsed_metrics = {}
        current_metric = None
        current_help = None
        current_type = None

        for line in self._raw_metrics.split('\n'):
            line = line.strip()

            # Skip empty lines
            if not line:
                continue

            # Parse HELP lines
            if line.startswith('# HELP '):
                parts = line[7:].split(' ', 1)
                current_metric = parts[0]
                current_help = parts[1] if len(parts) > 1 else ''
                if current_metric not in self._parsed_metrics:
                    self._parsed_metrics[current_metric] = {
                        'help': current_help,
                        'type': None,
                        'samples': []
                    }
                else:
                    self._parsed_metrics[current_metric]['help'] = current_help

            # Parse TYPE lines
            elif line.startswith('# TYPE '):
                parts = line[7:].split(' ', 1)
                current_metric = parts[0]
                current_type = parts[1] if len(parts) > 1 else 'untyped'
                if current_metric not in self._parsed_metrics:
                    self._parsed_metrics[current_metric] = {
                        'help': None,
                        'type': current_type,
                        'samples': []
                    }
                else:
                    self._parsed_metrics[current_metric]['type'] = current_type

            # Skip other comment lines
            elif line.startswith('#'):
                continue

            # Parse metric samples
            else:
                self._parse_metric_sample(line)

    def _parse_metric_sample(self, line: str) -> None:
        """Parse a single metric sample line.

        Args:
            line: A line containing a metric sample (e.g., 'metric_name{label="value"} 123.45')
        """
        # Match: metric_name{labels} value [timestamp]
        # or:    metric_name value [timestamp]
        match = re.match(r'^([a-zA-Z_:][a-zA-Z0-9_:]*)((?:\{[^}]*\})?)?\s+([^\s]+)(?:\s+(\d+))?', line)
        if not match:
            return

        metric_name = match.group(1)
        labels_str = match.group(2) or ''
        value_str = match.group(3)
        timestamp_str = match.group(4)

        # Parse labels
        labels = {}
        if labels_str:
            labels_str = labels_str.strip('{}')
            # Match label="value" pairs
            for label_match in re.finditer(r'([a-zA-Z_][a-zA-Z0-9_]*)\s*=\s*"([^"]*)"', labels_str):
                labels[label_match.group(1)] = label_match.group(2)

        # Parse value
        try:
            value = float(value_str)
        except ValueError:
            value = value_str

        # Parse timestamp
        timestamp = None
        if timestamp_str:
            try:
                timestamp = int(timestamp_str)
            except ValueError:
                pass

        # Determine the base metric name
        # For histograms and summaries, strip _bucket, _sum, _count suffixes
        # For counters with _total suffix, keep both the full name and base name
        base_name = metric_name
        is_histogram_summary = False

        # Check for histogram/summary suffixes
        for suffix in ['_bucket', '_sum', '_count']:
            if metric_name.endswith(suffix):
                base_name = metric_name.rsplit(suffix, 1)[0]
                is_histogram_summary = True
                break

        # Store the sample under the actual metric name
        if metric_name not in self._parsed_metrics:
            self._parsed_metrics[metric_name] = {
                'help': None,
                'type': 'untyped',
                'samples': []
            }

        self._parsed_metrics[metric_name]['samples'].append({
            'metric': metric_name,
            'labels': labels,
            'value': value,
            'timestamp': timestamp
        })

        # Also store under base name for histogram/summary metrics
        if is_histogram_summary and base_name != metric_name:
            if base_name not in self._parsed_metrics:
                self._parsed_metrics[base_name] = {
                    'help': None,
                    'type': 'untyped',
                    'samples': []
                }

            self._parsed_metrics[base_name]['samples'].append({
                'metric': metric_name,
                'labels': labels,
                'value': value,
                'timestamp': timestamp
            })

    def get_raw_metrics(self) -> str:
        """Get the raw metrics text.

        Returns:
            The raw metrics text from the last poll

        Example:
        | ${metrics}= | Get Raw Metrics |
        """
        if self._raw_metrics is None:
            self.poll_metrics()
        return self._raw_metrics or ''

    def metric_should_exist(self, metric_name: str) -> None:
        """Assert that a metric exists.

        Args:
            metric_name: The name of the metric

        Raises:
            AssertionError: If the metric does not exist

        Example:
        | Metric Should Exist | http_requests_total |
        """
        if self._raw_metrics is None:
            self.poll_metrics()

        if metric_name not in self._parsed_metrics:
            raise AssertionError(f"Metric '{metric_name}' does not exist. Available metrics: {', '.join(sorted(self._parsed_metrics.keys()))}")

    def metric_should_not_exist(self, metric_name: str) -> None:
        """Assert that a metric does not exist.

        Args:
            metric_name: The name of the metric

        Raises:
            AssertionError: If the metric exists

        Example:
        | Metric Should Not Exist | deprecated_metric |
        """
        if self._raw_metrics is None:
            self.poll_metrics()

        if metric_name in self._parsed_metrics:
            raise AssertionError(f"Metric '{metric_name}' should not exist but was found")

    def metric_should_have_type(self, metric_name: str, expected_type: str) -> None:
        """Assert that a metric has the expected type.

        Args:
            metric_name: The name of the metric
            expected_type: The expected type (counter, gauge, histogram, summary, untyped)

        Raises:
            AssertionError: If the metric type doesn't match

        Example:
        | Metric Should Have Type | http_requests_total | counter |
        """
        self.metric_should_exist(metric_name)

        actual_type = self._parsed_metrics[metric_name]['type']
        if actual_type != expected_type:
            raise AssertionError(
                f"Metric '{metric_name}' has type '{actual_type}', expected '{expected_type}'"
            )

    def metric_should_have_label(self, metric_name: str, label_name: str) -> None:
        """Assert that a metric has samples with the specified label.

        Args:
            metric_name: The name of the metric
            label_name: The name of the label to check for

        Raises:
            AssertionError: If no samples have the specified label

        Example:
        | Metric Should Have Label | http_requests_total | method |
        """
        self.metric_should_exist(metric_name)

        samples = self._parsed_metrics[metric_name]['samples']
        if not samples:
            raise AssertionError(f"Metric '{metric_name}' has no samples")

        for sample in samples:
            if label_name in sample['labels']:
                return

        raise AssertionError(
            f"Metric '{metric_name}' has no samples with label '{label_name}'"
        )

    def metric_should_have_label_value(self, metric_name: str, label_name: str, label_value: str) -> None:
        """Assert that a metric has samples with the specified label and value.

        Args:
            metric_name: The name of the metric
            label_name: The name of the label
            label_value: The expected value of the label

        Raises:
            AssertionError: If no samples have the specified label value

        Example:
        | Metric Should Have Label Value | http_requests_total | method | GET |
        """
        self.metric_should_exist(metric_name)

        samples = self._parsed_metrics[metric_name]['samples']
        if not samples:
            raise AssertionError(f"Metric '{metric_name}' has no samples")

        for sample in samples:
            if sample['labels'].get(label_name) == label_value:
                return

        raise AssertionError(
            f"Metric '{metric_name}' has no samples with {label_name}=\"{label_value}\""
        )

    def get_metric_value(self, metric_name: str, labels: Optional[Dict[str, str]] = None) -> float:
        """Get the value of a metric, optionally filtered by labels.

        Args:
            metric_name: The name of the metric
            labels: Optional dictionary of label name/value pairs to filter by

        Returns:
            The metric value

        Raises:
            AssertionError: If the metric doesn't exist or no matching sample is found

        Example:
        | ${value}= | Get Metric Value | http_requests_total | labels={'method': 'GET', 'status': '200'} |
        """
        self.metric_should_exist(metric_name)

        samples = self._parsed_metrics[metric_name]['samples']
        if not samples:
            raise AssertionError(f"Metric '{metric_name}' has no samples")

        # If no labels specified, return the first sample value
        if labels is None:
            return float(samples[0]['value'])

        # Find sample matching all specified labels
        for sample in samples:
            if all(sample['labels'].get(k) == v for k, v in labels.items()):
                return float(sample['value'])

        raise AssertionError(
            f"Metric '{metric_name}' has no samples matching labels {labels}"
        )

    def counter_should_be_greater_than(self, metric_name: str, threshold: float,
                                       labels: Optional[Dict[str, str]] = None) -> None:
        """Assert that a counter metric value is greater than a threshold.

        Args:
            metric_name: The name of the counter metric
            threshold: The minimum value (exclusive)
            labels: Optional dictionary of label name/value pairs to filter by

        Raises:
            AssertionError: If the metric value is not greater than the threshold

        Example:
        | Counter Should Be Greater Than | http_requests_total | 0 |
        | Counter Should Be Greater Than | http_requests_total | 5 | labels={'method': 'POST'} |
        """
        value = self.get_metric_value(metric_name, labels)
        if value <= threshold:
            label_str = f" with labels {labels}" if labels else ""
            raise AssertionError(
                f"Metric '{metric_name}'{label_str} has value {value}, expected > {threshold}"
            )

    def counter_should_be_at_least(self, metric_name: str, threshold: float,
                                   labels: Optional[Dict[str, str]] = None) -> None:
        """Assert that a counter metric value is at least a threshold.

        Args:
            metric_name: The name of the counter metric
            threshold: The minimum value (inclusive)
            labels: Optional dictionary of label name/value pairs to filter by

        Raises:
            AssertionError: If the metric value is less than the threshold

        Example:
        | Counter Should Be At Least | http_requests_total | 1 |
        """
        value = self.get_metric_value(metric_name, labels)
        if value < threshold:
            label_str = f" with labels {labels}" if labels else ""
            raise AssertionError(
                f"Metric '{metric_name}'{label_str} has value {value}, expected >= {threshold}"
            )

    def gauge_should_equal(self, metric_name: str, expected_value: float,
                          labels: Optional[Dict[str, str]] = None) -> None:
        """Assert that a gauge metric equals an expected value.

        Args:
            metric_name: The name of the gauge metric
            expected_value: The expected value
            labels: Optional dictionary of label name/value pairs to filter by

        Raises:
            AssertionError: If the metric value doesn't match

        Example:
        | Gauge Should Equal | active_connections | 5 |
        """
        value = self.get_metric_value(metric_name, labels)
        if value != expected_value:
            label_str = f" with labels {labels}" if labels else ""
            raise AssertionError(
                f"Metric '{metric_name}'{label_str} has value {value}, expected {expected_value}"
            )

    def histogram_should_have_samples(self, metric_name: str, labels: Optional[Dict[str, str]] = None) -> None:
        """Assert that a histogram has recorded samples (count > 0).

        Args:
            metric_name: The name of the histogram metric
            labels: Optional dictionary of label name/value pairs to filter by

        Raises:
            AssertionError: If the histogram has no samples

        Example:
        | Histogram Should Have Samples | http_request_duration_seconds |
        """
        count_metric = f"{metric_name}_count"
        try:
            count = self.get_metric_value(count_metric, labels)
            if count <= 0:
                label_str = f" with labels {labels}" if labels else ""
                raise AssertionError(
                    f"Histogram '{metric_name}'{label_str} has {count} samples, expected > 0"
                )
        except AssertionError:
            # If _count doesn't exist, check for _bucket
            bucket_metric = f"{metric_name}_bucket"
            self.metric_should_exist(bucket_metric)

    def histogram_should_have_buckets(self, metric_name: str) -> None:
        """Assert that a histogram has bucket definitions.

        Args:
            metric_name: The name of the histogram metric

        Raises:
            AssertionError: If the histogram has no buckets

        Example:
        | Histogram Should Have Buckets | key_expiration_duration_seconds |
        """
        bucket_metric = f"{metric_name}_bucket"
        self.metric_should_exist(bucket_metric)

        samples = self._parsed_metrics[metric_name]['samples']
        bucket_samples = [s for s in samples if s['metric'] == bucket_metric]

        if not bucket_samples:
            raise AssertionError(f"Histogram '{metric_name}' has no bucket samples")

    def label_value_should_not_match_pattern(self, metric_name: str, label_name: str, pattern: str) -> None:
        """Assert that no samples have a label value matching the given regex pattern.

        Args:
            metric_name: The name of the metric
            label_name: The name of the label to check
            pattern: The regex pattern that should NOT match

        Raises:
            AssertionError: If any sample has a matching label value

        Example:
        | Label Value Should Not Match Pattern | http_requests_total | endpoint | [0-9a-f]{8}-[0-9a-f]{4} |
        """
        self.metric_should_exist(metric_name)

        samples = self._parsed_metrics[metric_name]['samples']
        regex = re.compile(pattern)

        for sample in samples:
            label_value = sample['labels'].get(label_name)
            if label_value and regex.search(label_value):
                raise AssertionError(
                    f"Metric '{metric_name}' has sample with {label_name}=\"{label_value}\" "
                    f"matching pattern '{pattern}'"
                )

    def get_all_metric_names(self) -> List[str]:
        """Get a list of all metric names.

        Returns:
            List of metric names

        Example:
        | @{metrics}= | Get All Metric Names |
        | Log List | ${metrics} |
        """
        if self._raw_metrics is None:
            self.poll_metrics()
        return sorted(self._parsed_metrics.keys())

    def log_metrics_summary(self) -> None:
        """Log a summary of all metrics to the Robot Framework log.

        Example:
        | Log Metrics Summary |
        """
        if self._raw_metrics is None:
            self.poll_metrics()

        from robot.api import logger

        logger.info(f"Total metrics: {len(self._parsed_metrics)}")
        logger.info(f"Last polled: {time.ctime(self._last_poll_time)}")

        for metric_name in sorted(self._parsed_metrics.keys()):
            metric = self._parsed_metrics[metric_name]
            metric_type = metric['type'] or 'untyped'
            sample_count = len(metric['samples'])
            logger.info(f"  {metric_name} ({metric_type}): {sample_count} samples")
