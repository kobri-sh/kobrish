package lan

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	NoBroadcast = true
	os.Exit(m.Run())
}
