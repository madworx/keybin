package storage

import (
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
)

// Returned when a key or data file does not exist, or has expired.
var (
	ErrKeyNotFound  = errors.New("key not found or expired")
	ErrDataNotFound = errors.New("data not found or expired")
	// Returned when storing something would exceed the total storage capacity.
	ErrStorageFull = errors.New("storage is full")
	// Returned when there already is a data file, and it may not be replaced.
	ErrDataExists = errors.New("data already uploaded")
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
	// Returns a reader for the data, length of data, and an error if the retrieval fails.
	// The caller must close the returned reader.
	RetrieveData(uuid uuid.UUID) (data io.ReadCloser, length int64, err error)

	// Close the storage provider.
	Close() error
}
