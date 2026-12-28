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

func TestParsePublicKey(t *testing.T) {
	alicePublic := loadPrivKey("../../e2e_tests/resources/openpgp-alice-public.pem")
	alicePrivate := loadPrivKey("../../e2e_tests/resources/openpgp-alice-private.pem")
	const begin = "-----BEGIN PGP PUBLIC KEY BLOCK-----"
	const end = "-----END PGP PUBLIC KEY BLOCK-----"

	tests := []struct {
		name    string
		keyData []byte
		wantErr bool
	}{
		{"valid public key", alicePublic, false},
		{"surrounding whitespace", []byte("\n  " + string(alicePublic) + "\n\n"), false},
		{"empty", nil, true},
		{"not a key", []byte("<script>alert(1)</script>"), true},
		{"private key", alicePrivate, true},
		{"empty armor", []byte(begin + "\n\ntest\n" + end), true},
		{"leading garbage", []byte("hello\n" + string(alicePublic)), true},
		{"trailing garbage", []byte(string(alicePublic) + "\n<script>alert(1)</script>"), true},
		{"two blocks", []byte(string(alicePublic) + "\n" + string(alicePublic)), true},
		{"private key wrapped in public armor", []byte(begin + "\n" + string(alicePrivate) + "\n" + end), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entity, err := ParsePublicKey(tt.keyData)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParsePublicKey() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && Fingerprint(entity) != "EB85BB5FA33A75E15E944E63F231550C4F47E38E" {
				t.Errorf("Fingerprint() = %s", Fingerprint(entity))
			}
		})
	}
}

func TestNormalizeFingerprint(t *testing.T) {
	const want = "EB85BB5FA33A75E15E944E63F231550C4F47E38E"
	for _, in := range []string{
		want,
		"eb85bb5fa33a75e15e944e63f231550c4f47e38e",
		"0xEB85BB5FA33A75E15E944E63F231550C4F47E38E",
		"EB85 BB5F A33A 75E1 5E94  4E63 F231 550C 4F47 E38E",
	} {
		if got := NormalizeFingerprint(in); got != want {
			t.Errorf("NormalizeFingerprint(%q) = %s", in, got)
		}
	}
}
