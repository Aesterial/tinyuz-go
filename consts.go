package tinyuzgo

const (
	VERSION_MAJOR   = 1
	VERSION_MINOR   = 1
	VERSION_RELEASE = 2
	VERSION         = "1.1.2"
)

const (
	NeedLiteralLine                  = true
	MinLiteralLen                    = 15
	MaxDictSize                      = 1 << 30
	MinDictSize                      = 1
	DictSizeSavedBytes               = 4
	MaxTypeBitCount                  = 8
	BigPositionForLength             = (1 << 11) + (1 << 9) + (1 << 7) - 1
	MinOfMaxSaveLength               = 127
	MaxOfMaxSaveLength               = 1024*64 - 1
	MinBestClipSize                  = 1024 * 256
	MaxBestClipSize                  = (MaxDictSize - 1) / 3
	MinDictMatchLen                  = 2
	DictLenPackBit                   = 1
	DictPosLenPackBit                = 2
	NullConstValue            uint32 = ^uint32(0)
	MatchStep                        = 1024 * 8
	MatchStepShort                   = 256
	ShortPositionForLen              = (1 << 7) - 2
	MaxShortPositionCount            = 128
	ShortGroupHashSize               = 256
	MaxPackedPositionByteSize        = 8*3/2 + 1
)

type CodeType = byte

const (
	DictCodeType = iota
	DataCodeType
)

type CtrlType = byte

const (
	_ CtrlType = iota
	LiteralLine
	ClipEnd
	StreamEnd
)

type Result byte

const (
	OkResult Result = iota
	StreamEndResult
)

const (
	UnknownError Result = iota + 10
	StreamEndError
)

const (
	ReadCodeError Result = iota + 20
	DictSizeError
	CacheSizeError
	DictPositionError
	OOBError
	CodeError
)

func (r Result) Error() string {
	switch r {
	case OkResult:
		return "ok"
	case StreamEndResult:
		return "end of stream"
	case UnknownError:
		return "unknown control type"
	case StreamEndError:
		return "invalid end of stream"
	case ReadCodeError:
		return "cannot read compressed data"
	case DictSizeError:
		return "invalid dictionary size"
	case CacheSizeError:
		return "invalid cache size"
	case DictPositionError:
		return "invalid dictionary position"
	case OOBError:
		return "output buffer too small"
	default:
		return "invalid compressed data"
	}
}
