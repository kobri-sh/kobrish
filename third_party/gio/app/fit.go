// SPDX-License-Identifier: Unlicense OR MIT

package app

// kobrish: a window that is larger than the screen is cut to it, and one that
// would stand partly outside is moved in.
func fitScreen(x, y, w, h, left, top, right, bottom int32) (int32, int32, int32, int32) {
	fit := func(at, size, from, to int32) (int32, int32) {
		if to <= from {
			return at, size
		}
		size = min(size, to-from)
		return max(from, min(at, to-size)), size
	}
	x, w = fit(x, w, left, right)
	y, h = fit(y, h, top, bottom)
	return x, y, w, h
}
