package tinyuzgo_test

import (
	"bytes"
	"fmt"
	"io"
	"testing"

	"github.com/aesterial/tinyuz-go"
)

func BenchmarkCompressScaling(b *testing.B) {
	for _, size := range []int{4 << 20, 16 << 20} {
		data := testData(size)
		for _, threads := range []uint{1, 2, 4, 8} {
			b.Run(fmt.Sprintf("%dMiB/threads=%d", size>>20, threads), func(b *testing.B) {
				props := tinyuzgo.DefaultCompressProperties()
				props.ThreadNum = threads
				var packed bytes.Buffer
				packed.Grow(int(tinyuzgo.MaxCompressedSize(uint64(size))))
				src := bytes.NewReader(data)
				b.SetBytes(int64(size))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					packed.Reset()
					src.Reset(data)
					if _, err := tinyuzgo.Compress(&packed, src, int64(size), &props); err != nil {
						b.Fatal(err)
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(packed.Len()), "archive-B")
			})
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	data := testData(4 << 20)
	packed := compressData(b, data, nil)
	dict, err := tinyuzgo.ReadDictSize(bytes.NewReader(packed))
	if err != nil {
		b.Fatal(err)
	}
	b.Run("Decompress", func(b *testing.B) {
		out := make([]byte, len(data))
		b.SetBytes(int64(len(data)))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			n, status := tinyuzgo.Decompress(packed, out)
			if n != len(data) || status != tinyuzgo.StreamEndResult {
				b.Fatalf("n=%d, status=%v", n, status)
			}
		}
	})
	for _, cache := range []uint32{1 << 10, 8 << 10, 32 << 10} {
		b.Run(fmt.Sprintf("NewReader/cache=%dKiB", cache>>10), func(b *testing.B) {
			src := bytes.NewReader(packed)
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				src.Reset(packed)
				reader, err := tinyuzgo.NewReader(src, cache)
				if err != nil {
					b.Fatal(err)
				}
				if n, err := io.Copy(io.Discard, reader); err != nil || n != int64(len(data)) {
					b.Fatalf("n=%d, err=%v", n, err)
				}
			}
		})
		b.Run(fmt.Sprintf("Stream.Open/cache=%dKiB", cache>>10), func(b *testing.B) {
			buffer := make([]byte, dict+cache)
			code := packed[tinyuzgo.DictSizeSavedBytes:]
			src := bytes.NewReader(code)
			var stream tinyuzgo.Stream
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				src.Reset(code)
				if status := stream.Open(src, buffer, dict, cache); status != tinyuzgo.OkResult {
					b.Fatal(status)
				}
				if n, err := io.Copy(io.Discard, &stream); err != nil || n != int64(len(data)) {
					b.Fatalf("n=%d, err=%v", n, err)
				}
			}
		})
	}
}
