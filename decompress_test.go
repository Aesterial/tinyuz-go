package tinyuzgo_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/aesterial/tinyuz-go"
)

func TestDecompressOutputSize(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("x"), testData(128 << 10)} {
		t.Run(fmt.Sprintf("size=%d", len(data)), func(t *testing.T) {
			packed := compressData(t, data, nil)
			out := make([]byte, len(data))
			n, status := tinyuzgo.Decompress(packed, out)
			if status != tinyuzgo.StreamEndResult || n != len(data) || !bytes.Equal(out, data) {
				t.Fatalf("exact buffer: n=%d, status=%v, want %d matching bytes", n, status, len(data))
			}
			if len(data) == 0 {
				return
			}
			n, status = tinyuzgo.Decompress(packed, out[:len(out)-1])
			if status != tinyuzgo.OOBError {
				t.Fatalf("short buffer: n=%d, status=%v, want %v", n, status, tinyuzgo.OOBError)
			}
		})
	}
}
