// SPDX-License-Identifier: Unlicense OR MIT

package explorer

import (
	"errors"
	"io"
)

// errMultiDone marks the end of a multi-document import: the platform code
// delivers one result per chosen document, then one carrying errMultiDone.
var errMultiDone = errors.New("explorer: multi import done")

// collectMulti reads results until errMultiDone. On an error the documents
// already opened are closed. No documents at all means the user cancelled.
func collectMulti(ch <-chan result) ([]io.ReadCloser, error) {
	var files []io.ReadCloser
	for {
		r := <-ch
		switch {
		case r.error == errMultiDone:
			if len(files) == 0 {
				return nil, ErrUserDecline
			}
			return files, nil
		case r.error != nil:
			for _, f := range files {
				f.Close()
			}
			return nil, r.error
		}
		files = append(files, r.file.(io.ReadCloser))
	}
}
