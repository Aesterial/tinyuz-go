package tinyuzgo_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/aesterial/tinyuz-go"
)

var compatFixtures = []string{"empty", "text", "random", "multiblock"}

func TestDecodeCFixtures(t *testing.T) {
	for _, name := range compatFixtures {
		for _, mode := range []string{"literal", "no-literal"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				raw, err := os.ReadFile(filepath.Join("testdata", "compat", name+".raw"))
				if err != nil {
					t.Fatal(err)
				}
				packed, err := os.ReadFile(filepath.Join("testdata", "compat", name+"."+mode+".tuz"))
				if err != nil {
					t.Fatal(err)
				}
				checkDecoded(t, packed, raw)
			})
		}
	}
}

func TestCDecodesGoOutput(t *testing.T) {
	if os.Getenv("TINYUZ_REQUIRE_C") != "1" {
		t.Skip("set TINYUZ_REQUIRE_C=1, TINYUZ_C and TINYUZ_C_NO_LITERAL to run C compatibility tests")
	}
	for _, mode := range []struct {
		literal bool
		env     string
	}{{true, "TINYUZ_C"}, {false, "TINYUZ_C_NO_LITERAL"}} {
		decoder := os.Getenv(mode.env)
		if decoder == "" {
			t.Fatalf("%s must point to the original C tinyuz decoder", mode.env)
		}
		decoder, err := exec.LookPath(decoder)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range compatFixtures {
			for _, api := range []string{"Compress", "NewWriter"} {
				t.Run(fmt.Sprintf("literal=%t/%s/%s", mode.literal, name, api), func(t *testing.T) {
					raw, err := os.ReadFile(filepath.Join("testdata", "compat", name+".raw"))
					if err != nil {
						t.Fatal(err)
					}
					props := tinyuzgo.DefaultCompressProperties()
					props.NeedLiteralLine = mode.literal
					props.ThreadNum = 4
					var packed []byte
					if api == "Compress" {
						packed = compressData(t, raw, &props)
					} else {
						var buffer bytes.Buffer
						writer, err := tinyuzgo.NewWriter(&buffer, &props)
						if err != nil {
							t.Fatal(err)
						}
						if n, err := writer.Write(raw); err != nil || n != len(raw) {
							t.Fatalf("Write: n=%d, err=%v", n, err)
						}
						if err := writer.Close(); err != nil {
							t.Fatal(err)
						}
						packed = buffer.Bytes()
					}
					dir := t.TempDir()
					archive := filepath.Join(dir, "go.tuz")
					output := filepath.Join(dir, "decoded.raw")
					if err := os.WriteFile(archive, packed, 0600); err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if log, err := exec.CommandContext(ctx, decoder, "-d", archive, output).CombinedOutput(); err != nil {
						t.Fatalf("C decoder: %v\n%s", err, log)
					}
					decoded, err := os.ReadFile(output)
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(decoded, raw) {
						t.Fatalf("C decoded %d bytes, want %d matching bytes", len(decoded), len(raw))
					}
				})
			}
		}
	}
}
