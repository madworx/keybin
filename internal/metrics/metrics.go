package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// HTTP Metrics
	HTTPRequestDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "Duration of HTTP requests in seconds",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "endpoint", "status"},
	)

	HTTPRequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests",
		},
		[]string{"method", "endpoint", "status"},
	)

	// Storage Operation Metrics
	StorageOperationsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "storage_operations_total",
			Help: "Total number of storage operations",
		},
		[]string{"operation", "status"},
	)

	StorageOperationDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "storage_operation_duration_seconds",
			Help:    "Duration of storage operations in seconds",
			Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		},
		[]string{"operation"},
	)

	// Simple counters for keys and data files stored
	// These are monotonically increasing and never reset (except on restart)
	KeysStoredTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "keys_stored_total",
			Help: "Total number of keys successfully stored",
		},
	)

	DataFilesStoredTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "data_files_stored_total",
			Help: "Total number of data files successfully stored",
		},
	)

	// Business Metrics
	KeyExpirationDuration = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "key_expiration_duration_seconds",
			Help:    "Duration until key expiration when keys are created",
			Buckets: []float64{3600, 7200, 10800, 21600, 43200, 86400, 172800, 604800, 1814400}, // 1h to 3 weeks
		},
	)

	DataFileSizeBytes = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "data_file_size_bytes",
			Help:    "Size of uploaded data files in bytes",
			Buckets: prometheus.ExponentialBuckets(1024, 2, 20), // 1KB to ~1GB
		},
	)

	KeySizeBytes = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "key_size_bytes",
			Help:    "Size of uploaded public keys in bytes",
			Buckets: []float64{256, 512, 1024, 2048, 4096, 8192, 16384, 32768, 65536, 131072}, // 256B to 128KB
		},
	)

	// Cleanup Metrics
	CleanupRunsTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "cleanup_runs_total",
			Help: "Total number of cleanup operations executed",
		},
	)

	FilesCleanedTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "files_cleaned_total",
			Help: "Total number of expired files removed",
		},
		[]string{"type"}, // "key" or "data"
	)

	CleanupDuration = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "cleanup_duration_seconds",
			Help:    "Duration of cleanup operations in seconds",
			Buckets: []float64{.1, .25, .5, 1, 2.5, 5, 10, 30, 60},
		},
	)

	CleanupErrors = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "cleanup_errors_total",
			Help: "Total number of errors encountered during cleanup",
		},
	)
)

// Helper functions for tracking operations
func RecordStorageOperation(operation string, duration time.Duration, err error) {
	status := "success"
	if err != nil {
		status = "error"
	}
	StorageOperationsTotal.WithLabelValues(operation, status).Inc()
	StorageOperationDuration.WithLabelValues(operation).Observe(duration.Seconds())
}
