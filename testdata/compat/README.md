# C compatibility fixtures

Generated with [tinyuz 1.1.2](https://github.com/sisong/tinyuz/tree/a382f336bcdeb41ff0691cc16939aea0e2e5f51f),
commit `a382f336bcdeb41ff0691cc16939aea0e2e5f51f`, and its build dependency
HDiffPatch 4.8.0, commit `4c752d8a96452e754d59e34ca8952405e4f0cc7e`.

| Source | Bytes | Contents |
| --- | ---: | --- |
| `empty.raw` | 0 | Empty input |
| `text.raw` | 68 | Four sensor readings |
| `random.raw` | 4,096 | Deterministic xorshift32 bytes, seed 1 |
| `multiblock.raw` | 1,050,000 | Repeated random blocks with distinct offsets |

Every source has two archives, compressed with the default 1 MiB dictionary:

| Archive suffix | Compressor | `NeedLiteralLine` | C decoder |
| --- | --- | --- | --- |
| `.literal.tuz` | `-c` | `true` | `tuz_isNeedLiteralLine=1` (default) |
| `.no-literal.tuz` | `-ci` | `false` | `tuz_isNeedLiteralLine=0` |

The default decoder also accepts archives produced with `-ci`.
`MT=0` builds the original tool without compression worker threads.

Run these commands from the Go repository root to reproduce the fixtures.
Build both decoder modes outside the repository:

```sh
compat_dir=$(mktemp -d)
git clone https://github.com/sisong/tinyuz.git "$compat_dir/tinyuz"
git -C "$compat_dir/tinyuz" checkout --detach a382f336bcdeb41ff0691cc16939aea0e2e5f51f
git clone https://github.com/sisong/HDiffPatch.git "$compat_dir/HDiffPatch"
git -C "$compat_dir/HDiffPatch" checkout --detach 4c752d8a96452e754d59e34ca8952405e4f0cc7e
make -C "$compat_dir/tinyuz" -j2 MT=0
mv "$compat_dir/tinyuz/tinyuz" "$compat_dir/tinyuz/tinyuz-literal"
make -C "$compat_dir/tinyuz" clean MT=0
CFLAGS=-Dtuz_isNeedLiteralLine=0 CXXFLAGS=-Dtuz_isNeedLiteralLine=0 make -C "$compat_dir/tinyuz" -j2 MT=0
```

Generate the source bytes:

```sh
python3 - <<'PY'
from pathlib import Path
root = Path('testdata/compat')
root.mkdir(parents=True, exist_ok=True)
state = 1
block = bytearray()
for _ in range(4096):
    state ^= (state << 13) & 0xffffffff
    state ^= state >> 17
    state ^= (state << 5) & 0xffffffff
    block.append(state & 0xff)
multi = bytearray((block * 257)[:1050000])
for offset in range(0, len(multi) - 7, len(block)):
    multi[offset:offset + 8] = offset.to_bytes(8, 'little')
for name, data in {'empty': b'', 'text': b'sensor=7,temp=21\n' * 4,
                   'random': block, 'multiblock': multi}.items():
    (root / (name + '.raw')).write_bytes(data)
PY
```

Compress and verify each pair (remove existing `.tuz` files before regenerating):

```sh
for name in empty text random multiblock; do
    "$compat_dir/tinyuz/tinyuz-literal" -c "testdata/compat/$name.raw" "testdata/compat/$name.literal.tuz"
    "$compat_dir/tinyuz/tinyuz-literal" -ci "testdata/compat/$name.raw" "testdata/compat/$name.no-literal.tuz"
    "$compat_dir/tinyuz/tinyuz-literal" -d "testdata/compat/$name.literal.tuz" "$compat_dir/$name.literal.raw"
    "$compat_dir/tinyuz/tinyuz" -d "testdata/compat/$name.no-literal.tuz" "$compat_dir/$name.no-literal.raw"
    cmp "testdata/compat/$name.raw" "$compat_dir/$name.literal.raw"
    cmp "testdata/compat/$name.raw" "$compat_dir/$name.no-literal.raw"
done
```

`go test -race ./...` reads the committed fixtures without building or running C.
To check Go output with both C decoders:

```sh
TINYUZ_REQUIRE_C=1 \
TINYUZ_C="$compat_dir/tinyuz/tinyuz-literal" \
TINYUZ_C_NO_LITERAL="$compat_dir/tinyuz/tinyuz" \
go test -count=1 -run '^TestCDecodesGoOutput$' .
```

With `TINYUZ_REQUIRE_C=1`, a missing decoder is a test failure. Without it,
only `TestCDecodesGoOutput` is skipped. CI enables it in the compatibility job.
Benchmarks are optional: `go test -run '^$' -bench . -benchmem`.
