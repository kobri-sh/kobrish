package text

import (
	"testing"

	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// TestTabStops: what follows a tab starts at the next stop, however long the text before it is. (kobrish)
func TestTabStops(t *testing.T) {
	txt := []rune("\ta\tabc\tb")
	out := shaping.Output{}
	for i := range txt {
		out.Glyphs = append(out.Glyphs, shaping.Glyph{ClusterIndex: i, RuneCount: 1, GlyphCount: 1, Advance: fixed.I(10)})
		out.Advance += fixed.I(10)
	}
	outs := []shaping.Output{out}
	tabStops(outs, txt)
	var x fixed.Int26_6
	at := map[int]fixed.Int26_6{}
	for i, g := range outs[0].Glyphs {
		at[i] = x
		x += g.Advance
	}
	if at[1] != fixed.I(40) || at[3] != fixed.I(80) || at[7] != fixed.I(120) {
		t.Errorf("a at %v, abc at %v, b at %v; want 40, 80, 120", at[1], at[3], at[7])
	}
	if outs[0].Advance != x {
		t.Errorf("the run is %v wide, its glyphs %v", outs[0].Advance, x)
	}
	if r := replaceTabs(txt); r[0] != ' ' || txt[0] != '\t' {
		t.Error("the text itself must keep its tabs")
	}
}
