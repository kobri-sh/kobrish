package store

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Auth methods for a host.
const (
	AuthPassword = "password"
	AuthKey      = "key"
	AuthAgent    = "agent"
)

// Tunnel kinds.
const (
	TunnelLocal   = "local"   // -L
	TunnelRemote  = "remote"  // -R
	TunnelDynamic = "dynamic" // -D (SOCKS5)
)

// Host is a saved server.
type Host struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Addr     string    `json:"addr"`
	Port     int       `json:"port"`
	User     string    `json:"user"`
	Auth     string    `json:"auth"`
	Password string    `json:"password,omitempty"`
	KeyID    string    `json:"key_id,omitempty"`
	StartDir string    `json:"start_dir,omitempty"`
	Favorite bool      `json:"favorite,omitempty"`
	Category string    `json:"category,omitempty"` // Category.ID; "" = none
	LastUsed time.Time `json:"last_used,omitempty"`
	// Critical asks more before what can't be undone (ui/critical.go).
	Critical bool `json:"critical,omitempty"`
	// Order is the place the user gave it within its category, among the pinned
	// servers or the others; 0 = none, after those that have one, by name.
	Order int `json:"order,omitempty"`
	// Net is the Network.ID of the network it is in; "" = reached directly.
	Net string `json:"network,omitempty"`
	// Via was the server in between in test builds before networks (upgradeVia).
	Via string `json:"via_host,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// Label returns "user@addr" (with port when not 22).
func (h Host) Label() string {
	s := h.User + "@" + h.Addr
	if h.Port != 0 && h.Port != 22 {
		s += ":" + itoa(h.Port)
	}
	return s
}

// Title returns the display name, falling back to the address.
func (h Host) Title() string {
	if strings.TrimSpace(h.Name) != "" {
		return h.Name
	}
	return h.Addr
}

// Key is a stored private key.
type Key struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Type        string    `json:"type"`
	PrivatePEM  string    `json:"private_pem"`
	Passphrase  string    `json:"passphrase,omitempty"`
	Public      string    `json:"public"`
	Fingerprint string    `json:"fingerprint"`
	Created     time.Time `json:"created"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// Tunnel is a saved port forward.
type Tunnel struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	HostID     string `json:"host_id"`
	Kind       string `json:"kind"`
	BindAddr   string `json:"bind_addr"`
	BindPort   int    `json:"bind_port"`
	TargetHost string `json:"target_host,omitempty"`
	TargetPort int    `json:"target_port,omitempty"`
	AutoStart  bool   `json:"auto_start,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// Bookmark is a favorite remote folder.
type Bookmark struct {
	ID     string `json:"id"`
	HostID string `json:"host_id"`
	Path   string `json:"path"`
	Name   string `json:"name"`
	// Order is the place among the folders of the server; merges don't keep that
	// of the list. Those that were never moved are all 0.
	Order int `json:"order,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// TransferRecord is a finished transfer in the history.
