package store

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
)

// Forward compatibility: a build that reads a vault or prefs file written by
// a newer build keeps the JSON fields it doesn't know and writes them back
// unchanged on save. Without this, opening the app after a downgrade (or
// running two versions side by side on one data folder) would silently drop
// whatever the newer build had stored.
//
// Each persisted struct carries the unknown fields as a JSON object in an
// unexported string (a string keeps the structs comparable with ==), and
// implements MarshalJSON/UnmarshalJSON through an alias type that has no
// methods, so encoding/json does the real work.

// unknownFields returns the members of the JSON object b whose names are not
// fields of typ, as a JSON object, or "" when there are none.
func unknownFields(b []byte, typ reflect.Type) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || len(m) == 0 {
		return ""
	}
	for name := range knownNames(typ) {
		delete(m, name)
	}
	if len(m) == 0 {
		return ""
	}
	out, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(out)
}

// withUnknown adds the fields kept in extra to the JSON object b. Fields
// that b already has win.
func withUnknown(b []byte, extra string, err error) ([]byte, error) {
	if err != nil || extra == "" {
		return b, err
	}
	var m, x map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil || json.Unmarshal([]byte(extra), &x) != nil {
		return b, nil
	}
	for k, v := range x {
		if _, ok := m[k]; !ok {
			m[k] = v
		}
	}
	return json.Marshal(m)
}

var namesCache sync.Map // reflect.Type -> map[string]bool

// knownNames lists the JSON member names of struct type typ.
func knownNames(typ reflect.Type) map[string]bool {
	if v, ok := namesCache.Load(typ); ok {
		return v.(map[string]bool)
	}
	names := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch name {
		case "-":
			continue
		case "":
			name = f.Name
		}
		names[name] = true
	}
	namesCache.Store(typ, names)
	return names
}

type (
	dataJSON      Data
	settingsJSON  Settings
	hostJSON      Host
	keyJSON       Key
	tunnelJSON    Tunnel
	bookmarkJSON  Bookmark
	transferJSON  TransferRecord
	knownHostJSON KnownHost
	categoryJSON  Category
	networkJSON   Network
	prefsJSON     Prefs
	syncJSON      SyncConfig
)

func (c *SyncConfig) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*syncJSON)(c)); err != nil {
		return err
	}
	c.extra = unknownFields(b, reflect.TypeOf(syncJSON{}))
	return nil
}

func (c SyncConfig) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(syncJSON(c))
	return withUnknown(b, c.extra, err)
}

func (d *Data) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*dataJSON)(d)); err != nil {
		return err
	}
	d.extra = unknownFields(b, reflect.TypeOf(dataJSON{}))
	return nil
}

func (d Data) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(dataJSON(d))
	return withUnknown(b, d.extra, err)
}

func (s *Settings) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*settingsJSON)(s)); err != nil {
		return err
	}
	s.extra = unknownFields(b, reflect.TypeOf(settingsJSON{}))
	return nil
}

func (s Settings) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(settingsJSON(s))
	return withUnknown(b, s.extra, err)
}

func (h *Host) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*hostJSON)(h)); err != nil {
		return err
	}
	h.extra = unknownFields(b, reflect.TypeOf(hostJSON{}))
	return nil
}

func (h Host) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(hostJSON(h))
	return withUnknown(b, h.extra, err)
}

func (k *Key) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*keyJSON)(k)); err != nil {
		return err
	}
	k.extra = unknownFields(b, reflect.TypeOf(keyJSON{}))
	return nil
}

func (k Key) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(keyJSON(k))
	return withUnknown(b, k.extra, err)
}

func (t *Tunnel) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*tunnelJSON)(t)); err != nil {
		return err
	}
	t.extra = unknownFields(b, reflect.TypeOf(tunnelJSON{}))
	return nil
}

func (t Tunnel) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(tunnelJSON(t))
	return withUnknown(b, t.extra, err)
}

func (m *Bookmark) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*bookmarkJSON)(m)); err != nil {
		return err
	}
	m.extra = unknownFields(b, reflect.TypeOf(bookmarkJSON{}))
	return nil
}

func (m Bookmark) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(bookmarkJSON(m))
	return withUnknown(b, m.extra, err)
}

func (r *TransferRecord) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*transferJSON)(r)); err != nil {
		return err
	}
	r.extra = unknownFields(b, reflect.TypeOf(transferJSON{}))
	return nil
}

func (r TransferRecord) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(transferJSON(r))
	return withUnknown(b, r.extra, err)
}

func (k *KnownHost) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*knownHostJSON)(k)); err != nil {
		return err
	}
	k.extra = unknownFields(b, reflect.TypeOf(knownHostJSON{}))
	return nil
}

func (k KnownHost) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(knownHostJSON(k))
	return withUnknown(b, k.extra, err)
}

func (p *Prefs) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*prefsJSON)(p)); err != nil {
		return err
	}
	p.extra = unknownFields(b, reflect.TypeOf(prefsJSON{}))
	return nil
}

func (p Prefs) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(prefsJSON(p))
	return withUnknown(b, p.extra, err)
}
