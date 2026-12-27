package term

import "testing"

// TestRTLPunctuation: a sentence with an Arabic comma is one phrase, and the full stop of a line that begins in Arabic
// belongs to it; otherwise the parts of "the connection is back at 21:29, …" were drawn in the wrong order.
func TestRTLPunctuation(t *testing.T) {
	g := newRig(t)
	line := []rune("عاد في 21:29، ويعمل الأمر.")
	g.print(string(line), "الأمر.")
	if s := rtlSpans(g.tm.rowCells(0)); len(s) != 1 || s[0] != (span{0, len(line)}) {
		t.Errorf("spans %v, want one of %d cells", s, len(line))
	}
	// After a prompt the line stays as it was: the full stop follows the text.
	g.print("\r\n$ سلام.", "سلام.")
	if s := rtlSpans(g.tm.rowCells(1)); len(s) != 1 || s[0] != (span{2, 6}) {
		t.Errorf("after a prompt: %v", s)
	}
}
