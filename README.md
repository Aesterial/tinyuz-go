<div align="center">
  <img src=".github/assets/logo.svg" width="160" alt="">

# tinyuz-go

[![Go Reference](https://pkg.go.dev/badge/github.com/aesterial/tinyuz-go.svg)](https://pkg.go.dev/github.com/aesterial/tinyuz-go)
[![Go 1.25+](https://img.shields.io/badge/Go-1.25%2B-007d9c?labelColor=5c5c5c)](go.mod)
![No cgo required](https://img.shields.io/badge/cgo-free-007d9c?labelColor=5c5c5c)
[![Examples](https://img.shields.io/badge/Examples-007d9c?logo=github&logoColor=white)](#examples)

</div>

tinyuz-go is a Go implementation of [tinyuz](https://github.com/sisong/tinyuz),
a lossless compression format designed for small devices. You can compress
a firmware image on a build server and unpack it on the device with the
original C decoder.

The package works with byte slices and Go's `io.Reader` and `io.Writer`
interfaces. It requires Go 1.25 or later and builds without cgo.

## <img src=".github/assets/native.svg" width="21" alt=""> Quick start

```sh
go get github.com/aesterial/tinyuz-go
```

The package name is `tinyuzgo`. This example compresses a batch of sensor
readings and checks that the decoder recovers every byte. To try it from a
local checkout, save it as `demo/main.go` and run `go run ./demo` from the
repository root.

```go
package main

import (
	"bytes"
	"fmt"
	"io"
	"log"

	"github.com/aesterial/tinyuz-go"
)

func main() {
	data := bytes.Repeat([]byte("sensor=7,temp=21\n"), 256)
	var packed bytes.Buffer

	n, err := tinyuzgo.Compress(&packed, bytes.NewReader(data), int64(len(data)), nil)
	if err != nil {
		log.Fatal(err)
	}

	reader, err := tinyuzgo.NewReader(bytes.NewReader(packed.Bytes()), 8<<10)
	if err != nil {
		log.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		log.Fatal(err)
	}
	if !bytes.Equal(data, decoded) {
		log.Fatal("decoded data differs from input")
	}
	fmt.Printf("%d bytes compressed to %d bytes\n", len(data), n)
}
```

The example prints `4352 bytes compressed to 29 bytes`. All 256 readings
are identical, so the encoder can reuse the first one.

## API

| Task | Function | What to pass |
| --- | --- | --- |
| Compress a known number of bytes | [`Compress`](compress.go) | Destination, source, input length and settings |
| Compress data as it arrives | [`NewWriter`](compress.go) | Destination and settings |
| Read decompressed data | [`NewReader`](stream.go) | Compressed source and a nonzero cache size in bytes |
| Decode into a byte slice | [`Decompress`](decompress.go) | Compressed data and a buffer large enough for the output |
| Reuse decoder memory | [`ReadDictSize`](utils.go) and [`Stream.Open`](stream.go) | The same reader and a buffer for the dictionary and cache |

`Compress` reads exactly the number of bytes you specify and returns the
number of compressed bytes written. Pass `nil` for the default settings.
If you're writing into a `bytes.Buffer`, you can use `MaxCompressedSize`
to reserve space before calling `Compress`.

## Examples

### <img src=".github/assets/stream.svg" width="19" alt=""> Compress a stream of unknown length

Use `NewWriter` for a pipe or an HTTP response body. This function takes
two open streams and leaves both of them open for the caller.

```go
func pack(dst io.Writer, src io.Reader) error {
	writer, err := tinyuzgo.NewWriter(dst, nil)
	if err != nil {
		return err
	}
	_, err = io.Copy(writer, src)
	return errors.Join(err, writer.Close())
}
```

Import `errors` for `errors.Join`. Always check the result of `Close`. It
writes the last buffered bytes and the end marker. Use `Flush` when the
receiver needs data before you're done writing.

### Decode into a fixed buffer

If you know the original size, you can skip the reader and decode straight
into your own slice. The example uses `data` and `packed` from the quick start.

```go
out := make([]byte, len(data))
written, status := tinyuzgo.Decompress(packed.Bytes(), out)
if status != tinyuzgo.StreamEndResult {
	log.Fatal(status)
}
if !bytes.Equal(out[:written], data) {
	log.Fatal("decoded data differs from input")
}
```

A complete decode returns `StreamEndResult`. If the buffer fills up first,
you get `OOBError`. The first four bytes of a tinyuz stream hold the
dictionary size, so you can't use them to predict the output length.
Use `NewReader` with `io.Copy` when the output size is unknown.

### Reuse a decoder buffer

Suppose you have 40 KiB for the dictionary and input cache. You can set
aside 8 KiB for the cache and reject streams that need more than 32 KiB
of history. Pass the same buffer to each successive call.

```go
func unpack(dst io.Writer, src io.Reader, buffer []byte) error {
	const cache = 8 << 10

	dict, err := tinyuzgo.ReadDictSize(src)
	if err != nil {
		return err
	}
	if uint64(dict)+cache > uint64(len(buffer)) {
		return io.ErrShortBuffer
	}

	var stream tinyuzgo.Stream
	if status := stream.Open(src, buffer, dict, cache); status != tinyuzgo.OkResult {
		return status
	}
	_, err = io.Copy(dst, &stream)
	return err
}
```

`ReadDictSize` consumes the header. Pass the reader to `Stream.Open` at
its current position. `NewReader` reads the header itself and allocates
both buffers for you.

## <img src=".github/assets/concurrency.svg" width="21" alt=""> Compression settings

Start with [`DefaultCompressProperties`](types.go) and change only the
fields you need. For a device with a 32 KiB dictionary, replace the
`Compress` call in the quick start with this block.

```go
props := tinyuzgo.DefaultCompressProperties()
props.DictSize = 32 << 10
props.ThreadNum = 4

n, err := tinyuzgo.Compress(&packed, bytes.NewReader(data), int64(len(data)), &props)
```

| Field | Default | Effect |
| --- | ---: | --- |
| `DictSize` | 1 MiB | Limits how far back a match can start. Accepts 1 byte to 1 GiB |
| `MaxSaveLength` | 65,535 | Caps the length of a match or literal run. Accepts 127 to 65,535 bytes |
| `ThreadNum` | 1 | Sets the maximum number of chunks the encoder can compress in parallel |
| `NeedLiteralLine` | `true` | Groups runs of at least 15 literal bytes into a single instruction |

A smaller dictionary reduces the decoder's memory requirements and can
increase the compressed size. The read cache is a separate choice you
make at decode time. Changing it doesn't require recompressing the data.

The quick start fits in one chunk, so raising `ThreadNum` there has no
effect. For larger inputs the encoder can compress several chunks at once
and write them in order. Each worker needs its own working memory.

## Compatibility

We checked both directions against HouSisong's [tinyuz 1.1.2](https://github.com/sisong/tinyuz/tree/a382f336bcdeb41ff0691cc16939aea0e2e5f51f).
The Go and C decoders recovered the original bytes for an empty file, the
readings above and a 1,050,000-byte file that spans several chunks.

If your device's C decoder was built with `tuz_isNeedLiteralLine=0`, set
`props.NeedLiteralLine = false` when compressing in Go. This corresponds
to the original tool's `-ci` mode.
