package crypto

import (
	"bytes"
	"fmt"

	"github.com/ProtonMail/go-crypto/openpgp"
)

func LoadPublicKey(keyData []byte) (openpgp.EntityList, error) {
	entityList, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(keyData))
	if err != nil {
		return nil, fmt.Errorf("failed to parse GPG key: %w", err)
	}
	return entityList, nil
}
