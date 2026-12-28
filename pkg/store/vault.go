package store

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// Vault file layout (all integers big endian):
//
//	magic   [8]byte  "KOBRISH1"
//	time    uint32   argon2id iterations
//	memory  uint32   argon2id memory in KiB
//	threads uint8    argon2id parallelism
//	salt    [16]byte
//	nonce   [24]byte XChaCha20-Poly1305 nonce
//	sealed  []byte   encrypted JSON of Data; header bytes are the AAD
const (
	vaultFile  = "vault.bin"
	magic      = "KOBRISH1"
	headerLen  = 8 + 4 + 4 + 1 + 16
	saltLen    = 16
	keyLen     = chacha20poly1305.KeySize
	defTime    = 3
	defThreads = 4
)

// defMemory is what one guess at the master password costs, in KiB. The file
// says what its key was derived with, so either kind of device opens any
// vault; phones get less because cheap ones have little to spare.
var defMemory = func() uint32 {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return 128 * 1024
	}
	return 256 * 1024
}()

var (
	ErrWrongPassword = errors.New("wrong master password")
	ErrNoVault       = errors.New("vault does not exist")
	ErrCorrupt       = errors.New("vault file is corrupt")
	// ErrNewerVault means the vault was written by a newer build whose
	// data layout this build can't read. The file is left untouched.
	ErrNewerVault = errors.New("vault was saved by a newer version of the app")
	// ErrExists means another window created a vault first.
	ErrExists = errors.New("vault already exists")
	// ErrPasswordChanged means another window changed the master password:
	// the vault can't be read or saved until Unlock with the new one.
	ErrPasswordChanged = errors.New("the master password was changed in another window")
	// ErrStrengthened is ErrPasswordChanged with the same password: another
	// window made the vault harder to guess (PrepareStronger).
	ErrStrengthened = errors.New("another window strengthened the vault")
)

type kdfParams struct {
	Time    uint32
	Memory  uint32
	Threads uint8
	Salt    [saltLen]byte
}

func (p kdfParams) header() []byte {
	var b bytes.Buffer
	b.WriteString(magic)
	binary.Write(&b, binary.BigEndian, p.Time)
	binary.Write(&b, binary.BigEndian, p.Memory)
	b.WriteByte(p.Threads)
	b.Write(p.Salt[:])
	return b.Bytes()
}

func (p kdfParams) derive(password string) []byte {
	key := argon2.IDKey([]byte(password), p.Salt[:], p.Time, p.Memory, p.Threads, keyLen)
	// Argon2id works in p.Memory KiB (defMemory), which is garbage once the
	// key is out. Go would keep those pages for later; give them back now, or
	// the app stays that much larger than it needs to be.
	debug.FreeOSMemory()
	return key
}

func newParams() (kdfParams, error) {
	p := kdfParams{Time: defTime, Memory: defMemory, Threads: defThreads}
	_, err := rand.Read(p.Salt[:])
	return p, err
}

// Vault is the encrypted store for all secrets and user data.
//
// Other windows of the app may have the same vault open. Save therefore
// merges what they wrote since this window last looked (see merge.go), and
// Reload picks their changes up without saving. Both may replace the
// contents of *Data (the pointer stays the same), so they, like Data itself,
// belong to the goroutine that uses Data. The slow password functions don't
// touch Data and may run anywhere.
type Vault struct {
	mu     sync.Mutex // guards params and key
	dir    string
	path   string
	params kdfParams
	key    []byte
	Data   *Data

	base []byte // JSON of Data as of the last sync with the file
	seen []byte // head of the file at that sync; its nonce is unique per save
}

// headLen covers the header and the nonce.
const headLen = headerLen + chacha20poly1305.NonceSizeX

// Exists reports whether a vault has been created in dir.
func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, vaultFile))
	return err == nil
}

// Create initializes a new, empty vault protected by password. It fails with
// ErrExists rather than replace a vault.
func Create(dir, password string) (*Vault, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p, err := newParams()
	if err != nil {
		return nil, err
	}
	v := &Vault{dir: dir, path: filepath.Join(dir, vaultFile), params: p, key: p.derive(password), Data: NewData()}
	unlock, err := lockDir(dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if Exists(dir) {
		return nil, ErrExists
	}
	plain, err := json.Marshal(v.Data)
	if err != nil {
		return nil, err
	}
	return v, v.write(plain)
}

// Open decrypts the vault in dir.
func Open(dir, password string) (*Vault, error) {
	return open(dir, func(p kdfParams) ([]byte, error) { return p.derive(password), nil })
}

func open(dir string, getKey func(kdfParams) ([]byte, error)) (*Vault, error) {
	path := filepath.Join(dir, vaultFile)
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoVault
	}
	if err != nil {
		return nil, err
	}
	p, _, _, err := parseFile(raw)
	if err != nil {
		return nil, err
	}
	key, err := getKey(p)
	if err != nil {
		return nil, err
	}
	d, err := decrypt(raw, key)
	if err != nil {
		return nil, err
	}
	base, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return &Vault{dir: dir, path: path, params: p, key: key, Data: d, base: base, seen: raw[:headLen:headLen]}, nil
}

