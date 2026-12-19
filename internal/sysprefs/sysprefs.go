// Package sysprefs reads the desktop's preferences that the app follows.
//
// Dark tells whether the desktop uses a dark theme; it is false when the
// system has no such setting. WatchDark calls changed after each change and
// blocks; it returns at once where changes can't be watched (macOS), and the
// caller then asks again now and then.
//
// Languages lists the user's languages, the preferred one first, as tags such
// as "ar-EG" or "ar_EG", separated by commas or colons.
package sysprefs

import "strings"

// plistTags turns a printed list, ("ar-EG", "en-US"), into
// ar-EG,en-US. macOS prints its languages that way.
func plistTags(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("()\", \n\t", r) }), ",")
}
