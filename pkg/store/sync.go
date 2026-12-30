package store

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
)

// Sync between devices keeps the shared part of the vault (servers, keys,
// tunnels, favorites, trusted host keys, settings that aren't about one
// device) in one file on a server the user picks. The file is encrypted with
// a random 256-bit sync key, not with a master password, so every device
// keeps its own master password and the file can't be attacked by guessing
// passwords. The key travels between devices as a sync code (Code).
//
// Only symmetric cryptography is involved (XChaCha20-Poly1305 with a 256-bit
// key), which stays strong against quantum computers: Grover's search leaves
// 128 bits.
//
// Sync file layout (integers big endian):
//
//	magic  [8]byte  "KOBRSYN1"
//	group  [16]byte random ID of this sync, the same on every device
//	gen    uint64   raised by one on every write
//	nonce  [24]byte XChaCha20-Poly1305 nonce
//	sealed []byte   encrypted JSON of the shared Data; the bytes above are the AAD
const (
	syncMagic   = "KOBRSYN1"
	groupLen    = 16
	syncHdrLen  = 8 + groupLen + 8
	syncHeadLen = syncHdrLen + chacha20poly1305.NonceSizeX
	syncKeyLen  = chacha20poly1305.KeySize
	maxSyncFile = 32 << 20

	// DefaultSyncPath is where the sync file goes, relative to the home folder.
	DefaultSyncPath = ".kobrish/sync.bin"
)

var (
	// ErrSyncCode: a sync code that is mistyped or incomplete.
	ErrSyncCode = errors.New("invalid sync code")
	// ErrSyncKey: the sync code doesn't open the sync file.
	ErrSyncKey = errors.New("the sync code doesn't open this sync file")
	// ErrSyncExists: a new sync was started where a sync file already is.
	ErrSyncExists = errors.New("a sync file is already there")
	// ErrSyncMissing: joining a sync, but there is no file at the path.
	ErrSyncMissing = errors.New("no sync file at this path")
	// ErrSyncOther: the file at the path belongs to another sync.
	ErrSyncOther = errors.New("the file belongs to another sync")
	// ErrSyncRace is returned by SyncRemote.Store when the file changed
	// since it was read; the round starts again.
	ErrSyncRace = errors.New("the sync file changed meanwhile")
)

