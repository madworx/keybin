package storage

import (
	"bytes"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
)

type DummyStorage struct{}

func NewDummyStorage() (*DummyStorage, error) {
	return &DummyStorage{}, nil
}

func (f *DummyStorage) StoreKey(uuid uuid.UUID, keyBytes []byte, ttl time.Duration) error {
	if ttl < 1 {
		return errors.New("ttl must be positive")
	}
	_ = uuid.String()
	_ = time.Now().Add(ttl)
	return nil
}

func (f *DummyStorage) RetrieveKey(uuid uuid.UUID) (data []byte, expires time.Time, err error) {
	_ = uuid.String()
	return []byte("dummyKey"), time.Now().Add(time.Minute), nil
}

func (f *DummyStorage) StoreData(uuid uuid.UUID, data io.Reader) error {
	_, _, err := f.RetrieveKey(uuid)
	if err != nil {
		return err
	}
	_ = uuid.String()
	_, err = io.ReadAll(data)
	return err
}

var (
	dummyData       []byte = []byte("dummyData")
	dummyDataLength int64  = int64(len(dummyData))
)

func (f *DummyStorage) RetrieveData(uuid uuid.UUID) (reader io.ReadCloser, length int64, err error) {
	b := io.NopCloser(bytes.NewReader(dummyData))
	return b, dummyDataLength, nil
}

func (f *DummyStorage) Close() error {
	return nil
}

// Interface guard
var _ StorageProvider = (*DummyStorage)(nil)
