package tinyuzgo_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/aesterial/tinyuz-go"
)

type byteReader struct {
	data        []byte
	eofWithData bool
}

func (r *byteReader) Read(out []byte) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	out[0] = r.data[0]
	r.data = r.data[1:]
	if len(r.data) == 0 && r.eofWithData {
		return 1, io.EOF
	}
	return 1, nil
}

func TestReaderShortReads(t *testing.T) {
	data := testData(64 << 10)
	packed := compressData(t, data, nil)
	for _, eofWithData := range []bool{false, true} {
		t.Run(fmt.Sprintf("EOF-with-data=%t", eofWithData), func(t *testing.T) {
			reader, err := tinyuzgo.NewReader(&byteReader{packed, eofWithData}, 1024)
			if err != nil {
				t.Fatal(err)
			}
			out, err := io.ReadAll(reader)
			if err != nil || !bytes.Equal(out, data) {
				t.Fatalf("err=%v, got %d bytes, want %d matching bytes", err, len(out), len(data))
			}
		})
	}
}

func TestStreamReopen(t *testing.T) {
	data := [][]byte{testData(128 << 10), bytes.Repeat([]byte("second archive\n"), 127)}
	packed := make([][]byte, len(data))
	var maxDict uint32
	for i := range data {
		packed[i] = compressData(t, data[i], nil)
		dict, err := tinyuzgo.ReadDictSize(bytes.NewReader(packed[i]))
		if err != nil {
			t.Fatal(err)
		}
		maxDict = max(maxDict, dict)
	}
	const cache = 1024
	buffer := make([]byte, maxDict+cache)
	var stream tinyuzgo.Stream
	for i := range packed {
		src := &byteReader{packed[i], true}
		dict, err := tinyuzgo.ReadDictSize(src)
		if err != nil {
			t.Fatal(err)
		}
		if status := stream.Open(src, buffer, dict, cache); status != tinyuzgo.OkResult {
			t.Fatal(status)
		}
		out, err := io.ReadAll(&stream)
		if err != nil || !bytes.Equal(out, data[i]) {
			t.Fatalf("archive=%d: err=%v, got %d bytes, want %d matching bytes", i, err, len(out), len(data[i]))
		}
	}
}

func TestReadDictSize(t *testing.T) {
	for _, dict := range []uint32{1, 1 << 20, tinyuzgo.MaxDictSize, 0, tinyuzgo.MaxDictSize + 1} {
		t.Run(fmt.Sprint(dict), func(t *testing.T) {
			var header [4]byte
			binary.LittleEndian.PutUint32(header[:], dict)
			got, err := tinyuzgo.ReadDictSize(bytes.NewReader(header[:]))
			if dict == 0 || dict > tinyuzgo.MaxDictSize {
				if !errors.Is(err, tinyuzgo.DictSizeError) {
					t.Fatalf("got %v, want %v", err, tinyuzgo.DictSizeError)
				}
			} else if err != nil || got != dict {
				t.Fatalf("dict=%d, err=%v, want %d", got, err, dict)
			}
		})
	}
}

func TestStreamDictionarySize(t *testing.T) {
	for _, dict := range []uint32{0, tinyuzgo.MaxDictSize + 1} {
		t.Run(fmt.Sprint(dict), func(t *testing.T) {
			var header [4]byte
			binary.LittleEndian.PutUint32(header[:], dict)
			if _, err := tinyuzgo.NewReader(bytes.NewReader(header[:]), 1024); !errors.Is(err, tinyuzgo.DictSizeError) {
				t.Fatalf("NewReader: got %v, want %v", err, tinyuzgo.DictSizeError)
			}
			var stream tinyuzgo.Stream
			if status := stream.Open(bytes.NewReader(nil), make([]byte, 1025), dict, 1024); status != tinyuzgo.DictSizeError {
				t.Fatalf("Stream.Open: got %v, want %v", status, tinyuzgo.DictSizeError)
			}
		})
	}
}
