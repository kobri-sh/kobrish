// Package assets embeds the fonts shipped with the app (Noto, SIL OFL 1.1).
// The Arabic files are Noto Sans Arabic UI, renamed.
package assets

import (
	_ "embed"
	"fmt"

	"gioui.org/font"
	"gioui.org/font/opentype"
)

var (
	//go:embed fonts/NotoSans-Regular.ttf
	notoSansRegular []byte
	//go:embed fonts/NotoSans-Bold.ttf
	notoSansBold []byte
	//go:embed fonts/NotoSansArabic-Regular.ttf
	notoArabicRegular []byte
	//go:embed fonts/NotoSansArabic-Bold.ttf
	notoArabicBold []byte
	//go:embed fonts/NotoSansMono-Regular.ttf
	notoMonoRegular []byte
	//go:embed fonts/NotoSansMono-Bold.ttf
	notoMonoBold []byte
)

// Typefaces used by the UI. The sans face lists Arabic as a fallback so mixed
// Latin/Arabic strings shape correctly in both directions.
const (
	SansLatin  font.Typeface = "Noto Sans, Noto Sans Arabic"
	SansArabic font.Typeface = "Noto Sans Arabic, Noto Sans"
	Mono       font.Typeface = "Noto Sans Mono, Noto Sans, Noto Sans Arabic"
)

// Collection parses every embedded face.
func Collection() ([]font.FontFace, error) {
	var out []font.FontFace
	for _, src := range [][]byte{
		notoSansRegular, notoSansBold,
		notoArabicRegular, notoArabicBold,
		notoMonoRegular, notoMonoBold,
	} {
		face, err := opentype.Parse(src)
		if err != nil {
			return nil, fmt.Errorf("parse font: %w", err)
		}
		f := face.Font()
		if f.Typeface == "Noto Sans Arabic UI" {
			// The UI variant has tighter vertical metrics for interface text;
			// keep the plain family name the typefaces above refer to.
			f.Typeface = "Noto Sans Arabic"
		}
		out = append(out, font.FontFace{Font: f, Face: face})
	}
	return out, nil
}
