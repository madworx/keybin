package storage

import (
	"io"
	"time"

	"github.com/google/uuid"
)

type StorageProvider interface {
	// StoreKey stores a key identified by uuid with the given bytes and a time-to-live (ttl).
	// Returns an error if the storage operation fails.
	// Attempts to overwrite an existing key with the same uuid will fail.
	// Operation is atomic - entire key will be visible to RetrieveKey once the operation
	// completes or not available at all if it fails.
	StoreKey(uuid uuid.UUID, keyBytes []byte, ttl time.Duration) error

	// RetrieveKey retrieves the key identified by uuid.
	// Returns the key bytes, expiration time, and an error if the retrieval fails.
	RetrieveKey(uuid uuid.UUID) (keyBytes []byte, expires time.Time, err error)

	// StoreData stores data from an io.Reader under the specified uuid.
	// Returns an error if the storage operation fails.
	// Operation is atomic - entire data will be visible to RetrieveData once the operation
	// completes or not available at all if it fails.
	StoreData(uuid uuid.UUID, data io.Reader) error

	// RetrieveData retrieves the data identified by uuid.
	// Returns an io.Reader for the data, length of data, and an error if the retrieval fails.
	RetrieveData(uuid uuid.UUID) (data io.Reader, length int64, err error)

	// Close the storage provider.
	Close() error
}