// SyncConfig is this device's sync setup. It is kept in the vault and never
// written to the sync file.
type SyncConfig struct {
	HostID string `json:"host_id"`
	Path   string `json:"path"`
	Key    string `json:"key"`   // base64 of the 32-byte sync key
	Group  string `json:"group"` // hex; "" until this device first synced
	Gen    uint64 `json:"gen"`   // of the sync file as of the last sync
	// Base is the shared data as of the last sync (JSON): what this device
	// and the file had in common, for the three-way merge.
	Base string    `json:"base,omitempty"`
	Last time.Time `json:"last,omitempty"`

	// Device names this device to others on the same Wi-Fi (lan.go).
	Device string `json:"device,omitempty"`
	// Peers holds, per device synced with over Wi-Fi, the shared data the
	// two had in common after that (JSON), like Base for the file.
	Peers map[string]string `json:"peers,omitempty"`
	// LastLAN is when this device last synced over Wi-Fi.
	LastLAN time.Time `json:"last_lan,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// On reports whether sync is set up.
func (c *SyncConfig) On() bool { return c != nil && c.Key != "" }

// NewSyncConfig starts a new sync through the host with a fresh key.
func NewSyncConfig(hostID, path string) (SyncConfig, error) {
	var key [syncKeyLen]byte
	var group [groupLen]byte
	if _, err := rand.Read(key[:]); err != nil {
		return SyncConfig{}, err
	}
	if _, err := rand.Read(group[:]); err != nil {
		return SyncConfig{}, err
	}
	return SyncConfig{HostID: hostID, Path: CleanSyncPath(path), Key: base64.StdEncoding.EncodeToString(key[:]), Group: hex.EncodeToString(group[:]), Device: NewID()}, nil
}

// NewLANSyncConfig starts a sync without a server: over Wi-Fi only.
func NewLANSyncConfig() (SyncConfig, error) {
	c, err := NewSyncConfig("", "")
	c.Path = ""
	return c, err
}

// PairedSyncConfig is the setup a device gets when it pairs with another
// over Wi-Fi: the same key and server. It joins the server's file at its
// first round there.
func PairedSyncConfig(key []byte, hostID, path string) SyncConfig {
	return SyncConfig{HostID: hostID, Path: path, Key: base64.StdEncoding.EncodeToString(key), Device: NewID()}
}

// WithServer is c, a sync over Wi-Fi only, going through a file on a server
// too, with the same key, so devices already paired stay in it. The first
// round writes the file; when one is there (another device of this sync added
// the same server first), call JoinFile and run it again.
func (c SyncConfig) WithServer(hostID, path string) (SyncConfig, error) {
	var group [groupLen]byte
	if _, err := rand.Read(group[:]); err != nil {
		return SyncConfig{}, err
	}
	c.HostID, c.Path = hostID, CleanSyncPath(path)
	c.Group, c.Gen, c.Base = hex.EncodeToString(group[:]), 0, ""
	return c, nil
}

// JoinFile makes the next round take the file on the server over, as a
// device joining with the sync code would.
func (c SyncConfig) JoinFile() SyncConfig {
	c.Group, c.Gen, c.Base = "", 0, ""
	return c
}

// Server reports whether the sync goes through a file on a server, as well
// as over Wi-Fi.
func (c *SyncConfig) Server() bool { return c.On() && c.HostID != "" }

// KeyBytes returns the sync key.
func (c SyncConfig) KeyBytes() ([]byte, error) { return c.key() }

// JoinSyncConfig joins a sync started elsewhere, with its code.
func JoinSyncConfig(hostID, path, code string) (SyncConfig, error) {
	key, err := ParseSyncCode(code)
	if err != nil {
		return SyncConfig{}, err
	}
	return SyncConfig{HostID: hostID, Path: CleanSyncPath(path), Key: base64.StdEncoding.EncodeToString(key), Device: NewID()}, nil
}

// CleanSyncPath trims the path and makes "~/x" relative to the home folder,
// where SFTP servers resolve relative paths.
func CleanSyncPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "~/")
	if p == "" || p == "~" {
		return DefaultSyncPath
	}
	return p
}

func (c SyncConfig) key() ([]byte, error) {
	k, err := base64.StdEncoding.DecodeString(c.Key)
	if err != nil || len(k) != syncKeyLen {
		return nil, ErrSyncCode
	}
	return k, nil
}

// --- sync codes ---------------------------------------------------------------

// Crockford's base32: no I, L, O or U, so the code can be read out and typed;
// those letters are read as 1, 1, 0 and V.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// Code returns the sync code to enter on another device: the key and a
// 2-byte check, 55 characters in groups of five.
func (c SyncConfig) Code() string {
	k, err := c.key()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(k)
	data := append(k, sum[:2]...)
	var sb strings.Builder
	var acc uint32
	bits, n := 0, 0
	emit := func(v uint32) {
		if n > 0 && n%5 == 0 {
			sb.WriteByte(' ')
		}
		sb.WriteByte(crockford[v&31])
		n++
	}
	for _, b := range data {
		acc = acc<<8 | uint32(b)
		bits += 8
		for bits >= 5 {
			emit(acc >> (bits - 5))
			bits -= 5
		}
	}
	if bits > 0 {
		emit(acc << (5 - bits))
	}
	return sb.String()
}

// ParseSyncCode reads a code as Code writes it. Case, spaces and dashes don't
// matter.
func ParseSyncCode(s string) ([]byte, error) {
	var out []byte
	var acc uint32
	bits := 0
	for _, r := range strings.ToUpper(s) {
		switch r {
		case ' ', '-', '\t', '\n', '\r':
			continue
		case 'O':
			r = '0'
		case 'I', 'L':
			r = '1'
		case 'U':
			r = 'V'
		}
		v := strings.IndexRune(crockford, r)
		if v < 0 {
			return nil, ErrSyncCode
		}
		acc = acc<<5 | uint32(v)
		bits += 5
		if bits >= 8 {
			out = append(out, byte(acc>>(bits-8)))
			bits -= 8
		}
	}
	if len(out) != syncKeyLen+2 {
		return nil, ErrSyncCode
	}
	k := out[:syncKeyLen]
	sum := sha256.Sum256(k)
	if !bytes.Equal(sum[:2], out[syncKeyLen:]) {
		return nil, ErrSyncCode
	}
	return k, nil
}

// --- the file -------------------------------------------------------------------

func sealSync(key []byte, group string, gen uint64, d *Data) ([]byte, error) {
	g, err := hex.DecodeString(group)
	if err != nil || len(g) != groupLen {
		return nil, ErrSyncOther
	}
	plain, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, syncHeadLen+len(plain)+aead.Overhead())
	out = append(out, syncMagic...)
	out = append(out, g...)
	out = binary.BigEndian.AppendUint64(out, gen)
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out = append(out, nonce...)
	return aead.Seal(out, nonce, plain, out[:syncHdrLen]), nil
}

// SyncHeader reads the group and generation of a sync file without the key.
func SyncHeader(raw []byte) (group string, gen uint64, err error) {
	if len(raw) < syncHeadLen+chacha20poly1305.Overhead || string(raw[:8]) != syncMagic {
		if len(raw) > 7 && string(raw[:7]) == syncMagic[:7] {
			return "", 0, ErrNewerVault
		}
		return "", 0, ErrCorrupt
	}
	return hex.EncodeToString(raw[8 : 8+groupLen]), binary.BigEndian.Uint64(raw[8+groupLen : syncHdrLen]), nil
}

func openSync(key, raw []byte) (d *Data, group string, gen uint64, err error) {
	if len(raw) > maxSyncFile {
		return nil, "", 0, ErrCorrupt
	}
	group, gen, err = SyncHeader(raw)
	if err != nil {
		return nil, "", 0, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, "", 0, err
	}
	plain, err := aead.Open(nil, raw[syncHdrLen:syncHeadLen], raw[syncHeadLen:], raw[:syncHdrLen])
	if err != nil {
		return nil, "", 0, ErrSyncKey
	}
	d = &Data{}
	if err := json.Unmarshal(plain, d); err != nil {
		return nil, "", 0, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	if d.Schema > SchemaVersion {
		return nil, "", 0, ErrNewerVault
	}
	d.normalize()
	return d.shared(), group, gen, nil
}

// --- what is shared -------------------------------------------------------------

// Shared returns a copy of the part of d that sync shares: everything but
// the transfer history (its paths are this device's), the sync setup and
// the settings that are about this device.
func (d *Data) Shared() *Data { return d.shared() }

func (d *Data) shared() *Data {
	s := copyData(d)
	s.Transfers = nil
	s.Sync = nil
	s.Open = nil
	st := &s.Settings
	st.DownloadDir, st.TermDock, st.FolderCounts = "", "", ""
	st.DownloadAuto, st.OneClick, st.StatsOpen = false, false, false
	st.TermDockWidth, st.TermDockHeight, st.BgCloseMin = 0, 0, 0
	st.UploadTogether, st.UploadAtOnce, st.UploadFolds = false, 0, nil
	st.CommandTogether, st.CommandAtOnce, st.CommandFolds = false, 0, nil
	st.HomeFolds, st.GatewayFolds, st.SwitchFolds, st.OpenNetworks = nil, nil, nil, nil
	st.UploadOpen, st.CommandOpen, st.QueueOpen = false, false, false
	st.FoldedCats, st.OpenFolders, st.StartFresh = nil, nil, false
	return s
}

func copyData(d *Data) *Data {
	b, err := json.Marshal(d)
	out := &Data{}
	if err == nil {
		json.Unmarshal(b, out)
	}
	return out
}

func sameData(a, b *Data) bool {
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// applyShared puts the shared data m into d and keeps d's own part.
func (d *Data) applyShared(m *Data) {
	m = copyData(m)
	keep := d.Settings
	d.Hosts, d.Keys, d.Tunnels, d.Bookmarks, d.KnownHosts = m.Hosts, m.Keys, m.Tunnels, m.Bookmarks, m.KnownHosts
	d.Categories, d.Networks = m.Categories, m.Networks
	s := m.Settings
	s.DownloadDir, s.TermDock, s.FolderCounts = keep.DownloadDir, keep.TermDock, keep.FolderCounts
	s.TermDockWidth, s.TermDockHeight, s.BgCloseMin = keep.TermDockWidth, keep.TermDockHeight, keep.BgCloseMin
	s.UploadTogether, s.UploadAtOnce, s.UploadFolds = keep.UploadTogether, keep.UploadAtOnce, keep.UploadFolds
	s.CommandTogether, s.CommandAtOnce, s.CommandFolds = keep.CommandTogether, keep.CommandAtOnce, keep.CommandFolds
	s.HomeFolds, s.GatewayFolds, s.SwitchFolds, s.OpenNetworks = keep.HomeFolds, keep.GatewayFolds, keep.SwitchFolds, keep.OpenNetworks
	s.UploadOpen, s.CommandOpen, s.QueueOpen = keep.UploadOpen, keep.CommandOpen, keep.QueueOpen
	s.FoldedCats, s.OpenFolders, s.StartFresh = keep.FoldedCats, keep.OpenFolders, keep.StartFresh
	s.DownloadAuto, s.OneClick, s.StatsOpen = keep.DownloadAuto, keep.OneClick, keep.StatsOpen
	d.Settings = s
	d.extra = m.extra
	d.normalize()
}

// adoptIDs gives the items of mine that are also in theirs (the same server
// by address, port and user; the same key by fingerprint) the IDs they have
// there, so a device joining a sync doesn't end up with each of them twice.
// It returns the host IDs it changed, old to new.
func adoptIDs(mine, theirs *Data) map[string]string {
	keys := map[string]string{}
	for _, k := range theirs.Keys {
		if k.Fingerprint != "" {
			keys[k.Fingerprint] = k.ID
		}
	}
	keyIDs := map[string]string{}
	for i, k := range mine.Keys {
		if id, ok := keys[k.Fingerprint]; ok && k.Fingerprint != "" && id != k.ID {
			keyIDs[k.ID] = id
			mine.Keys[i].ID = id
		}
	}
	login := func(h Host) string { return strings.ToLower(h.Addr) + "\x00" + itoa(h.Port) + "\x00" + h.User }
	// First the servers that are reached directly, gateways among them; then the
	// networks, by a gateway or the name both have; then the servers in them, since
	// two networks may use the same private addresses.
	hostIDs := map[string]string{}
	match := func(behind bool) {
		there := map[string]string{}
		for _, h := range theirs.Hosts {
			if (h.Net != "") == behind {
				there[login(h)+"\x00"+h.Net] = h.ID
			}
		}
		for i, h := range mine.Hosts {
			if id, ok := there[login(h)+"\x00"+h.Net]; ok && (h.Net != "") == behind && id != h.ID {
				hostIDs[h.ID] = id
				mine.Hosts[i].ID = id
			}
		}
	}
	match(false)
	nets := map[string]string{}
	for i := range mine.Networks {
		n := &mine.Networks[i]
		for j, g := range n.Gates {
			n.Gates[j] = cmp.Or(hostIDs[g], g)
		}
		for _, t := range theirs.Networks {
			if t.ID == n.ID || sameName(t.Name, n.Name) || slices.ContainsFunc(n.Gates, func(g string) bool { return slices.Contains(t.Gates, g) }) {
				nets[n.ID] = t.ID
				n.ID = t.ID
				break
			}
		}
	}
	mine.Networks = uniqueNetworks(mine.Networks)
	for i := range mine.Hosts {
		h := &mine.Hosts[i]
		h.Net = cmp.Or(nets[h.Net], h.Net)
		h.KeyID = cmp.Or(keyIDs[h.KeyID], h.KeyID)
	}
	for i := range mine.KnownHosts {
		if addr, net := SplitNetHost(mine.KnownHosts[i].Host); nets[net] != "" {
			mine.KnownHosts[i].Host = NetHost(addr, nets[net])
		}
	}
	match(true)
	matchAcross(mine, theirs, hostIDs, login)
	for i, t := range mine.Tunnels {
		if id, ok := hostIDs[t.HostID]; ok {
			mine.Tunnels[i].HostID = id
		}
	}
	for i, b := range mine.Bookmarks {
		if id, ok := hostIDs[b.HostID]; ok {
			mine.Bookmarks[i].HostID = id
		}
	}
	return hostIDs
}

// matchAcross is for a server that one device reaches directly and the other through
// a gateway, as with a VPN that only one of them has. It is the same one if there is
// no other with its login and no other key was trusted. It stays behind the gateway,
// which tries directly first from then on, so that it works on both devices.
func matchAcross(mine, theirs *Data, hostIDs map[string]string, login func(Host) string) {
	index := func(d *Data) map[string][]int {
		m := map[string][]int{}
		for i, h := range d.Hosts {
			m[login(h)] = append(m[login(h)], i)
		}
		return m
	}
	there := index(theirs)
	for l, is := range index(mine) {
		js := there[l]
		if len(is) != 1 || len(js) != 1 {
			continue
		}
		m, t := &mine.Hosts[is[0]], theirs.Hosts[js[0]]
		if m.ID == t.ID || (m.Net == "") == (t.Net == "") {
			continue
		}
		net, direct, from := m.Net, theirs, theirs
		if net == "" {
			net, direct = t.Net, mine
		} else {
			from = mine
		}
		n, ok := from.Network(net)
		if _, taken := mine.Host(t.ID); !ok || taken || mine.IsGate(m.ID) || theirs.IsGate(t.ID) {
			continue
		}
		pin, known := direct.KnownHost(m.hostPort())
		name := NetHost(m.hostPort(), net)
		k, pinned := mine.KnownHost(name)
		if !pinned {
			k, pinned = theirs.KnownHost(name)
		}
		if known && pinned && k.Key != pin.Key {
			continue
		}
		if known && !pinned {
			pin.Host = name
			mine.PutKnownHost(pin)
		}
		if _, ok := mine.Network(net); !ok {
			mine.Networks = append(mine.Networks, n)
		}
		mine.EditNetwork(net, func(n *Network) { n.Auto = true })
		hostIDs[m.ID] = t.ID
		m.ID = t.ID
	}
}

// joinBase is what a device that joins (mine, after adoptIDs) is merged against. What the devices
// already syncing say wins, for the settings and for each server, key and trusted host key both
// have: a new device must not change how the others log in, or which server they trust. It only
// fills in what they left empty. Servers and keys that one side has are kept.
func joinBase(mine, theirs *Data) *Data {
	return &Data{
		Settings:   mine.Settings,
		Hosts:      joinItems(mine.Hosts, theirs.Hosts, hostID),
		Keys:       joinItems(mine.Keys, theirs.Keys, keyID),
		KnownHosts: joinItems(mine.KnownHosts, theirs.KnownHosts, knownHostID),
		Networks:   joinItems(mine.Networks, theirs.Networks, networkID),
	}
}

// joinItems returns the items of mine that theirs has too, without the fields that are empty there:
// in a merge those count as changed by mine, the others as unchanged.
func joinItems[T any](mine, theirs []T, id func(T) string) []T {
	has := map[string]object{}
	for _, t := range theirs {
		has[id(t)] = toObject(t)
	}
	var out []T
	for _, m := range mine {
		t, ok := has[id(m)]
		if !ok {
			continue
		}
		o := toObject(m)
		for k := range o {
			switch string(t[k]) {
			case "", `""`, "false", "0", "null":
				delete(o, k)
			}
		}
		var item T
		if b, err := json.Marshal(o); err == nil && json.Unmarshal(b, &item) == nil {
			out = append(out, item)
		}
	}
	return out
}

// --- a round ----------------------------------------------------------------------

// SyncRemote is where the sync file lives.
type SyncRemote interface {
	// Load returns the file, or an error matching fs.ErrNotExist.
	Load() ([]byte, error)
	// Store replaces the file, but only if it is still as it was read:
	// generation gen when existed, absent otherwise. Else ErrSyncRace.
	Store(raw []byte, existed bool, gen uint64) error
}

// SyncResult is a finished round, to be applied with ApplySync.
type SyncResult struct {
	Config   SyncConfig        // the sync setup after the round
	Shared   *Data             // what the file holds now
	Uploaded bool              // the file was written
	Remap    map[string]string // host IDs this device's data changed to (joining)
	from     *Data             // this device's shared data the round started from
}

// SyncRound brings the sync file and local together: it merges what changed
// on both sides since the last sync and writes the file if it needs to.
// local is this device's data; it isn't changed. A cfg from NewSyncConfig
// starts a new sync, one from JoinSyncConfig joins one.
func SyncRound(r SyncRemote, cfg SyncConfig, local *Data) (SyncResult, error) {
	key, err := cfg.key()
	if err != nil {
		return SyncResult{}, err
	}
	from := local.shared()
	starting := cfg.Group != "" && cfg.Gen == 0 && cfg.Base == ""
	joining := cfg.Group == ""
	for try := 0; try < 5; try++ {
		raw, err := r.Load()
		existed := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return SyncResult{}, err
		}
		res := SyncResult{Config: cfg, from: from}
		mine := copyData(from)
		var theirs *Data
		var gen uint64
		switch {
		case existed && starting:
			return SyncResult{}, ErrSyncExists
		case !existed && joining:
			return SyncResult{}, ErrSyncMissing
		case existed:
			var group string
			theirs, group, gen, err = openSync(key, raw)
			if err != nil {
				return SyncResult{}, err
			}
			if joining {
				res.Config.Group = group
				res.Remap = adoptIDs(mine, theirs)
			} else if group != cfg.Group {
				return SyncResult{}, ErrSyncOther
			}
		default:
			// Starting, or the file was deleted on the server: write it
			// again from what this device has.
			gen = cfg.Gen
		}

		merged := mine
		if theirs != nil {
			base := &Data{}
			if joining {
				base = joinBase(mine, theirs)
			}
			if cfg.Base != "" {
				if err := json.Unmarshal([]byte(cfg.Base), base); err != nil {
					base = &Data{}
				}
			}
			merged = mergeData(base, mine, theirs).shared()
		}
		next := gen
		if theirs == nil || !sameData(merged, theirs) {
			next = gen + 1
			out, err := sealSync(key, res.Config.Group, next, merged)
			if err != nil {
				return SyncResult{}, err
			}
			if err := r.Store(out, existed, gen); err != nil {
				if errors.Is(err, ErrSyncRace) {
					continue
				}
				return SyncResult{}, err
			}
			res.Uploaded = true
		}
		b, err := json.Marshal(merged)
		if err != nil {
			return SyncResult{}, err
		}
		res.Config.Gen, res.Config.Base, res.Config.Last = next, string(b), time.Now()
		res.Shared = merged
		return res, nil
	}
	return SyncResult{}, ErrSyncRace
}

// ApplySync takes a finished round over into d, keeping what changed in d
// while the round ran (that goes out with the next round). The sync setup is
// stored unless sync was turned off or set up anew meanwhile; setup says the
// round was the one that set it up.
func (d *Data) ApplySync(res SyncResult, setup bool) {
	if res.Shared == nil {
		return
	}
	now := d.shared()
	d.applyShared(mergeData(res.from, now, res.Shared))
	if setup || (d.Sync.On() && d.Sync.Key == res.Config.Key) {
		c := res.Config
		if id, ok := res.Remap[c.HostID]; ok {
			c.HostID = id
		}
		if d.Sync != nil {
			c.extra = d.Sync.extra
			c.Device, c.Peers, c.LastLAN = d.Sync.Device, d.Sync.Peers, d.Sync.LastLAN
		}
		d.Sync = &c
	}
}

// SyncPending reports whether d has shared changes the sync file hasn't.
func (d *Data) SyncPending() bool {
	if !d.Sync.On() {
		return false
	}
	b, err := json.Marshal(d.shared())
	return err == nil && string(b) != d.Sync.Base
}

// uniqueNetworks drops networks that turned out to be the same as one before.
func uniqueNetworks(list []Network) (out []Network) {
	seen := map[string]bool{}
	for _, n := range list {
		if !seen[n.ID] {
			seen[n.ID] = true
			out = append(out, n)
		}
	}
	return out
}
