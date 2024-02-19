package crypto

import (
	"io"
	"os"
	"reflect"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
)

func loadPrivKey(filename string) []byte {
	file, err := os.Open(filename)
	if err != nil {
		panic(err)
	}
	bytes, err := io.ReadAll(file)
	if err != nil {
		panic(err)
	}
	return bytes
}

func TestLoadPublicKey(t *testing.T) {
	type args struct {
		keyData []byte
	}
	tests := []struct {
		name    string
		args    args
		want    openpgp.EntityList
		wantErr bool
	}{
		{
			name: "invalid key data",
			args: args{
				keyData: []byte("---NOT A KEY---"),
			},
			wantErr: true,
		},
		{
			name: "valid key data",
			args: args{
				keyData: loadPrivKey("../../e2e_tests/resources/openpgp-alice-private.pem"),
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadPublicKey(tt.args.keyData)
			if (err != nil) != tt.wantErr {
				t.Errorf("LoadPublicKey() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if (err != nil) != tt.wantErr && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("LoadPublicKey() = %v, want %v", got, tt.want)
			}
		})
	}
}
