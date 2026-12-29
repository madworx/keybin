package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func setupTempStore() (StorageProvider, func()) {
	td, err := os.MkdirTemp("", "test")
	if err != nil {
		panic(err)
	}
	fileSystemStore, err := NewFileSystemStorage(td)
	if err != nil {
		panic(err)
	}
	return fileSystemStore, func() { os.RemoveAll(td) }
}

func TestFileSystemStorage_StoreKey(t *testing.T) {
	fileSystemStore, cleanup := setupTempStore()
	defer cleanup()
	testStorage_StoreKey(t, fileSystemStore)
}

func TestFileSystemStorage_RetrieveKey(t *testing.T) {
	fileSystemStore, cleanup := setupTempStore()
	defer cleanup()
	testStorage_RetrieveKey(t, fileSystemStore)
}

func TestFileSystemStorage_StoreData(t *testing.T) {
	type fields struct {
		baseDir string
	}
	type args struct {
		uuid uuid.UUID
		data io.Reader
	}
	tests := []struct {
		name    string
		fields  fields
		args    args
		wantErr bool
	}{
		// TODO: Add test cases.
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &FileSystemStorage{
				baseDir: tt.fields.baseDir,
			}
			if err := f.StoreData(tt.args.uuid, tt.args.data); (err != nil) != tt.wantErr {
				t.Errorf("FileSystemStorage.StoreData() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestFileSystemStorage_RetrieveData(t *testing.T) {
	fileSystemStore, cleanup := setupTempStore()
	defer cleanup()
	testStorage_RetrieveData(t, fileSystemStore)
}

func TestFileSystemStorage_New(t *testing.T) {
	type args struct {
		baseDir string
	}
	tests := []struct {
		name    string
		args    args
		want    *FileSystemStorage
		wantErr bool
	}{
		{
			name: "baseDir cannot be empty",
			args: args{
				baseDir: "",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "baseDir does not exist",
			args: args{
				baseDir: "nonexistent",
			},
			want:    nil,
			wantErr: true,
		},
		{
			name: "baseDir exists should work",
			args: args{
				baseDir: ".",
			},
			want: &FileSystemStorage{
				baseDir: ".",
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NewFileSystemStorage(tt.args.baseDir)
			if err == nil {
				got.cleanupCancel = nil
				got.ctx = nil
				// Depends on the content of the directory
				got.usedSize = 0
			}
			if (err != nil) != tt.wantErr {
				t.Errorf("FileSystemStorage.New() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FileSystemStorage.New() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFileSystemStorage_getDirPath(t *testing.T) {
	u := uuid.New()
	type fields struct {
		baseDir string
	}
	type args struct {
		uuid uuid.UUID
	}
	tests := []struct {
		name   string
		fields fields
		args   args
		want   string
	}{
		{
			name: "cwd",
			fields: fields{
				baseDir: ".",
			},
			args: args{
				uuid: u,
			},
			want: u.String()[:3] + "/" + u.String()[3:6] + "/" + u.String()[6:8],
		},
		{
			name: "absolute",
			fields: fields{
				baseDir: "/opt/data",
			},
			args: args{
				uuid: u,
			},
			want: "/opt/data/" + u.String()[:3] + "/" + u.String()[3:6] + "/" + u.String()[6:8],
		},
		{
			name: "relative",
			fields: fields{
				baseDir: "../../../",
			},
			args: args{
				uuid: u,
			},
			want: "../../../" + u.String()[:3] + "/" + u.String()[3:6] + "/" + u.String()[6:8],
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &FileSystemStorage{
				baseDir: tt.fields.baseDir,
			}
			if got := f.getDirPath(tt.args.uuid); got != tt.want {
				t.Errorf("FileSystemStorage.getDirPath() = %v, want %v", got, tt.want)
			}
		})
	}
}

type failingReader struct{ data io.Reader }

func (r *failingReader) Read(p []byte) (int, error) {
	if n, err := r.data.Read(p); err != io.EOF {
		return n, err
	}
	return 0, io.ErrUnexpectedEOF
}

// A failed upload must neither replace nor damage previously stored data.
func TestFileSystemStorage_StoreDataIsAtomic(t *testing.T) {
	baseDir := t.TempDir()
	store, err := NewFileSystemStorage(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	id := uuid.New()
	if err := store.StoreData(id, strings.NewReader("data")); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("StoreData() without key: error = %v, want ErrKeyNotFound", err)
	}
	if err := store.StoreKey(id, []byte("key"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreData(id, strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreData(id, &failingReader{strings.NewReader("partial")}); err == nil {
		t.Error("StoreData() with failing reader: expected error")
	}

	data, length, err := store.RetrieveData(id)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	content, _ := io.ReadAll(data)
	if string(content) != "first" || length != 5 {
		t.Errorf("RetrieveData() = %q (length %d), want %q", content, length, "first")
	}

	filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasPrefix(info.Name(), tempFilePrefix) {
			t.Errorf("temporary file left behind: %s", path)
		}
		return nil
	})
}

func TestIsExpired(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	tests := []struct {
		name    string
		modTime time.Time
		want    bool
	}{
		{"stored", now.Add(time.Hour), false},
		{"expired", now.Add(-time.Minute), true},
		// Files being written have a modification time of "now".
		{".upload-in-progress", now.Add(-time.Minute), false},
		{".abandoned", now.Add(-2 * staleTempFileAge), true},
	}
	for _, tt := range tests {
		path := filepath.Join(dir, tt.name)
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, tt.modTime, tt.modTime); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := isExpired(info, now); got != tt.want {
			t.Errorf("isExpired(%s) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestFileSystemStorage_Quota(t *testing.T) {
	baseDir := t.TempDir()
	store, err := NewFileSystemStorageWithQuota(baseDir, 2*blockSize)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	id := uuid.New()
	if err := store.StoreKey(id, []byte("0123456789"), time.Hour); err != nil {
		t.Fatal(err)
	}
	// A file is accounted as whole blocks, so two keys and a data file do not fit.
	if err := store.StoreKey(uuid.New(), make([]byte, blockSize+1), time.Hour); !errors.Is(err, ErrStorageFull) {
		t.Errorf("StoreKey() over quota: error = %v, want ErrStorageFull", err)
	}

	if err := store.StoreData(id, strings.NewReader("0123456789")); err != nil {
		t.Fatalf("StoreData() within quota: %v", err)
	}
	// The storage is full, so replacing the data fails and keeps the old data.
	if err := store.StoreData(id, strings.NewReader("abc")); !errors.Is(err, ErrStorageFull) {
		t.Errorf("StoreData() over quota: error = %v, want ErrStorageFull", err)
	}
	if got := store.UsedSize(); got != 2*blockSize {
		t.Errorf("UsedSize() after rejected upload = %d, want %d", got, 2*blockSize)
	}
	data, _, err := store.RetrieveData(id)
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(data)
	data.Close()
	if string(content) != "0123456789" {
		t.Errorf("data after rejected upload = %q", content)
	}

	// Existing files count towards the quota after a restart.
	store.Close()
	reopened, err := NewFileSystemStorageWithQuota(baseDir, 2*blockSize)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := reopened.UsedSize(); got != 2*blockSize {
		t.Errorf("UsedSize() after reopening = %d, want %d", got, 2*blockSize)
	}

	// Removing an expired file frees its space.
	var dataPath string
	filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Name() == id.String() {
			dataPath = path
		}
		return nil
	})
	if err := reopened.removeExpired(dataPath); err != nil {
		t.Fatal(err)
	}
	if got := reopened.UsedSize(); got != blockSize {
		t.Errorf("UsedSize() after removal = %d, want %d", got, blockSize)
	}
	if err := reopened.StoreData(id, strings.NewReader("0123456789")); err != nil {
		t.Errorf("StoreData() after space was freed: %v", err)
	}
}

// Expired files are removed when the storage is opened. Files that were not
// created by the storage must never be removed, however old they are.
func TestFileSystemStorage_CleanupAtStartup(t *testing.T) {
	baseDir := t.TempDir()
	past := time.Now().Add(-48 * time.Hour)
	future := time.Now().Add(time.Hour)
	id := "0b0e4b3c-6f0d-4c59-9a55-3c1f0d2f6b11"

	files := []struct {
		name     string
		modTime  time.Time
		wantKept bool
	}{
		{"0b0/e4b/3c/" + id + ".key", past, false},
		{"0b0/e4b/3c/" + id, past, false},
		{"0b0/e4b/3c/." + id + ".data-123456", past, false},
		{"0b0/e4b/3c/." + id + ".key", past, false},
		{"1b0/e4b/3c/1" + id[1:] + ".key", future, true},
		{"1b0/e4b/3c/1" + id[1:], future, true},
		{"important.txt", past, true},
		{"notes/" + id + ".txt", past, true},
		{".hidden", past, true},
	}
	for _, file := range files {
		path := filepath.Join(baseDir, file.name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, file.modTime, file.modTime); err != nil {
			t.Fatal(err)
		}
	}

	store, err := NewFileSystemStorage(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	var kept int64
	for _, file := range files {
		_, err := os.Stat(filepath.Join(baseDir, file.name))
		if exists := err == nil; exists != file.wantKept {
			t.Errorf("%s: exists = %v, want %v", file.name, exists, file.wantKept)
		}
		if file.wantKept {
			kept += blockSize
		}
	}
	if got := store.UsedSize(); got != kept {
		t.Errorf("UsedSize() = %d, want %d", got, kept)
	}
}

func TestFileSystemStorage_WriteOnce(t *testing.T) {
	store, err := NewFileSystemStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.WriteOnce = true

	id := uuid.New()
	if err := store.StoreKey(id, []byte("key"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreData(id, strings.NewReader("first")); err != nil {
		t.Fatal(err)
	}
	used := store.UsedSize()
	if err := store.StoreData(id, strings.NewReader("second")); !errors.Is(err, ErrDataExists) {
		t.Errorf("second StoreData() error = %v, want ErrDataExists", err)
	}
	if got := store.UsedSize(); got != used {
		t.Errorf("UsedSize() after rejected upload = %d, want %d", got, used)
	}
	data, _, err := store.RetrieveData(id)
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(data)
	data.Close()
	if string(content) != "first" {
		t.Errorf("data = %q, want the first upload", content)
	}
	entries, _ := os.ReadDir(store.getDirPath(id))
	if len(entries) != 2 {
		t.Errorf("directory holds %d files, want the key and the data file only", len(entries))
	}
}

// The directories of removed files are removed too, but never directories
// that the storage did not create.
func TestFileSystemStorage_PrunesEmptyDirs(t *testing.T) {
	baseDir := t.TempDir()
	past := time.Now().Add(-time.Hour)
	expired := filepath.Join(baseDir, "0b0/e4b/3c/0b0e4b3c-6f0d-4c59-9a55-3c1f0d2f6b11.key")
	for _, dir := range []string{filepath.Dir(expired), filepath.Join(baseDir, "notes"), filepath.Join(baseDir, "0b0/other")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(expired, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(expired, past, past); err != nil {
		t.Fatal(err)
	}

	store, err := NewFileSystemStorage(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	id := uuid.New()
	if err := store.StoreKey(id, []byte("key"), time.Hour); err != nil {
		t.Fatal(err)
	}
	store.cleanupOnce()

	for path, want := range map[string]bool{
		filepath.Join(baseDir, "0b0/e4b"):   false,
		filepath.Join(baseDir, "0b0"):       true, // still holds "other"
		filepath.Join(baseDir, "0b0/other"): true,
		filepath.Join(baseDir, "notes"):     true,
		store.getDirPath(id):                true,
	} {
		_, err := os.Stat(path)
		if exists := err == nil; exists != want {
			t.Errorf("%s: exists = %v, want %v", path, exists, want)
		}
	}
}
