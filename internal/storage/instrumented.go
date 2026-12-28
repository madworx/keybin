package storage

import (
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/madworx/keybin/internal/metrics"
)

// InstrumentedStorage wraps a StorageProvider with Prometheus metrics
type InstrumentedStorage struct {
	provider StorageProvider
}

// NewInstrumentedStorage creates a new instrumented storage wrapper
func NewInstrumentedStorage(provider StorageProvider) *InstrumentedStorage {
	return &InstrumentedStorage{
		provider: provider,
	}
}

func (s *InstrumentedStorage) StoreKey(uuid uuid.UUID, keyBytes []byte, ttl time.Duration) error {
	start := time.Now()
	err := s.provider.StoreKey(uuid, keyBytes, ttl)
	metrics.RecordStorageOperation("store_key", time.Since(start), err)

	if err == nil {
		metrics.KeySizeBytes.Observe(float64(len(keyBytes)))
		metrics.KeyExpirationDuration.Observe(ttl.Seconds())
		metrics.KeysStoredTotal.Inc()
	}

	return err
}

func (s *InstrumentedStorage) RetrieveKey(uuid uuid.UUID) ([]byte, time.Time, error) {
	start := time.Now()
	keyBytes, expires, err := s.provider.RetrieveKey(uuid)
	metrics.RecordStorageOperation("retrieve_key", time.Since(start), err)
	return keyBytes, expires, err
}

func (s *InstrumentedStorage) StoreData(uuid uuid.UUID, data io.Reader) error {
	start := time.Now()

	// Wrap the reader to count bytes
	counter := &byteCounter{reader: data}
	err := s.provider.StoreData(uuid, counter)

	metrics.RecordStorageOperation("store_data", time.Since(start), err)

	if err == nil {
		metrics.DataFileSizeBytes.Observe(float64(counter.count))
		metrics.DataFilesStoredTotal.Inc()
	}

	return err
}

func (s *InstrumentedStorage) RetrieveData(uuid uuid.UUID) (io.ReadCloser, int64, error) {
	start := time.Now()
	reader, length, err := s.provider.RetrieveData(uuid)
	metrics.RecordStorageOperation("retrieve_data", time.Since(start), err)
	return reader, length, err
}

func (s *InstrumentedStorage) Close() error {
	return s.provider.Close()
}

// byteCounter wraps an io.Reader to count bytes read
type byteCounter struct {
	reader io.Reader
	count  int64
}

func (bc *byteCounter) Read(p []byte) (int, error) {
	n, err := bc.reader.Read(p)
	bc.count += int64(n)
	return n, err
}

// Interface guard
var _ StorageProvider = (*InstrumentedStorage)(nil)
