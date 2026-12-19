package tinyuzgo_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"testing"

	"github.com/aesterial/tinyuz-go"
)

func testData(size int) []byte {
	block := make([]byte, 32<<10)
	rand.New(rand.NewSource(1)).Read(block)
	data := make([]byte, size)
	for i := 0; i < len(data); i += len(block) {
		copy(data[i:], block)
		if len(data)-i >= 8 {
			binary.LittleEndian.PutUint64(data[i:], uint64(i))
		}
	}
	return data
}

func compressData(t testing.TB, data []byte, props *tinyuzgo.CompressProperties) []byte {
	t.Helper()
	var packed bytes.Buffer
	n, err := tinyuzgo.Compress(&packed, bytes.NewReader(data), int64(len(data)), props)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(packed.Len()) {
		t.Fatalf("Compress wrote %d bytes, reported %d", packed.Len(), n)
	}
	return packed.Bytes()
}

func checkDecoded(t testing.TB, packed, want []byte) {
	t.Helper()
	out := make([]byte, len(want))
	n, status := tinyuzgo.Decompress(packed, out)
	if status != tinyuzgo.StreamEndResult || n != len(want) || !bytes.Equal(out, want) {
		t.Fatalf("Decompress: n=%d, status=%v, want %d matching bytes", n, status, len(want))
	}
	reader, err := tinyuzgo.NewReader(bytes.NewReader(packed), 8<<10)
	if err != nil {
		t.Fatal(err)
	}
	out, err = io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, want) {
		t.Fatalf("NewReader: got %d bytes, want %d matching bytes", len(out), len(want))
	}
}

func TestCompressParallelOrder(t *testing.T) {
	data := testData(4 << 20)
	for _, threads := range []uint{1, 2, 4, 8} {
		t.Run(fmt.Sprintf("threads=%d", threads), func(t *testing.T) {
			props := tinyuzgo.DefaultCompressProperties()
			props.ThreadNum = threads
			checkDecoded(t, compressData(t, data, &props), data)
		})
	}
}

func TestCompressShortInput(t *testing.T) {
	for _, size := range []int{0, 7, 1 << 20} {
		for _, threads := range []uint{1, 4} {
			t.Run(fmt.Sprintf("size=%d/threads=%d", size, threads), func(t *testing.T) {
				data := testData(size)
				props := tinyuzgo.DefaultCompressProperties()
				props.ThreadNum = threads
				_, err := tinyuzgo.Compress(io.Discard, bytes.NewReader(data), int64(size+1), &props)
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("got %v, want %v", err, io.ErrUnexpectedEOF)
				}
			})
		}
	}
}

type shortWriter struct {
	bytes.Buffer
	limit int
}

func (w *shortWriter) Write(data []byte) (int, error) {
	return w.Buffer.Write(data[:min(len(data), max(0, w.limit-w.Len()))])
}

func TestCompressShortWrite(t *testing.T) {
	data := testData(1 << 20)
	for _, limit := range []int{3, 5} {
		for _, threads := range []uint{1, 4} {
			t.Run(fmt.Sprintf("limit=%d/threads=%d", limit, threads), func(t *testing.T) {
				out := &shortWriter{limit: limit}
				props := tinyuzgo.DefaultCompressProperties()
				props.ThreadNum = threads
				n, err := tinyuzgo.Compress(out, bytes.NewReader(data), int64(len(data)), &props)
				if !errors.Is(err, io.ErrShortWrite) {
					t.Fatalf("got %v, want %v", err, io.ErrShortWrite)
				}
				if n != int64(limit) || out.Len() != limit {
					t.Fatalf("written=%d, reported=%d, want %d", out.Len(), n, limit)
				}
			})
		}
	}
}

type writerOnly struct{ io.Writer }

func TestCompressDictionaryHeaderBySink(t *testing.T) {
	data := bytes.Repeat([]byte("sensor=7,temp=21\n"), 1<<17)
	props := tinyuzgo.DefaultCompressProperties()
	var direct, wrapped bytes.Buffer
	for _, dst := range []io.Writer{&direct, writerOnly{&wrapped}} {
		if _, err := tinyuzgo.Compress(dst, bytes.NewReader(data), int64(len(data)), &props); err != nil {
			t.Fatal(err)
		}
	}
	checkDecoded(t, direct.Bytes(), data)
	checkDecoded(t, wrapped.Bytes(), data)
	for i, packed := range [][]byte{direct.Bytes(), wrapped.Bytes()} {
		dict, err := tinyuzgo.ReadDictSize(bytes.NewReader(packed))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && uint(dict) >= props.DictSize || i == 1 && uint(dict) != props.DictSize {
			t.Fatalf("sink=%d: dictionary=%d, configured=%d", i, dict, props.DictSize)
		}
	}
}
