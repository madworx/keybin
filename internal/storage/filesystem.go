package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

	tempKeyPath := filepath.Join(dirPath, "."+uuidStr+".key")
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
			return nil, time.Time{}, errors.New("key not found or expired")
		}
		return nil, time.Time{}, errors.New("internal server error")
	}

	if time.Now().After(info.ModTime()) {
		return nil, time.Time{}, errors.New("key not found or expired")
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

func (f *FileSystemStorage) StoreData(uuid uuid.UUID, data io.Reader) error {
	// Validate that we have a corresponding, and valid key.
	_, keyExpires, err := f.RetrieveKey(uuid)
	if err != nil {
		return err
	}

	dirPath := f.getDirPath(uuid)
	uuidStr := uuid.String()
	dataFilePath := filepath.Join(dirPath, uuidStr)
	outFile, err := os.OpenFile(dataFilePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("failed to open data file for writing")
	}
	defer outFile.Close()

	_, err = io.Copy(outFile, data)
	if err != nil {
		return fmt.Errorf("failed to write data file")
	}

	return os.Chtimes(dataFilePath, keyExpires, keyExpires)
}

func (f *FileSystemStorage) RetrieveData(uuid uuid.UUID) (reader io.Reader, length int64, err error) {
	dirPath := f.getDirPath(uuid)
	dataPath := filepath.Join(dirPath, uuid.String())

	info, err := os.Stat(dataPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, errors.New("data not found or expired")
		}
		return nil, 0, errors.New("internal server error")
	}
	if time.Now().After(info.ModTime()) {
		return nil, 0, errors.New("data not found or expired")
	}
	file, err := os.Open(dataPath)
	return file, info.Size(), err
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
				if time.Now().After(info.ModTime()) {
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
