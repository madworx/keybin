package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/madworx/keybin/internal/metrics"
)

type FileSystemStorage struct {
	baseDir       string
	ctx           context.Context
	cleanupCancel context.CancelFunc

	// maxTotalSize is the maximum number of bytes stored in total. Zero means no limit.
	maxTotalSize int64
	// mu guards usedSize, and the removal and replacement of stored files.
	mu sync.Mutex
	// usedSize is the number of bytes stored, including uploads in progress.
	usedSize int64
}

func NewFileSystemStorage(baseDir string) (*FileSystemStorage, error) {
	return NewFileSystemStorageWithQuota(baseDir, 0)
}

// NewFileSystemStorageWithQuota creates a storage that holds at most
// maxTotalSize bytes of keys and data files in total. Zero means no limit.
func NewFileSystemStorageWithQuota(baseDir string, maxTotalSize int64) (*FileSystemStorage, error) {
	if baseDir == "" {
		return nil, errors.New("baseDir cannot be empty")
	}
	if maxTotalSize < 0 {
		return nil, errors.New("maxTotalSize cannot be negative")
	}
	if _, err := os.Stat(baseDir); os.IsNotExist(err) {
		return nil, errors.New("baseDir does not exist")
	}

	os.MkdirAll(baseDir, os.ModePerm)

	ctx, cleanupCancel := context.WithCancel(context.Background())
	f := &FileSystemStorage{
		baseDir:       baseDir,
		ctx:           ctx,
		cleanupCancel: cleanupCancel,
		maxTotalSize:  maxTotalSize,
	}

	// Files that expired while the server was not running should not count
	// towards the quota.
	f.cleanupOnce()

	// Account for what is already stored.
	var usedSize int64
	err := filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			usedSize += info.Size()
		}
		return nil
	})
	if err != nil {
		cleanupCancel()
		return nil, fmt.Errorf("failed to read baseDir: %w", err)
	}
	f.usedSize = usedSize

	go f.cleanupExpiredFiles(ctx)

	return f, nil
}

// reserve accounts for size bytes about to be stored. It fails with
// ErrStorageFull if they do not fit within the quota.
func (f *FileSystemStorage) reserve(size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.maxTotalSize > 0 && f.usedSize+size > f.maxTotalSize {
		return ErrStorageFull
	}
	f.usedSize += size
	return nil
}

// release gives back size bytes that are no longer stored.
func (f *FileSystemStorage) release(size int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usedSize -= size
}

// UsedSize returns the number of bytes stored, including uploads in progress.
func (f *FileSystemStorage) UsedSize() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usedSize
}

// quotaReader reserves storage for everything read through it.
type quotaReader struct {
	reader   io.Reader
	storage  *FileSystemStorage
	reserved int64
}

func (r *quotaReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		if quotaErr := r.storage.reserve(int64(n)); quotaErr != nil {
			return 0, quotaErr
		}
		r.reserved += int64(n)
	}
	return n, err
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

	if err := f.reserve(int64(len(keyBytes))); err != nil {
		return err
	}
	stored := false
	defer func() {
		if !stored {
			f.release(int64(len(keyBytes)))
		}
	}()

	tempKeyPath := filepath.Join(dirPath, tempFilePrefix+uuidStr+".key")
	err := os.WriteFile(tempKeyPath, keyBytes, 0o600)
	if err != nil {
		os.Remove(tempKeyPath)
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

	stored = true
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
	quota := &quotaReader{reader: data, storage: f}
	defer func() {
		if err != nil {
			tempFile.Close()
			os.Remove(tempPath)
			f.release(quota.reserved)
		}
	}()

	if _, err = io.Copy(tempFile, quota); err != nil {
		return fmt.Errorf("failed to write data file: %w", err)
	}
	if err = tempFile.Close(); err != nil {
		return fmt.Errorf("failed to write data file: %w", err)
	}
	if err = os.Chtimes(tempPath, keyExpires, keyExpires); err != nil {
		return err
	}

	// Replace the previous data file, if any, and stop accounting for it.
	f.mu.Lock()
	defer f.mu.Unlock()
	var replacedSize int64
	if info, statErr := os.Stat(dataFilePath); statErr == nil {
		replacedSize = info.Size()
	}
	if err = os.Rename(tempPath, dataFilePath); err != nil {
		return err
	}
	f.usedSize -= replacedSize
	return nil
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

// removeExpired removes a file and stops accounting for it.
func (f *FileSystemStorage) removeExpired(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	f.usedSize -= info.Size()
	return nil
}

// storedFileName matches the names of the files this storage creates: keys
// ("<uuid>.key"), data files ("<uuid>") and their temporary files.
var storedFileName = regexp.MustCompile(
	`^(?:[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}(?:\.key)?|\.[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\.(?:key|data-[0-9]+))$`)

// cleanupOnce removes all expired files. Only files created by this storage
// are touched, so that pointing baseDir at the wrong directory cannot delete
// unrelated files.
func (f *FileSystemStorage) cleanupOnce() {
	start := time.Now()
	fmt.Println("Running cleanup")
	metrics.CleanupRunsTotal.Inc()

	filesRemoved := 0
	err := filepath.Walk(f.baseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			metrics.CleanupErrors.Inc()
			return err
		}
		if info.IsDir() || !storedFileName.MatchString(info.Name()) {
			return nil
		}
		if isExpired(info, time.Now()) {
			if removeErr := f.removeExpired(path); removeErr == nil {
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

func (f *FileSystemStorage) cleanupExpiredFiles(ctx context.Context) {
	ticker := time.NewTicker(13 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Println("Cleanup canceled via context")
			return
		case <-ticker.C:
			f.cleanupOnce()
		}
	}
}

func (f *FileSystemStorage) Close() error {
	f.cleanupCancel()
	return nil
}

// Interface guard
var _ StorageProvider = (*FileSystemStorage)(nil)
