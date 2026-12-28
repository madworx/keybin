package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/madworx/keybin/internal/metrics"
)

type FileSystemStorage struct {
	baseDir       string
	ctx           context.Context
	cleanupCancel context.CancelFunc
}

func NewFileSystemStorage(baseDir string) (*FileSystemStorage, error) {
	if baseDir == "" {
		return nil, errors.New("baseDir cannot be empty")
	}
	if _, err := os.Stat(baseDir); os.IsNotExist(err) {
		return nil, errors.New("baseDir does not exist")
	}

	os.MkdirAll(baseDir, os.ModePerm)

	ctx, cleanupCancel := context.WithCancel(context.Background())
	go cleanupExpiredFiles(ctx, baseDir)

	return &FileSystemStorage{
		baseDir:       baseDir,
		ctx:           ctx,
		cleanupCancel: cleanupCancel,
	}, nil
}

func (f *FileSystemStorage) StoreKey(uuid uuid.UUID, keyBytes []byte, ttl time.Duration) error {
	if ttl < 1 {
		return errors.New("ttl must be positive")
	}

	uuidStr := uuid.String()
	dirPath := f.getDirPath(uuid)
	keyPath := filepath.Join(dirPath, uuidStr+".key")

	if _, err := os.Stat(keyPath); err == nil {
		return errors.New("key already set")
	}

	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return err
	}

	tempKeyPath := filepath.Join(dirPath, tempFilePrefix+uuidStr+".key")
	err := os.WriteFile(tempKeyPath, keyBytes, 0o600)
	if err != nil {
		return err
	}

	expiration := time.Now().Add(ttl)

	if err := os.Chtimes(tempKeyPath, expiration, expiration); err != nil {
		os.Remove(tempKeyPath) // Clean up if setting times fails
		return err
	}

	if err := os.Rename(tempKeyPath, keyPath); err != nil {
		os.Remove(tempKeyPath)
		return err
	}

	return nil
}

func (f *FileSystemStorage) RetrieveKey(uuid uuid.UUID) (data []byte, expires time.Time, err error) {
	uuidStr := uuid.String()
	dirPath := f.getDirPath(uuid)
	keyPath := filepath.Join(dirPath, uuidStr+".key")

	info, err := os.Stat(keyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, time.Time{}, ErrKeyNotFound
		}
		return nil, time.Time{}, errors.New("internal server error")
	}

	if time.Now().After(info.ModTime()) {
		return nil, time.Time{}, ErrKeyNotFound
	}

	data, err = os.ReadFile(keyPath)
	if err != nil {
		return nil, time.Time{}, err
	}

	return data, info.ModTime(), nil
}

func (f *FileSystemStorage) getDirPath(uuid uuid.UUID) string {
	uuidStr := uuid.String()
	return filepath.Join(f.baseDir, uuidStr[:3], uuidStr[3:6], uuidStr[6:8])
}

func (f *FileSystemStorage) StoreData(uuid uuid.UUID, data io.Reader) (err error) {
	// Validate that we have a corresponding, and valid key.
	_, keyExpires, err := f.RetrieveKey(uuid)
	if err != nil {
		return err
	}

	dirPath := f.getDirPath(uuid)
	uuidStr := uuid.String()
	dataFilePath := filepath.Join(dirPath, uuidStr)

	// Write to a temporary file and rename it into place, so that readers
	// never see a partial file and a failed upload leaves existing data intact.
	tempFile, err := os.CreateTemp(dirPath, tempFilePrefix+uuidStr+".data-*")
	if err != nil {
		return fmt.Errorf("failed to open data file for writing: %w", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		if err != nil {
			tempFile.Close()
			os.Remove(tempPath)
		}
	}()

	if _, err = io.Copy(tempFile, data); err != nil {
		return fmt.Errorf("failed to write data file: %w", err)
	}
	if err = tempFile.Close(); err != nil {
		return fmt.Errorf("failed to write data file: %w", err)
	}
	if err = os.Chtimes(tempPath, keyExpires, keyExpires); err != nil {
		return err
	}
	return os.Rename(tempPath, dataFilePath)
}

func (f *FileSystemStorage) RetrieveData(uuid uuid.UUID) (reader io.ReadCloser, length int64, err error) {
	dirPath := f.getDirPath(uuid)
	dataPath := filepath.Join(dirPath, uuid.String())

	file, err := os.Open(dataPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, ErrDataNotFound
		}
		return nil, 0, errors.New("internal server error")
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, errors.New("internal server error")
	}
	if time.Now().After(info.ModTime()) {
		file.Close()
		return nil, 0, ErrDataNotFound
	}
	return file, info.Size(), nil
}

// tempFilePrefix marks files that are still being written.
const tempFilePrefix = "."

// staleTempFileAge is how long after its modification time an abandoned
// temporary file (e.g. left behind by a crash) is removed.
const staleTempFileAge = 24 * time.Hour

// isExpired tells whether the cleanup job should remove a file. The
// modification time of a stored file is its expiration time. Temporary files
// are being written to, which keeps their modification time at "now", so they
// are only removed once they have been left untouched for a long time.
func isExpired(info os.FileInfo, now time.Time) bool {
	if strings.HasPrefix(info.Name(), tempFilePrefix) {
		return now.After(info.ModTime().Add(staleTempFileAge))
	}
	return now.After(info.ModTime())
}

func cleanupExpiredFiles(ctx context.Context, storageDir string) {
	ticker := time.NewTicker(13 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("Cleanup canceled via context")
			return
		case <-ticker.C:
			start := time.Now()
			fmt.Println("Running cleanup")
			metrics.CleanupRunsTotal.Inc()

			filesRemoved := 0
			err := filepath.Walk(storageDir, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					metrics.CleanupErrors.Inc()
					return err
				}
				if info.IsDir() {
					return nil
				}
				if isExpired(info, time.Now()) {
					if removeErr := os.Remove(path); removeErr == nil {
						filesRemoved++

						// Track which type of file was removed
						fileType := "data"
						if filepath.Ext(path) == ".key" {
							fileType = "key"
						}
						metrics.FilesCleanedTotal.WithLabelValues(fileType).Inc()
					} else {
						metrics.CleanupErrors.Inc()
					}
				}
				// TODO: Add empty directory pruning code as well
				return nil
			})
			if err != nil {
				metrics.CleanupErrors.Inc()
			}

			metrics.CleanupDuration.Observe(time.Since(start).Seconds())
			fmt.Printf("Cleanup completed: removed %d files in %v\n", filesRemoved, time.Since(start))
		}
	}
}

func (f *FileSystemStorage) Close() error {
	f.cleanupCancel()
	return nil
}

// Interface guard
var _ StorageProvider = (*FileSystemStorage)(nil)
