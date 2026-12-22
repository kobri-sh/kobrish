package store

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"os"
	"path/filepath"
)

// Unlocking without typing the master password (the fingerprint on phones).
//
// The quick key is the vault's own key with the salt it was derived with. It
// opens the vault, so it must never be written as it is: the system seals it
// with a key of its secure hardware, which only works right after the user's
// fingerprint was recognized (ui.Biometrics), and only the sealed form is
// kept, in quickFile. A new master password makes it useless.

const quickFile = "biometric.bin"

// QuickKey returns the quick key of an open vault. Clear it after use.
func (v *Vault) QuickKey() []byte {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key == nil {
		return nil
	}
	return append(bytes.Clone(v.params.Salt[:]), v.key...)
}

// OpenQuick is Open with a quick key. ErrWrongPassword means that the key
// isn't for this vault, or not any more.
func OpenQuick(dir string, quick []byte) (*Vault, error) {
	return open(dir, func(p kdfParams) ([]byte, error) {
		if len(quick) != saltLen+keyLen || !bytes.Equal(quick[:saltLen], p.Salt[:]) {
			return nil, ErrWrongPassword
		}
		return bytes.Clone(quick[saltLen:]), nil
	})
}

// UnlockQuick is Unlock with a quick key.
func (v *Vault) UnlockQuick(quick []byte) (finish func() error, err error) {
	own := v.QuickKey()
	defer clear(own)
	if own == nil || subtle.ConstantTimeCompare(own, quick) != 1 {
		return nil, ErrWrongPassword
	}
	return v.Save, nil
}

// SaveSealed keeps the sealed quick key in dir; nil removes it.
func SaveSealed(dir string, sealed []byte) error {
	path := filepath.Join(dir, quickFile)
	if sealed == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeAtomic(path, sealed)
}

// LoadSealed returns what SaveSealed kept, or nil.
func LoadSealed(dir string) []byte {
	b, err := os.ReadFile(filepath.Join(dir, quickFile))
	if err != nil || len(b) == 0 {
		return nil
	}
	return b
}
