package sysprefs

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// The setting comes from the desktop portal, which GNOME, KDE and others share.
const (
	portalName = "org.freedesktop.portal.Desktop"
	portalPath = "/org/freedesktop/portal/desktop"
	settings   = "org.freedesktop.portal.Settings"
	namespace  = "org.freedesktop.appearance"
	key        = "color-scheme"
)

func Dark() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return false
	}
	defer conn.Close()
	// Read rather than the newer ReadOne, which Ubuntu 22.04 doesn't have.
	var v dbus.Variant
	if err := conn.Object(portalName, portalPath).CallWithContext(ctx, settings+".Read", 0, namespace, key).Store(&v); err != nil {
		return false
	}
	return isDark(v)
}

// isDark reads a color-scheme: 1 prefers dark, 2 light, 0 says nothing. Read
// wraps it in a second variant.
func isDark(v dbus.Variant) bool {
	if inner, ok := v.Value().(dbus.Variant); ok {
		v = inner
	}
	n, _ := v.Value().(uint32)
	return n == 1
}

func WatchDark(changed func()) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer conn.Close()
	err = conn.AddMatchSignal(dbus.WithMatchObjectPath(portalPath), dbus.WithMatchInterface(settings),
		dbus.WithMatchMember("SettingChanged"), dbus.WithMatchArg(0, namespace))
	if err != nil {
		return
	}
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	for s := range signals {
		if len(s.Body) > 1 && s.Body[0] == namespace && s.Body[1] == key {
			changed()
		}
	}
}

// Languages reads the locale variables, in the order gettext uses them.
func Languages() string {
	locale := ""
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			locale, _, _ = strings.Cut(v, ".")
			break
		}
	}
	if locale == "" || locale == "C" || locale == "POSIX" {
		return "" // LANGUAGE doesn't count then
	}
	if v := os.Getenv("LANGUAGE"); v != "" {
		return v
	}
	return locale
}
