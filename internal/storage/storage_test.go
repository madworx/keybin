package storage

import (
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testStorage_RetrieveData(t *testing.T, storage StorageProvider) {
	type args struct {
		uuid uuid.UUID
	}
	tests := []struct {
		name    string
		args    args
		want    io.Reader
		wantLen int64
		wantErr bool
	}{
		// Data for expired key should fail
		// Missing key should fail.
		// Data should match.
		// Length should match uploaded.
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotLen, err := storage.RetrieveData(tt.args.uuid)
			if (err != nil) != tt.wantErr {
				t.Errorf("FileSystemStorage.RetrieveData() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FileSystemStorage.RetrieveData() = %v, want %v", got, tt.want)
			}
			if gotLen != tt.wantLen {
				t.Errorf("FileSystemStorage.RetrieveData() = %v, want %v", gotLen, tt.wantLen)
			}
		})
	}
}

func testStorage_RetrieveKey(t *testing.T, storage StorageProvider) {

	type args struct {
		uuid       uuid.UUID
		forceStore bool
		ttl        time.Duration
		keyData    []byte
		sleep      time.Duration
	}
	tests := []struct {
		name        string
		args        args
		wantData    []byte
		wantExpires time.Time
		wantErr     bool
	}{
		{ // Non-existant keys should be returned properly.
			name: "non-existant key",
			args: args{
				uuid: uuid.New(),
			},
			wantExpires: time.Time{},
			wantErr:     true,
		},
		{ // Existing keys should be returned properly.
			name: "existing key",
			args: args{
				keyData: []byte("key"),
				ttl:     time.Duration(time.Hour),
			},
			wantData:    []byte("key"),
			wantExpires: time.Now().Add(time.Hour),
			wantErr:     false,
		},
		// Expired keys should not be returned.
		{
			name: "expired key",
			args: args{
				keyData: []byte("key"),
				ttl:     time.Duration(time.Second),
				sleep:   3 * time.Second,
			},
			wantErr: true,
		},
	}

	staticUUID := uuid.New()
	if err := storage.StoreKey(staticUUID, []byte("foo"), time.Hour); err != nil {
		t.Errorf("storage.StoreKey() error = %v", err)
		return
	}
	if err := storage.StoreKey(staticUUID, []byte("foo"), time.Hour); err == nil {
		t.Errorf("storage.StoreKey() error = nil. (Expected error)")
		return
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.args.uuid == uuid.Nil || tt.args.forceStore {
				if !tt.args.forceStore {
					tt.args.uuid = uuid.New()
				}
				if err := storage.StoreKey(tt.args.uuid, tt.args.keyData, tt.args.ttl); err != nil {
					t.Errorf("storage.StoreKey() error = %v", err)
					return
				}
			}
			if tt.args.sleep > 0 {
				time.Sleep(tt.args.sleep)
			}
			gotData, gotExpires, err := storage.RetrieveKey(tt.args.uuid)
			if (err != nil) != tt.wantErr {
				t.Errorf("storage.RetrieveKey() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(gotData, tt.wantData) {
				t.Errorf("storage.RetrieveKey() gotData = %v, want %v", gotData, tt.wantData)
			}
			const expirationTolerance = 1 * time.Second
			expirationDiff := gotExpires.Sub(tt.wantExpires)
			if expirationDiff < -expirationTolerance || expirationDiff > expirationTolerance {
				t.Errorf("storage.RetrieveKey() gotExpires = %v, want %v within tolerance %v", gotExpires, tt.wantExpires, expirationTolerance)
			}
		})
	}
}

func testStorage_StoreKey(t *testing.T, storage StorageProvider) {
	testUUID := uuid.New()

	type args struct {
		uuid     uuid.UUID
		keyBytes []byte
		ttl      time.Duration
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "negative ttl should fail",
			args: args{
				uuid:     uuid.New(),
				keyBytes: []byte("key"),
				ttl:      -1,
			},
			wantErr: true,
		},
		{
			name: "zero ttl should fail",
			args: args{
				uuid:     testUUID,
				keyBytes: []byte("key"),
				ttl:      0,
			},
			wantErr: true,
		},
		{
			name: "key with data and valid ttl should work",
			args: args{
				uuid:     testUUID,
				keyBytes: []byte("key"),
				ttl:      time.Hour,
			},
			wantErr: false,
		},
		{
			name: "repeated attempts to update key should fail",
			args: args{
				uuid:     testUUID,
				keyBytes: []byte("key123"),
				ttl:      time.Hour,
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := storage.StoreKey(tt.args.uuid, tt.args.keyBytes, tt.args.ttl); (err != nil) != tt.wantErr {
				t.Errorf("storage.StoreKey() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
