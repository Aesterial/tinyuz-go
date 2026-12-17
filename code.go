package tinyuzgo

type code struct {
	Buffer           []byte
	NeedLiteralLine  bool
	TypesIndex       uint
	TypeCount        uint
	DictPositionBack uint
	MaxDictsize      uint
	HaveDataBack     bool
}

func newCode(v []byte, needLiteralLine bool) *code {
	return &code{
		Buffer:           v,
		NeedLiteralLine:  needLiteralLine,
		DictPositionBack: 1,
		MaxDictsize:      uint(MinDictSize),
	}
}

func bufferCount(v uint, pack uint, dec *uint) uint {
	var count uint = 1
	d := v
	for {
		m := uint(1) << (count * pack)
		if m == 0 || v < m {
			break
		}
		v -= m
		count++
	}
	if dec != nil {
		*dec = d - v
	}
	return count
}

func lenBit(v uint, pack uint) uint {
	return bufferCount(v, pack, nil) * (pack + 1)
}

func dictPositionBit(position uint) uint {
	position++
	isOut := position >= 1<<7
	if isOut {
		position -= 1 << 7
		return 1 + 8 + lenBit(position>>7, DictPosLenPackBit)
	}
	return 1 + 8
}

var position2bit = func() (table [1024 * 32]byte) {
	for i := range table {
		table[i] = byte(dictPositionBit(uint(i)))
	}
	return
}()

var length2bit = func() (table [1024 * 8]byte) {
	for i := range table {
		table[i] = byte(lenBit(uint(i), DictLenPackBit))
	}
	return
}()

func (c *code) DataBit(data uint) uint {
	if c.NeedLiteralLine && data >= MinLiteralLen {
		len := data - MinLiteralLen
		return data*8 + 1 + 2 + 8 + lenBit(len, DictPosLenPackBit)
	}
	return data * (1 + 8)
}

func (c *code) DictLenBit(match uint, pos uint, isSavedSamePos bool) uint {
	len := match - MinDictMatchLen
	if !isSavedSamePos && pos >= BigPositionForLength {
		len--
	}
	if len < uint(cap(length2bit)) {
		return uint(length2bit[len])
	} else if len < match {
		return lenBit(len, DictLenPackBit)
	}
	return match*(1+1+8) + 128
}

func (c *code) DictPositionBit(position uint, haveData uint, samePos bool) uint {
	if samePos && haveData != 0 {
		return 2
	} else if position < uint(len(position2bit)) {
		return uint(position2bit[position]) + haveData
	}
	return dictPositionBit(position) + haveData
}

func (c *code) Type(bit uint) {
	if c.TypeCount == 0 {
		c.TypesIndex = uint(len(c.Buffer))
		c.Buffer = append(c.Buffer, 0)
	}
	c.Buffer[c.TypesIndex] |= byte(bit << c.TypeCount)
	c.TypeCount++
	if c.TypeCount == MaxTypeBitCount {
		c.TypeCount = 0
	}
}

func (c *code) len(v uint, pack uint) {
	var dec uint
	count := bufferCount(v, pack, &dec)
	v -= dec
	for count > 0 {
		count--
		for i := range pack {
			c.Type((v >> (count*pack + i)) & 1)
		}
		if count > 0 {
			c.Type(1)
		} else {
			c.Type(0)
		}
	}
}

func (c *code) DictSize(size uint) {
	for range DictSizeSavedBytes {
		c.Buffer = append(c.Buffer, byte(size&0xFF))
		size >>= 8
	}
}

func (c *code) Data(buffer []byte) {
	len := len(buffer)
	if c.NeedLiteralLine && len >= MinLiteralLen {
		c.Ctrl(LiteralLine)
		c.len(uint(len-MinLiteralLen), DictPosLenPackBit)
		c.Buffer = append(c.Buffer, buffer...)
	} else {
		for _, v := range buffer {
			c.Type(uint(DataCodeType))
			c.Buffer = append(c.Buffer, v)
		}
	}
	c.HaveDataBack = true
}

func (c *code) DictPosition(position uint) {
	if position >= 1<<7 {
		position -= 1 << 7
		c.Buffer = append(c.Buffer, byte(position&0x7F)|0x80)
		c.len(position>>7, DictPosLenPackBit)
	} else {
		c.Buffer = append(c.Buffer, byte(position))
	}
}

func (c *code) Dict(match uint, dict_position uint) {
	c.Type(uint(DictCodeType))
	saved := dict_position + 1
	if saved > c.MaxDictsize {
		c.MaxDictsize = saved
	}
	samePos := c.DictPositionBack == saved
	savedSamePos := samePos && c.HaveDataBack
	len := match - MinDictMatchLen
	if !savedSamePos {
		if saved > BigPositionForLength {
			len--
		}
	}
	c.len(len, DictLenPackBit)
	if c.HaveDataBack {
		if savedSamePos {
			c.Type(1)
		} else {
			c.Type(0)
		}
	}
	if !savedSamePos {
		c.DictPosition(saved)
	}
	c.HaveDataBack = false
	c.DictPositionBack = saved
}

func (c *code) Ctrl(ctrl CtrlType) {
	c.Type(uint(DictCodeType))
	c.len(uint(ctrl), DictLenPackBit)
	if c.HaveDataBack {
		c.Type(0)
	}
	c.DictPosition(0)
}

func (c *code) Reset() {
	c.TypeCount = 0
	c.DictPositionBack = 1
	c.HaveDataBack = false
}

func (c *code) ClipEnd() {
	c.Ctrl(ClipEnd)
	c.Reset()
}

func (c *code) StreamEnd() {
	c.Ctrl(StreamEnd)
	c.Reset()
}
