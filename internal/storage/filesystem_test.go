package storage

import (
	"io"
	"os"
	"reflect"
	"testing"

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
