package crypto

import (
	"bytes"
	"io"
	"os"
	"regexp"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

var hexFingerprint = regexp.MustCompile(`^([0-9A-F]{40}|[0-9A-F]{64})$`)

// FuzzParsePublicKey feeds arbitrary data to the key parser, which the server
// runs on anything a client uploads. It must never panic, and a key that it
// accepts must be usable: have a fingerprint, hold no secret key material, and
// work for encrypting, since that is what the client does with it next.
//
// Run with: make fuzz
func FuzzParsePublicKey(f *testing.F) {
	alicePublic, err := os.ReadFile("../../e2e_tests/resources/openpgp-alice-public.pem")
	if err != nil {
		f.Fatal(err)
	}
	alicePrivate, err := os.ReadFile("../../e2e_tests/resources/openpgp-alice-private.pem")
	if err != nil {
		f.Fatal(err)
	}

	f.Add(alicePublic)
	f.Add(alicePrivate)
	f.Add([]byte(""))
	f.Add([]byte("<script>alert(1)</script>"))
	f.Add([]byte(publicKeyHeader + "\n\ntest\n" + publicKeyTrailer))
	f.Add([]byte(publicKeyHeader + "\n" + string(alicePrivate) + "\n" + publicKeyTrailer))
	f.Add(append(append([]byte{}, alicePublic...), alicePublic...))
	// The binary packets of a valid key, for mutations below the armor layer
	if block, err := armor.Decode(bytes.NewReader(alicePublic)); err == nil {
		if body, err := io.ReadAll(block.Body); err == nil {
			f.Add(body)
			f.Add(armored(f, body))
			f.Add(armored(f, body[:len(body)/2]))
		}
	}

	f.Fuzz(checkParsePublicKey)
}

// FuzzParsePublicKeyPackets does the same with the binary OpenPGP packets
// inside the ASCII armor. Mutations of armored text rarely get past the
// base64 decoding, so this is what exercises the packet parser.
func FuzzParsePublicKeyPackets(f *testing.F) {
	for _, file := range []string{"openpgp-alice-public.pem", "openpgp-alice-private.pem"} {
		key, err := os.ReadFile("../../e2e_tests/resources/" + file)
		if err != nil {
			f.Fatal(err)
		}
		block, err := armor.Decode(bytes.NewReader(key))
		if err != nil {
			f.Fatal(err)
		}
		body, err := io.ReadAll(block.Body)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(body)
		f.Add(body[:len(body)/2])
		f.Add(append(append([]byte{}, body...), body...))
	}
	f.Add([]byte{})

	f.Fuzz(func(t *testing.T, packets []byte) {
		var buf bytes.Buffer
		w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(packets)
		w.Close()
		checkParsePublicKey(t, buf.Bytes())
	})
}

func checkParsePublicKey(t *testing.T, keyData []byte) {
	entity, err := ParsePublicKey(keyData)
	if err != nil {
		if entity != nil {
			t.Fatal("ParsePublicKey() returned both a key and an error")
		}
		return
	}
	if entity == nil || entity.PrimaryKey == nil {
		t.Fatal("ParsePublicKey() returned no key and no error")
	}
	if fingerprint := Fingerprint(entity); !hexFingerprint.MatchString(fingerprint) {
		t.Fatalf("unexpected fingerprint %q", fingerprint)
	} else if NormalizeFingerprint(FormatFingerprint(fingerprint)) != fingerprint {
		t.Fatalf("fingerprint %q does not survive formatting", fingerprint)
	}
	if entity.PrivateKey != nil {
		t.Fatal("accepted key holds secret key material")
	}
	for _, subkey := range entity.Subkeys {
		if subkey.PrivateKey != nil {
			t.Fatal("accepted key holds secret key material")
		}
	}

	// An accepted key must work for encryption.
	w, err := openpgp.Encrypt(io.Discard, openpgp.EntityList{entity}, nil,
		&openpgp.FileHints{IsBinary: true},
		&packet.Config{DefaultCompressionAlgo: packet.CompressionNone})
	if err != nil {
		t.Fatalf("accepted key cannot be used for encryption: %v", err)
	}
	if _, err := w.Write([]byte("message")); err != nil {
		t.Fatalf("encryption failed: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("encryption failed: %v", err)
	}
}

// armored wraps binary packets in a public key block.
func armored(f *testing.F, body []byte) []byte {
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err != nil {
		f.Fatal(err)
	}
	w.Write(body)
	w.Close()
	return buf.Bytes()
}
