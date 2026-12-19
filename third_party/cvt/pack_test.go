package cvt

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// TestPack: packing changes nothing that can be seen, whichever method comes
// first afterwards.
func TestPack(t *testing.T) {
	const text = "plain\r\n\x1b[44mblue   \x1b[0m\r\n日本 wide\r\n\x1b[4munder\x1b[0m   \r\n" +
		"a line that is too long for this narrow screen and goes on\r\n\x1b[41m\x1b[K\x1b[0mend"
	cells := func(se *SafeEmulator) (out []uv.Cell) {
		for y := range 10 {
			for x := range 30 {
				out = append(out, *se.CellAt(x, y))
			}
		}
		return out
	}
	same := func(what string, a, b *SafeEmulator) {
		t.Helper()
		ca, cb := cells(a), cells(b)
		for i := range ca {
			if !ca[i].Equal(&cb[i]) || ca[i].Link != cb[i].Link {
				t.Fatalf("%s: cell %d,%d is %+v, want %+v", what, i%30, i/30, cb[i], ca[i])
			}
		}
	}
	for what, do := range map[string]func(*SafeEmulator){
		"read":    func(*SafeEmulator) {},
		"write":   func(se *SafeEmulator) { se.Write([]byte("\x1b[2;5Hmore\x1b[10;1H\n\nlines")) },
		"resize":  func(se *SafeEmulator) { se.Resize(40, 12); se.Resize(30, 10) },
		"alt":     func(se *SafeEmulator) { se.Write([]byte("\x1b[?1049hfull\x1b[?1049l")) },
		"setcell": func(se *SafeEmulator) { se.SetCell(29, 9, &uv.Cell{Content: "x", Width: 1}) },
	} {
		a, b := NewSafeEmulator(30, 10), NewSafeEmulator(30, 10)
		a.Write([]byte(text))
		b.Write([]byte(text))
		b.Pack()
		b.Pack()
		n := 0
		for _, l := range b.scrs[0].buf.Lines {
			n += cap(l)
		}
		if n > 150 { // of 300
			t.Errorf("%d cells kept", n)
		}
		do(a)
		do(b)
		same(what, a, b)
		b.Pack()
		if w, h := b.Width(), b.Height(); w != 30 || h != 10 {
			t.Errorf("size %d×%d", w, h)
		}
	}
}
