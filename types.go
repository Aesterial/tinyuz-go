package tinyuzgo

import "io"

type CompressProperties struct {
	DictSize        uint
	MaxSaveLength   uint
	ThreadNum       uint
	NeedLiteralLine bool
}

func DefaultCompressProperties() CompressProperties {
	return CompressProperties{
		DictSize:        1 << 20,
		MaxSaveLength:   MaxOfMaxSaveLength,
		ThreadNum:       1,
		NeedLiteralLine: NeedLiteralLine,
	}
}

type InputCache struct {
	Begin  int
	End    int
	Buffer []byte
	Reader io.Reader
	err    error
}

func (c *InputCache) Update() bool {
	if c.Begin != c.End {
		return false
	}
	c.Begin = 0
	c.End = 0
	if c.Reader == nil || c.err != nil || len(c.Buffer) == 0 {
		return false
	}
	for range 100 {
		c.End, c.err = c.Reader.Read(c.Buffer)
		if c.End != 0 || c.err != nil {
			return c.End != 0
		}
	}
	c.err = io.ErrNoProgress
	return false
}

func (c *InputCache) Read() uint32 {
	if c.Begin == c.End {
		if !c.Update() {
			return 0
		}
	}
	value := c.Buffer[c.Begin]
	c.Begin++
	return uint32(value)
}

func (c *InputCache) Finish() bool {
	return c.End != 0
}

type Dict struct {
	Current uint32
	Size    uint32
	Buffer  []byte
}

type State struct {
	Position       uint32
	BackPosition   uint32
	TypeLen        uint32
	Types          uint32
	TypeCount      uint32
	LiteralTypeLen uint32
	HaveDataBack   bool
}

type Stream struct {
	Cache     InputCache
	Dict      Dict
	State     State
	available uint32
	result    Result
}

type memoryStream struct {
	Code      []byte
	Types     uint32
	TypeCount uint32
}
