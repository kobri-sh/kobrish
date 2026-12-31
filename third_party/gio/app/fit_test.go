// SPDX-License-Identifier: Unlicense OR MIT

package app

import "testing"

func TestFitScreen(t *testing.T) {
	for _, c := range [][8]int32{
		// x, y, w, h and what comes out, on a screen of 1920×1080 with a task bar of 48
		{100, 50, 1280, 820, 100, 50, 1280, 820},
		{26, 26, 1920, 1230, 0, 0, 1920, 1032}, // 1280×820 dp at 150%
		{900, 400, 1280, 820, 640, 212, 1280, 820},
		{-30, -10, 500, 600, 0, 0, 500, 600},
	} {
		x, y, w, h := fitScreen(c[0], c[1], c[2], c[3], 0, 0, 1920, 1032)
		if [4]int32{x, y, w, h} != [4]int32(c[4:]) {
			t.Errorf("%v: %d,%d %d×%d", c, x, y, w, h)
		}
	}
	if x, y, w, h := fitScreen(1, 2, 3, 4, 0, 0, 0, 0); x != 1 || y != 2 || w != 3 || h != 4 {
		t.Error("an unknown screen changed the window")
	}
}
