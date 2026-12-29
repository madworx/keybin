package crypto

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

func LoadPublicKey(keyData []byte) (openpgp.EntityList, error) {
	entityList, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(keyData))
	if err != nil {
		return nil, fmt.Errorf("failed to parse GPG key: %w", err)
	}
	return entityList, nil
}

const (
	armorBegin       = "-----BEGIN PGP "
	publicKeyHeader  = "-----BEGIN PGP PUBLIC KEY BLOCK-----"
	publicKeyTrailer = "-----END PGP PUBLIC KEY BLOCK-----"
)

// ParsePublicKey strictly validates an ASCII armored OpenPGP public key and
// returns it. The input must consist of exactly one armored public key block
// (nothing before or after it) that holds exactly one key, no secret key
// material, and that can currently be used for encryption.
func ParsePublicKey(keyData []byte) (*openpgp.Entity, error) {
	trimmed := bytes.TrimSpace(keyData)
	if !bytes.HasPrefix(trimmed, []byte(publicKeyHeader)) || !bytes.HasSuffix(trimmed, []byte(publicKeyTrailer)) {
		return nil, errors.New("not an ASCII armored PGP public key block")
	}
	if bytes.Count(trimmed, []byte(armorBegin)) != 1 {
		return nil, errors.New("expected exactly one PGP public key block")
	}

	block, err := armor.Decode(bytes.NewReader(trimmed))
	if err != nil {
		return nil, fmt.Errorf("malformed ASCII armor: %w", err)
	}
	if block.Type != openpgp.PublicKeyType {
		return nil, errors.New("not a PGP public key block")
	}

	entityList, err := openpgp.ReadKeyRing(block.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse PGP key: %w", err)
	}
	if len(entityList) != 1 {
		return nil, fmt.Errorf("expected exactly one PGP key, found %d", len(entityList))
	}
	entity := entityList[0]

	if entity.PrivateKey != nil {
		return nil, errors.New("key contains secret key material")
	}
	for _, subkey := range entity.Subkeys {
		if subkey.PrivateKey != nil {
			return nil, errors.New("key contains secret key material")
		}
	}

	if _, ok := entity.EncryptionKey(time.Now()); !ok {
		return nil, errors.New("key cannot be used for encryption (expired, revoked or no encryption subkey)")
	}

	return entity, nil
}

// Fingerprint returns the fingerprint of the primary key as upper case hex.
func Fingerprint(entity *openpgp.Entity) string {
	return fmt.Sprintf("%X", entity.PrimaryKey.Fingerprint)
}

// NormalizeFingerprint brings a user supplied fingerprint into the format
// returned by Fingerprint, so that the two can be compared. Spaces, colons and
// a leading "0x" are ignored.
func NormalizeFingerprint(fingerprint string) string {
	fingerprint = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == ':' {
			return -1
		}
		return unicode.ToUpper(r)
	}, fingerprint)
	return strings.TrimPrefix(fingerprint, "0X")
}

// FormatFingerprint splits a hex fingerprint into groups of four characters.
func FormatFingerprint(fingerprint string) string {
	var b strings.Builder
	for i, r := range fingerprint {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// MessageHeaderSize is how much of the beginning of a message
// CheckEncryptedFor needs to see.
const MessageHeaderSize = 64 * 1024

const messageHeader = "-----BEGIN PGP MESSAGE-----"

// CheckEncryptedFor checks that data is the beginning of an OpenPGP message
// (binary or ASCII armored) that is encrypted for one of the encryption keys
// of the recipient. Only the packets that say who can decrypt the message are
// read. What is inside can only be seen by the owner of the key.
func CheckEncryptedFor(data []byte, recipient *openpgp.Entity) error {
	reader := io.Reader(bytes.NewReader(data))
	if trimmed := bytes.TrimLeft(data, " \t\r\n"); bytes.HasPrefix(trimmed, []byte(messageHeader)) {
		block, err := armor.Decode(bytes.NewReader(trimmed))
		if err != nil {
			return errors.New("malformed ASCII armor")
		}
		reader = block.Body
	}

	keyIDs := map[uint64]bool{recipient.PrimaryKey.KeyId: true}
	for _, subkey := range recipient.Subkeys {
		keyIDs[subkey.PublicKey.KeyId] = true
	}

	// A message begins with one "encrypted session key" packet for each recipient.
	for count := 0; count < 100; count++ {
		p, err := packet.Read(reader)
		if err != nil {
			break
		}
		encryptedKey, ok := p.(*packet.EncryptedKey)
		if !ok {
			break
		}
		if keyIDs[encryptedKey.KeyId] {
			return nil
		}
	}
	return errors.New("no encrypted session key for this key found")
}
