package tinyuzgo_test

import (
	"bytes"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/aesterial/tinyuz-go"
)

func TestWriterClipBoundary(t *testing.T) {
	for _, size := range []int{349524, 349525, 349526} {
		for _, chunk := range []int{size, 8191} {
			t.Run(fmt.Sprintf("size=%d/chunk=%d", size, chunk), func(t *testing.T) {
				data := testData(size)
				var packed bytes.Buffer
				writer, err := tinyuzgo.NewWriter(&packed, nil)
				if err != nil {
					t.Fatal(err)
				}
				for begin := 0; begin < len(data); begin += chunk {
					part := data[begin:min(begin+chunk, len(data))]
					if n, err := writer.Write(part); err != nil || n != len(part) {
						t.Fatalf("Write: n=%d, err=%v", n, err)
					}
				}
				if err := writer.Close(); err != nil {
					t.Fatal(err)
				}
				checkDecoded(t, packed.Bytes(), data)
			})
		}
	}
}

func TestWriterFlushBeforeClose(t *testing.T) {
	src, dst := io.Pipe()
	t.Cleanup(func() {
		src.Close()
		dst.Close()
	})
	writer, err := tinyuzgo.NewWriter(dst, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := bytes.Repeat([]byte("first portion\n"), 256)
	tail := bytes.Repeat([]byte("last portion\n"), 128)
	type readResult struct {
		data []byte
		err  error
	}
	firstRead := make(chan readResult, 1)
	tailRead := make(chan readResult, 1)
	go func() {
		reader, err := tinyuzgo.NewReader(src, 1024)
		if err != nil {
			firstRead <- readResult{err: err}
			return
		}
		out := make([]byte, len(first))
		_, err = io.ReadFull(reader, out)
		firstRead <- readResult{out, err}
		if err != nil {
			return
		}
		out, err = io.ReadAll(reader)
		if err == nil {
			var end [1]byte
			if n, eof := reader.Read(end[:]); n != 0 || eof != io.EOF {
				err = fmt.Errorf("after tail: n=%d, err=%v, want EOF", n, eof)
			}
		}
		tailRead <- readResult{out, err}
	}()
	flushed := make(chan error, 1)
	go func() {
		if _, err := writer.Write(first); err != nil {
			flushed <- err
			return
		}
		flushed <- writer.Flush()
	}()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case got := <-firstRead:
		if got.err != nil || !bytes.Equal(got.data, first) {
			t.Fatalf("before Close: err=%v, matching data=%v", got.err, bytes.Equal(got.data, first))
		}
	case <-timer.C:
		t.Fatal("timed out reading flushed data before Close")
	}
	select {
	case err := <-flushed:
		if err != nil {
			t.Fatal(err)
		}
	case <-timer.C:
		t.Fatal("Flush timed out")
	}
	closed := make(chan error, 1)
	go func() {
		defer dst.Close()
		if _, err := writer.Write(tail); err != nil {
			closed <- err
			return
		}
		closed <- writer.Close()
	}()
	select {
	case got := <-tailRead:
		if got.err != nil || !bytes.Equal(got.data, tail) {
			t.Fatalf("after Close: err=%v, matching tail=%v", got.err, bytes.Equal(got.data, tail))
		}
	case <-timer.C:
		t.Fatal("timed out reading tail and EOF")
	}
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-timer.C:
		t.Fatal("Close timed out")
	}
}