// Remove deletes everything the store keeps in dir: the vault (without needing
// its password), the preferences and the lock file. The folder goes too,
// unless something else is in it.
func Remove(dir string) error {
	unlock, err := lockDir(dir)
	if err != nil {
		return err
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")) // of a crash while saving
	for _, p := range append([]string{filepath.Join(dir, vaultFile), filepath.Join(dir, prefsFile), filepath.Join(dir, quickFile)}, left...) {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			unlock()
			return err
		}
	}
	os.Remove(filepath.Join(dir, sessionFile)) // stays on Windows while another window runs
	lock := filepath.Join(dir, lockFile)
	os.Remove(lock) // lockDir notices when it waited for a deleted file
	unlock()
	if runtime.GOOS == "windows" {
		os.Remove(lock) // an open file can't be deleted there
	}
	os.Remove(dir)
	return nil
}

// decrypt reads the data of a whole vault file.
func decrypt(raw, key []byte) (*Data, error) {
	_, nonce, sealed, err := parseFile(raw)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nonce, sealed, raw[:headerLen])
	if err != nil {
		return nil, ErrWrongPassword
	}
	d := NewData()
	if err := json.Unmarshal(plain, d); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	if d.Schema > SchemaVersion {
		return nil, ErrNewerVault
	}
	d.normalize()
	return d, nil
}

func parseFile(raw []byte) (p kdfParams, nonce, sealed []byte, err error) {
	if len(raw) < headerLen+chacha20poly1305.NonceSizeX+chacha20poly1305.Overhead || (string(raw[:8]) != magic) {
		return p, nil, nil, ErrCorrupt
	}
	p.Time = binary.BigEndian.Uint32(raw[8:12])
	p.Memory = binary.BigEndian.Uint32(raw[12:16])
	p.Threads = raw[16]
	copy(p.Salt[:], raw[17:headerLen])
	if p.Time == 0 || p.Time > 64 || p.Memory < 8*1024 || p.Memory > 1024*1024 || p.Threads == 0 {
		return p, nil, nil, ErrCorrupt
	}
	nonce = raw[headerLen : headerLen+chacha20poly1305.NonceSizeX]
	sealed = raw[headerLen+chacha20poly1305.NonceSizeX:]
	return p, nonce, sealed, nil
}

var errNoKey = errors.New("vault is locked")

// Save encrypts and atomically writes the vault, together with what other
// windows changed in it meanwhile. Nothing is written when there is nothing
// new to save.
func (v *Vault) Save() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	unlock, err := lockDir(v.dir)
	if err != nil {
		return err
	}
	defer unlock()
	damaged, _, err := v.sync()
	if err != nil {
		return err
	}
	plain, err := json.Marshal(v.Data)
	if err != nil {
		return err
	}
	if !damaged && bytes.Equal(plain, v.base) {
		return nil
	}
	return v.write(plain)
}

// Reload takes over what other windows saved, keeping changes of this window
// that are not saved yet. It reports whether Data changed.
func (v *Vault) Reload() (changed bool, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	unlock, err := lockDir(v.dir)
	if err != nil {
		return false, err
	}
	defer unlock()
	_, changed, err = v.sync()
	return changed, err
}

// sync merges the file into Data if it isn't the one this window last saw.
// damaged means that the file can't be read by anyone, so saving over it
// loses nothing. v.mu and the folder lock are held.
func (v *Vault) sync() (damaged, changed bool, err error) {
	if v.key == nil {
		return false, false, errNoKey
	}
	raw, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, ErrNoVault
	}
	if err != nil {
		return false, false, err
	}
	if len(raw) >= headLen && bytes.Equal(raw[:headLen], v.seen) {
		return false, false, nil
	}
	p, _, _, err := parseFile(raw)
	if err != nil {
		if len(raw) > 7 && string(raw[:7]) == magic[:7] && raw[7] != magic[7] {
			return false, false, ErrNewerVault
		}
		return true, false, nil
	}
	if p != v.params {
		if p.Salt == v.params.Salt {
			return false, false, ErrStrengthened
		}
		return false, false, ErrPasswordChanged
	}
	theirs, err := decrypt(raw, v.key)
	switch {
	case errors.Is(err, ErrNewerVault):
		return false, false, err
	case err != nil:
		return true, false, nil
	}
	mine, err := json.Marshal(v.Data)
	if err != nil {
		return false, false, err
	}
	newBase, err := json.Marshal(theirs)
	if err != nil {
		return false, false, err
	}
	// Work on copies: lists of *v.Data are edited in place.
	b, m := &Data{}, &Data{}
	if err := json.Unmarshal(v.base, b); err != nil {
		return false, false, err
	}
	if err := json.Unmarshal(mine, m); err != nil {
		return false, false, err
	}
	merged := theirs
	if !bytes.Equal(mine, v.base) {
		merged = mergeData(b, m, theirs)
	}
	now, err := json.Marshal(merged)
	if err != nil {
		return false, false, err
	}
	*v.Data = *merged
	v.base, v.seen = newBase, raw[:headLen:headLen]
	return false, !bytes.Equal(now, mine), nil
}

