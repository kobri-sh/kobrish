package sysprefs

import (
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const personalize = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

func Dark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalize, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0
}

func WatchDark(changed func()) {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalize, registry.NOTIFY)
	if err != nil {
		return
	}
	defer k.Close()
	for windows.RegNotifyChangeKeyValue(windows.Handle(k), false, windows.REG_NOTIFY_CHANGE_LAST_SET, 0, false) == nil {
		changed()
	}
}

func Languages() string {
	tags, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return ""
	}
	return strings.Join(tags, ",")
}
