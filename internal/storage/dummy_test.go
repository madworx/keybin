package storage

import (
	"bytes"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDummyStorage_StoreKey(t *testing.T) {
	dummy, err := NewDummyStorage()
	if err != nil {
		t.Fatalf("NewDummyStorage() error = %v", err)
	}
	defer dummy.Close()

	testUUID := uuid.New()

	// Test with negative TTL (should fail)
	if err := dummy.StoreKey(testUUID, []byte("key"), -1); err == nil {
		t.Error("DummyStorage.StoreKey() with negative TTL should fail")
	}

	// Test with zero TTL (should fail)
	if err := dummy.StoreKey(testUUID, []byte("key"), 0); err == nil {
		t.Error("DummyStorage.StoreKey() with zero TTL should fail")
	}

	// Test with valid TTL (should succeed)
	if err := dummy.StoreKey(testUUID, []byte("key"), time.Hour); err != nil {
		t.Errorf("DummyStorage.StoreKey() error = %v, want nil", err)
	}

	// DummyStorage doesn't prevent duplicate keys (it's a dummy), so we just verify it accepts them
	if err := dummy.StoreKey(testUUID, []byte("key2"), time.Hour); err != nil {
		t.Errorf("DummyStorage.StoreKey() second call error = %v, want nil", err)
	}
}

func TestDummyStorage_RetrieveKey(t *testing.T) {
	dummy, err := NewDummyStorage()
	if err != nil {
		t.Fatalf("NewDummyStorage() error = %v", err)
	}
	defer dummy.Close()

	testUUID := uuid.New()

	// DummyStorage always returns dummy data, even for non-existent keys
	retrievedKey, expires, err := dummy.RetrieveKey(testUUID)
	if err != nil {
		t.Errorf("DummyStorage.RetrieveKey() error = %v, want nil", err)
	}

	if len(retrievedKey) == 0 {
		t.Error("DummyStorage.RetrieveKey() returned empty key")
	}

	if expires.Before(time.Now()) {
		t.Errorf("DummyStorage.RetrieveKey() expires = %v, should be in the future", expires)
	}
}

func TestDummyStorage_StoreData(t *testing.T) {
	dummy, err := NewDummyStorage()
	if err != nil {
		t.Fatalf("NewDummyStorage() error = %v", err)
	}
	defer dummy.Close()

	// First store a key so StoreData can succeed
	testUUID := uuid.New()
	keyData := []byte("encryption-key")
	if err := dummy.StoreKey(testUUID, keyData, time.Hour); err != nil {
		t.Fatalf("DummyStorage.StoreKey() error = %v", err)
	}

	testData := []byte("test data content")

	// Store data
	if err := dummy.StoreData(testUUID, bytes.NewReader(testData)); err != nil {
		t.Errorf("DummyStorage.StoreData() error = %v, want nil", err)
	}

	// Retrieve and verify - DummyStorage always returns dummy data, not real data
	reader, length, err := dummy.RetrieveData(testUUID)
	if err != nil {
		t.Errorf("DummyStorage.RetrieveData() error = %v, want nil", err)
	}

	if length <= 0 {
		t.Errorf("DummyStorage.RetrieveData() length = %v, want > 0", length)
	}

	gotData, err := io.ReadAll(reader)
	if err != nil {
		t.Errorf("Failed to read data: %v", err)
	}

	// Verify we got some data back (dummy data)
	if len(gotData) == 0 {
		t.Error("DummyStorage.RetrieveData() returned empty data")
	}
}

func TestDummyStorage_RetrieveData(t *testing.T) {
	dummy, err := NewDummyStorage()
	if err != nil {
		t.Fatalf("NewDummyStorage() error = %v", err)
	}
	defer dummy.Close()

	testUUID := uuid.New()

	// DummyStorage always returns dummy data, never errors
	reader, length, err := dummy.RetrieveData(testUUID)
	if err != nil {
		t.Errorf("DummyStorage.RetrieveData() error = %v, want nil", err)
	}

	if length <= 0 {
		t.Errorf("DummyStorage.RetrieveData() length = %v, want > 0", length)
	}

	gotData, err := io.ReadAll(reader)
	if err != nil {
		t.Errorf("Failed to read data: %v", err)
	}

	if len(gotData) == 0 {
		t.Error("DummyStorage.RetrieveData() returned empty data")
	}
}

func TestDummyStorage_Close(t *testing.T) {
	dummy, err := NewDummyStorage()
	if err != nil {
		t.Fatalf("NewDummyStorage() error = %v", err)
	}
	if err := dummy.Close(); err != nil {
		t.Errorf("DummyStorage.Close() error = %v, want nil", err)
	}
}

func TestDummyStorage_IntegrationFlow(t *testing.T) {
	dummy, err := NewDummyStorage()
	if err != nil {
		t.Fatalf("NewDummyStorage() error = %v", err)
	}
	defer dummy.Close()

	testUUID := uuid.New()
	keyData := []byte("encryption-key-data")
	ttl := 2 * time.Hour

	// Store key
	if err := dummy.StoreKey(testUUID, keyData, ttl); err != nil {
		t.Errorf("DummyStorage.StoreKey() error = %v, want nil", err)
	}

	// Retrieve key - DummyStorage returns dummy data, not real data
	retrievedKey, expires, err := dummy.RetrieveKey(testUUID)
	if err != nil {
		t.Errorf("DummyStorage.RetrieveKey() error = %v, want nil", err)
	}

	if len(retrievedKey) == 0 {
		t.Error("DummyStorage.RetrieveKey() returned empty key")
	}

	if expires.Before(time.Now()) {
		t.Errorf("DummyStorage.RetrieveKey() expires = %v, should be in the future", expires)
	}

	// Store data
	testData := []byte("large data content")
	if err := dummy.StoreData(testUUID, bytes.NewReader(testData)); err != nil {
		t.Errorf("DummyStorage.StoreData() error = %v, want nil", err)
	}

	// Retrieve data - DummyStorage returns dummy data
	reader, length, err := dummy.RetrieveData(testUUID)
	if err != nil {
		t.Errorf("DummyStorage.RetrieveData() error = %v, want nil", err)
	}

	if length <= 0 {
		t.Errorf("DummyStorage.RetrieveData() length = %v, want > 0", length)
	}

	gotData, err := io.ReadAll(reader)
	if err != nil {
		t.Errorf("Failed to read data: %v", err)
	}

	if len(gotData) == 0 {
		t.Error("DummyStorage.RetrieveData() returned empty data")
	}
}