// write encrypts plain, the JSON of Data, over the file. v.mu (except for a
// new vault) and the folder lock are held.
func (v *Vault) write(plain []byte) error {
	aead, err := chacha20poly1305.NewX(v.key)
	if err != nil {
		return err
	}
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	header := v.params.header()
	out := make([]byte, 0, headLen+len(plain)+aead.Overhead())
	out = append(out, header...)
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plain, header)
	if err := writeAtomic(v.path, out); err != nil {
		return err
	}
	v.base, v.seen = plain, out[:headLen:headLen]
	return nil
}

// CheckPassword reports whether password is this window's master password.
// Slow.
func (v *Vault) CheckPassword(password string) bool {
	v.mu.Lock()
	p, key := v.params, bytes.Clone(v.key)
	v.mu.Unlock()
	return key != nil && subtle.ConstantTimeCompare(p.derive(password), key) == 1
}

// Unlock checks the password of an open vault against the file, whose
// password another window may have changed. It is slow and leaves the vault
// as it is; the returned finish, to be called by the goroutine that owns
// Data, takes over the new password and the other window's changes.
func (v *Vault) Unlock(password string) (finish func() error, err error) {
	raw, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoVault
	}
	if err != nil {
		return nil, err
	}
	p, _, _, err := parseFile(raw)
	v.mu.Lock()
	same := p == v.params
	v.mu.Unlock()
	if err != nil || same {
		if !v.CheckPassword(password) {
			return nil, ErrWrongPassword
		}
		return v.Save, nil
	}
	key := p.derive(password)
	if _, err := decrypt(raw, key); err != nil {
		return nil, err
	}
	return func() error {
		v.mu.Lock()
		v.params, v.key = p, key
		v.mu.Unlock()
		return v.Save()
	}, nil
}

// PrepareChange checks the old password and derives a key for the new one.
// Like Unlock it is slow, and the returned finish does the change.
func (v *Vault) PrepareChange(oldPw, newPw string) (finish func() error, err error) {
	if !v.CheckPassword(oldPw) {
		return nil, ErrWrongPassword
	}
	p, err := newParams()
	if err != nil {
		return nil, err
	}
	return v.rekey(p, p.derive(newPw)), nil
}

// Weak reports whether the vault's key was derived with less memory than new
// vaults use, as before build 6.
func (v *Vault) Weak() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.key != nil && v.params.Memory < defMemory
}

// PrepareStronger derives a key that costs more to guess from the same
// password. Like PrepareChange it is slow, and the returned finish does the
// change; it is nil for a vault that isn't Weak. The salt stays, which tells
// other windows that the password is still the same.
func (v *Vault) PrepareStronger(password string) (finish func() error, err error) {
	if !v.Weak() {
		return nil, nil
	}
	v.mu.Lock()
	old := v.params
	v.mu.Unlock()
	if !v.CheckPassword(password) {
		return nil, ErrWrongPassword
	}
	p := old
	p.Time, p.Memory, p.Threads = max(old.Time, defTime), defMemory, defThreads
	change := v.rekey(p, p.derive(password))
	return func() error {
		v.mu.Lock()
		same := v.params == old
		v.mu.Unlock()
		if !same {
			return nil // a new password meanwhile, which is strong already
		}
		return change()
	}, nil
}

// rekey returns the function that writes the vault with another key.
func (v *Vault) rekey(p kdfParams, key []byte) func() error {
	return func() error {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.key == nil {
			return errNoKey
		}
		unlock, err := lockDir(v.dir)
		if err != nil {
			return err
		}
		defer unlock()
		if _, _, err := v.sync(); err != nil {
			return err
		}
		plain, err := json.Marshal(v.Data)
		if err != nil {
			return err
		}
		oldP, oldKey := v.params, v.key
		v.params, v.key = p, key
		if err := v.write(plain); err != nil {
			v.params, v.key = oldP, oldKey // the file still has the old key
			return err
		}
		return nil
	}
}

// ChangePassword re-keys the vault with a fresh salt.
func (v *Vault) ChangePassword(oldPw, newPw string) error {
	finish, err := v.PrepareChange(oldPw, newPw)
	if err != nil {
		return err
	}
	return finish()
}

// Close forgets the key; the vault can't be saved any more.
func (v *Vault) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	clear(v.key)
	v.key = nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	os.Chmod(name, 0o600)
	if err := replaceFile(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