type TransferRecord struct {
	Name     string    `json:"name"`
	HostName string    `json:"host"`
	Remote   string    `json:"remote"`
	Size     int64     `json:"size"`
	Upload   bool      `json:"upload"`
	OK       bool      `json:"ok"`
	Error    string    `json:"error,omitempty"`
	Time     time.Time `json:"time"`

	// An upload to several servers is one record: Remote is the folder then.
	Items   int `json:"items,omitempty"`   // files, if more than one
	Servers int `json:"servers,omitempty"` // 0: a transfer with one server
	Failed  int `json:"failed,omitempty"`
	Stopped int `json:"stopped,omitempty"`
	// For another try, kept for the newest ones only (keepRetries).
	Left  []string `json:"left,omitempty"`  // IDs of the servers that failed or were stopped
	Files []string `json:"files,omitempty"` // paths on this device

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// KnownHost pins a server host key (TOFU).
type KnownHost struct {
	Host        string    `json:"host"` // addr:port
	Type        string    `json:"type"`
	Key         string    `json:"key"` // base64 wire format
	Fingerprint string    `json:"fingerprint"`
	Added       time.Time `json:"added"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// Settings are user preferences stored inside the vault.
type Settings struct {
	TermFontSize int `json:"term_font_size"`
	// Terminal colours chosen by the user, as "#RRGGBB" or "#RRGGBBAA": background,
	// text, cursor, selection, selected text, then the 16 ANSI colours. A missing or
	// empty entry keeps the default (gnome-terminal's).
	TermPalette  []string `json:"term_palette,omitempty"`
	ShowHidden   bool     `json:"show_hidden"`
	KeepAliveSec int      `json:"keepalive_sec"`
	AutoLockMin  int      `json:"auto_lock_min"`
	DownloadDir  string   `json:"download_dir,omitempty"` // the one chosen last
	// Desktop: downloads go to DownloadDir without asking where to.
	DownloadAuto   bool `json:"download_auto,omitempty"`
	ScrollbackRows int  `json:"scrollback_rows"`
	ConfirmDelete  bool `json:"confirm_delete"`
	// Desktop: a folder opens with one click instead of two.
	OneClick bool `json:"one_click_open,omitempty"`
	// The server's disk, memory and CPU as the large card, not one line.
	StatsOpen     bool `json:"stats_open,omitempty"`
	Parallel      int  `json:"parallel_transfers"`
	StatsInterval int  `json:"stats_interval_sec"`
	// Desktop terminal panel: "" or "right", or "bottom"; sizes in dp, 0 = default.
	TermDock       string `json:"term_dock,omitempty"`
	TermDockWidth  int    `json:"term_dock_width,omitempty"`
	TermDockHeight int    `json:"term_dock_height,omitempty"`
	// Minutes without screen updates (the app in the background) before
	// connections are closed: 0 = default (10 on phones, never on desktop),
	// -1 = never.
	BgCloseMin int `json:"bg_close_min,omitempty"`
	// "N items" for remote folders: "" = always, "wifi" = not on metered
	// networks (phones), "off" = never.
	FolderCounts string `json:"folder_counts,omitempty"`
	// Not used any more: up to Beta-6 the categories folded on the home page. Kept
	// for older builds that open this file.
	FoldedCats []string `json:"folded_cats,omitempty"`
	// Categories (by ID or NoCategory) that the user folded (true) or unfolded on
	// this device, for each page. Those left alone are folded.
	HomeFolds    map[string]bool `json:"home_folds,omitempty"`
	UploadFolds  map[string]bool `json:"upload_folds,omitempty"`
	CommandFolds map[string]bool `json:"command_folds,omitempty"`
	GatewayFolds map[string]bool `json:"gateway_folds,omitempty"`
	SwitchFolds  map[string]bool `json:"switch_folds,omitempty"` // in the search and in the lists to choose from
	// Results of uploads and commands on several servers start unfolded, and so
	// does the list of transfers below the files. On this device.
	UploadOpen  bool `json:"upload_open,omitempty"`
	CommandOpen bool `json:"command_open,omitempty"`
	QueueOpen   bool `json:"queue_open,omitempty"`
	// Networks that are unfolded on the Gateways page of this device, by ID.
	OpenNetworks []string `json:"open_networks,omitempty"`
	// Servers whose saved folders are listed on this device's home page, by ID.
	OpenFolders []string `json:"open_folders,omitempty"`
	// Don't go back to the servers that were open when the app was closed.
	StartFresh bool `json:"start_fresh,omitempty"`
	// Work on several servers, for uploads and for commands: one server after the
	// other unless Together, and then on how many at the same time (0 = default).
	UploadTogether  bool `json:"upload_together,omitempty"`
	UploadAtOnce    int  `json:"upload_at_once,omitempty"`
	CommandTogether bool `json:"command_together,omitempty"`
	CommandAtOnce   int  `json:"command_at_once,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// Data is everything persisted inside the vault.
type Data struct {
	Schema     int              `json:"schema"`
	Hosts      []Host           `json:"hosts"`
	Keys       []Key            `json:"keys"`
	Tunnels    []Tunnel         `json:"tunnels"`
	Bookmarks  []Bookmark       `json:"bookmarks"`
	Transfers  []TransferRecord `json:"transfers"`
	KnownHosts []KnownHost      `json:"known_hosts"`
	Categories []Category       `json:"categories,omitempty"`
	Networks   []Network        `json:"networks,omitempty"`
	Settings   Settings         `json:"settings"`
	// Sync between devices (sync.go): nil when it isn't set up.
	Sync *SyncConfig `json:"sync,omitempty"`
	// What was open on this device, to go back to at the next start; not synced.
	Open *OpenState `json:"open,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

// OpenState is the servers that were open when the app was last used. It is
// always written whole, so there is nothing of newer builds to keep in it.
// Commands and passwords that were typed are never part of it.
type OpenState struct {
	Servers []OpenServer `json:"servers,omitempty"` // in the order of the tabs
	Front   string       `json:"front,omitempty"`   // the ID of the one in front
	Page    string       `json:"page,omitempty"`    // "files", "terminal" or "" (another)
}

// OpenServer is one of them, with its folder and terminals.
type OpenServer struct {
	Host   string     `json:"host"`
	Dir    string     `json:"dir,omitempty"`
	Pinned bool       `json:"pinned,omitempty"`
	Terms  []OpenTerm `json:"terms,omitempty"`
	Term   int        `json:"term,omitempty"` // the one in front
}

// OpenTerm is a terminal tab: its folder and the name the user gave it.
type OpenTerm struct {
	Dir  string `json:"dir,omitempty"`
	Name string `json:"name,omitempty"`
	// Split is how the tab is divided if it has several shells: the others are
	// the next len(Split) terminals. The edges from the outermost, those of the
	// first half before those of the second.
	Split []OpenSplit `json:"split,omitempty"`
}

// OpenSplit is an edge between two parts of a terminal tab.
type OpenSplit struct {
	Down  bool    `json:"down,omitempty"` // above and below, else side by side
	At    float32 `json:"at"`             // the first half's share
	First int     `json:"first"`          // how many shells it has
}

const maxTransferHistory = 200

// NewData returns an empty data set with default settings.
func NewData() *Data {
	d := &Data{}
	d.normalize()
	return d
}

func (d *Data) normalize() {
	s := &d.Settings
	if s.TermFontSize == 0 {
		s.TermFontSize = 14
	}
	if s.KeepAliveSec == 0 {
		s.KeepAliveSec = 20
	}
	// 5000 was the old default (not settable in the app). A full line of
	// history costs ~1 KiB in the emulator, so 5000 rows came to ~53 MiB
	// per busy terminal; 2000 keeps that near 20 MiB.
	if s.ScrollbackRows == 0 || s.ScrollbackRows == 5000 {
		s.ScrollbackRows = 2000
	}
	if s.Parallel == 0 {
		s.Parallel = 2
	}
	if s.StatsInterval == 0 {
		s.StatsInterval = 3
	}
	if d.Sync != nil && !d.Sync.On() {
		d.Sync = nil
	}
	if d.Sync != nil && d.Sync.Device == "" {
		d.Sync.Device = NewID()
	}
	d.upgradeVia()
	for d.Schema < SchemaVersion {
		upgrades[d.Schema](d)
		d.Schema++
	}
}

// SchemaVersion is the newest Data layout this build understands. Raise it
// only for a change that older builds cannot read correctly (adding a field
// with a default doesn't count: older builds keep unknown fields, see
// compat.go). Each raise needs an entry in upgrades and a test.
const SchemaVersion = 1

// upgrades[n] moves data from schema n to n+1. Steps run in order, so a
// vault from any older build reaches SchemaVersion.
var upgrades = [SchemaVersion]func(d *Data){
	// 0 -> 1: vaults from before the schema field. Confirm-before-delete
	// became a setting that defaults to on.
	0: func(d *Data) { d.Settings.ConfirmDelete = true },
}

// NewID returns a random 16 hex char identifier.
func NewID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Host returns the host with id.
func (d *Data) Host(id string) (Host, bool) {
	for _, h := range d.Hosts {
		if h.ID == id {
			return h, true
		}
	}
	return Host{}, false
}

// PutHost inserts or replaces a host by ID.
func (d *Data) PutHost(h Host) Host {
	if h.ID == "" {
		h.ID = NewID()
	}
	if h.Port == 0 {
		h.Port = 22
	}
	for i := range d.Hosts {
		if d.Hosts[i].ID == h.ID {
			d.Hosts[i] = h
			return h
		}
	}
	d.Hosts = append(d.Hosts, h)
	return h
}

// DeleteHost removes a host and everything that references it.
func (d *Data) DeleteHost(id string) {
	d.Hosts = filter(d.Hosts, func(h Host) bool { return h.ID != id })
	d.Tunnels = filter(d.Tunnels, func(t Tunnel) bool { return t.HostID != id })
	d.Bookmarks = filter(d.Bookmarks, func(b Bookmark) bool { return b.HostID != id })
	if d.IsGate(id) { // a network without a gateway stays: directly could be another machine
		d.Networks = slices.Clone(d.Networks)
		for i := range d.Networks {
			d.Networks[i].Gates = filter(d.Networks[i].Gates, func(g string) bool { return g != id })
		}
	}
}

// TouchHost marks a host as used now.
func (d *Data) TouchHost(id string) {
	for i := range d.Hosts {
		if d.Hosts[i].ID == id {
			d.Hosts[i].LastUsed = time.Now()
		}
	}
}

// RecentHosts returns hosts ordered by last use (never-used last).
func (d *Data) RecentHosts() []Host {
	out := append([]Host(nil), d.Hosts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastUsed.After(out[j].LastUsed) })
	return out
}

// Key returns the key with id.
func (d *Data) Key(id string) (Key, bool) {
	for _, k := range d.Keys {
		if k.ID == id {
			return k, true
		}
	}
	return Key{}, false
}

// PutKey inserts or replaces a key by ID.
func (d *Data) PutKey(k Key) Key {
	if k.ID == "" {
		k.ID = NewID()
	}
	for i := range d.Keys {
		if d.Keys[i].ID == k.ID {
			d.Keys[i] = k
			return k
		}
	}
	d.Keys = append(d.Keys, k)
	return k
}

// DeleteKey removes a key; hosts using it fall back to password auth.
func (d *Data) DeleteKey(id string) {
	d.Keys = filter(d.Keys, func(k Key) bool { return k.ID != id })
	for i := range d.Hosts {
		if d.Hosts[i].KeyID == id {
			d.Hosts[i].dropKey()
		}
	}
}

// dropKey makes a host whose key is gone fall back to password auth.
func (h *Host) dropKey() {
	h.KeyID = ""
	if h.Auth == AuthKey {
		h.Auth = AuthPassword
	}
}

// PutTunnel inserts or replaces a tunnel by ID.
func (d *Data) PutTunnel(t Tunnel) Tunnel {
	if t.ID == "" {
		t.ID = NewID()
	}
	for i := range d.Tunnels {
		if d.Tunnels[i].ID == t.ID {
			d.Tunnels[i] = t
			return t
		}
	}
	d.Tunnels = append(d.Tunnels, t)
	return t
}

// DeleteTunnel removes a tunnel.
func (d *Data) DeleteTunnel(id string) {
	d.Tunnels = filter(d.Tunnels, func(t Tunnel) bool { return t.ID != id })
}

// ToggleBookmark adds or removes a favorite folder; reports whether it now exists.
func (d *Data) ToggleBookmark(hostID, path, name string) bool {
	for _, b := range d.Bookmarks {
		if b.HostID == hostID && b.Path == path {
			d.Bookmarks = filter(d.Bookmarks, func(x Bookmark) bool { return x.ID != b.ID })
			return false
		}
	}
	b := Bookmark{ID: NewID(), HostID: hostID, Path: path, Name: name}
	for _, x := range d.Bookmarks {
		if x.HostID == hostID && x.Order > 0 {
			b.Order = max(b.Order, x.Order+1) // last
		}
	}
	d.Bookmarks = append(d.Bookmarks, b)
	return true
}

// Folders lists the saved folders of a server, in the user's order.
func (d *Data) Folders(hostID string) (out []Bookmark) {
	for _, b := range d.Bookmarks {
		if b.HostID == hostID {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, func(a, b Bookmark) int { return cmp.Compare(a.Order, b.Order) })
	return out
}

// MoveBookmark puts a saved folder at place to among those of its server.
func (d *Data) MoveBookmark(id string, to int) {
	i := slices.IndexFunc(d.Bookmarks, func(b Bookmark) bool { return b.ID == id })
	if i < 0 {
		return
	}
	list := d.Folders(d.Bookmarks[i].HostID)
	from := slices.IndexFunc(list, func(b Bookmark) bool { return b.ID == id })
	b := list[from]
	list = slices.Delete(list, from, from+1)
	list = slices.Insert(list, max(0, min(to, len(list))), b)
	place := map[string]int{}
	for n, x := range list {
		place[x.ID] = n + 1
	}
	d.Bookmarks = slices.Clone(d.Bookmarks) // loops over the old list go on
	for n := range d.Bookmarks {
		if p := place[d.Bookmarks[n].ID]; p > 0 {
			d.Bookmarks[n].Order = p
		}
	}
}

// IsBookmarked reports whether path on host is a favorite.
func (d *Data) IsBookmarked(hostID, path string) bool {
	for _, b := range d.Bookmarks {
		if b.HostID == hostID && b.Path == path {
			return true
		}
	}
	return false
}

// keepRetries is how many uploads to several servers can be tried again from the
// history: the lists of a thousand servers would make the vault large.
const keepRetries = 5

func (d *Data) tidyRetries() {
	n := 0
	for i := range d.Transfers {
		if r := &d.Transfers[i]; r.Left != nil || r.Files != nil {
			if n++; n > keepRetries {
				r.Left, r.Files = nil, nil
			}
		}
	}
}

// SetTransfer replaces the record of the same time, or adds r.
func (d *Data) SetTransfer(r TransferRecord) {
	for i, old := range d.Transfers {
		if old.Time.Equal(r.Time) && old.Name == r.Name {
			r.extra = old.extra
			l := append([]TransferRecord{}, d.Transfers...)
			l[i] = r
			d.Transfers = l
			return
		}
	}
	d.AddTransfer(r)
}

// AddTransfer prepends a record and trims history.
func (d *Data) AddTransfer(r TransferRecord) {
	d.Transfers = append([]TransferRecord{r}, d.Transfers...)
	d.tidyRetries()
	if len(d.Transfers) > maxTransferHistory {
		d.Transfers = d.Transfers[:maxTransferHistory]
	}
}

// KnownHost returns the pinned key for host (addr:port).
func (d *Data) KnownHost(host string) (KnownHost, bool) {
	for _, k := range d.KnownHosts {
		if k.Host == host {
			return k, true
		}
	}
	return KnownHost{}, false
}

// PutKnownHost pins or replaces the key for a host.
func (d *Data) PutKnownHost(k KnownHost) {
	for i := range d.KnownHosts {
		if d.KnownHosts[i].Host == k.Host {
			d.KnownHosts[i] = k
			return
		}
	}
	d.KnownHosts = append(d.KnownHosts, k)
}

// DeleteKnownHost forgets a pinned key.
func (d *Data) DeleteKnownHost(host string) {
	d.KnownHosts = filter(d.KnownHosts, func(k KnownHost) bool { return k.Host != host })
}

func filter[T any](in []T, keep func(T) bool) []T {
	out := in[:0]
	for _, v := range in {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// Prefs are non-secret preferences readable before unlocking (so the lock
// screen itself is localized and themed).
type Prefs struct {
	Language string `json:"language"` // "", "en", "ar" ("" = system)
	Theme    string `json:"theme"`    // "", "light", "dark" ("" = system)
	// UpdateCheckOff turns off the daily check for a new release (desktop).
	UpdateCheckOff bool `json:"update_check_off,omitempty"`
	// UpdateSeenBuild is the newest release build already announced, so the
	// "update available" notice shows once per release.
	UpdateSeenBuild int `json:"update_seen_build,omitempty"`
	// ProReminded: the notice that the free trial of sync ends soon was shown.
	ProReminded bool `json:"pro_reminded,omitempty"`
	// BioOffered: the app asked whether to unlock with the fingerprint.
	BioOffered bool `json:"bio_offered,omitempty"`
	// WinW and WinH are the desktop window's size in dp when it isn't
	// maximized (0 = the usual one). The window closed last decides.
	WinW   int  `json:"win_w,omitempty"`
	WinH   int  `json:"win_h,omitempty"`
	WinMax bool `json:"win_max,omitempty"`
	// SysTitle leaves the window's title bar to the system (desktop).
	SysTitle bool `json:"system_title,omitempty"`
	// HideRail hides the bar at the side until the pointer is at the edge, and
	// HideBars the scroll bars (desktop).
	HideRail bool `json:"hide_rail,omitempty"`
	HideBars bool `json:"hide_scroll_bars,omitempty"`

	extra string // JSON fields from newer builds, kept on save (compat.go)
}

const prefsFile = "prefs.json"

// LoadPrefs reads prefs.json from dir; missing files yield defaults.
func LoadPrefs(dir string) Prefs {
	var p Prefs
	if b, err := os.ReadFile(filepath.Join(dir, prefsFile)); err == nil {
		json.Unmarshal(b, &p)
	}
	return p
}

// SavePrefs writes prefs.json to dir. Only what p changed since base (the
// preferences as this window last loaded or saved them) is written over the
// file's current content, so that windows don't undo each other's choices.
// It returns the preferences now in the file.
func SavePrefs(dir string, base, p Prefs) (Prefs, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return p, err
	}
	unlock, err := lockDir(dir)
	if err != nil {
		return p, err
	}
	defer unlock()
	path := filepath.Join(dir, prefsFile)
	if b, err := os.ReadFile(path); err == nil {
		var cur Prefs
		if json.Unmarshal(b, &cur) == nil {
			p = mergeValue(base, p, cur)
		}
	}
	b, _ := json.MarshalIndent(p, "", "  ")
	return p, writeAtomic(path, b)
}

// Stamp changes whenever the vault or the preferences in dir are written,
// created or deleted. It only looks at the file information, so it is cheap
// enough to poll.
func Stamp(dir string) string {
	var b strings.Builder
	for _, name := range []string{vaultFile, prefsFile} {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
			b.WriteString(fi.ModTime().UTC().Format(time.RFC3339Nano) + "/" + itoa(int(fi.Size())))
		}
		b.WriteByte(';')
	}
	return b.String()
}
