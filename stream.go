package tinyuzgo

import (
	"io"
	"math"
)

func NewReader(reader io.Reader, cache uint32) (*Stream, error) {
	if cache == 0 {
		return nil, CacheSizeError
	}
	dict, err := ReadDictSize(reader)
	if err != nil {
		return nil, err
	}
	size := uint64(dict) + uint64(cache)
	if size > math.MaxInt {
		return nil, CacheSizeError
	}
	s := &Stream{}
	status := s.Open(reader, make([]byte, size), dict, cache)
	if status != OkResult {
		return nil, status
	}
	return s, nil
}

func (s *Stream) lowBits(bit uint32) uint32 {
	count := s.State.TypeCount
	result := s.State.Types
	if count >= bit {
		s.State.TypeCount = count - bit
		s.State.Types = result >> bit
		return result
	} else {
		v := s.Cache.Read()
		bit -= count
		s.State.TypeCount = MaxTypeBitCount - bit
		s.State.Types = v >> bit
		return result | (v << count)
	}
}

func (s *Stream) unpack(bit uint32) (uint32, Result) {
	var v uint32
	for {
		lowBit := s.lowBits(bit)
		if !s.Cache.Finish() {
			return 0, ReadCodeError
		}
		if v > (^uint32(0) >> (bit - 1)) {
			return 0, CodeError
		}
		v = (v << (bit - 1)) + (lowBit & ((1 << (bit - 1)) - 1))
		if lowBit&(1<<(bit-1)) == 0 {
			return v, OkResult
		}
		if v == ^uint32(0) {
			return 0, CodeError
		}
		v++
	}
}

func (s *Stream) readBit() uint32 {
	return s.lowBits(1) & 0x1
}

func (s *Stream) pushBit(v uint32) {
	s.State.Types = (s.State.Types << 1) + v
	s.State.TypeCount++
}

func (s *Stream) length() (uint32, Result) {
	return s.unpack(2)
}

func (s *Stream) positionLength() (uint32, Result) {
	return s.unpack(3)
}

func (s *Stream) dictPosition() (uint32, Result) {
	result := s.Cache.Read()
	if !s.Cache.Finish() {
		return 0, ReadCodeError
	}
	if result < (1 << 7) {
		return result, OkResult
	} else {
		v, status := s.positionLength()
		if status != OkResult {
			return 0, status
		}
		if v > ((^uint32(0) - (1 << 7)) >> 7) {
			return 0, CodeError
		}
		return (result&((1<<7)-1) | v<<7) + (1 << 7), OkResult
	}
}

func (s *Stream) Open(reader io.Reader, buffer []byte, dict_size uint32, cache_size uint32) Result {
	if reader == nil {
		return CodeError
	}
	if dict_size < MinDictSize || dict_size > MaxDictSize {
		return DictSizeError
	}
	if cache_size == 0 {
		return CacheSizeError
	}
	if uint64(dict_size)+uint64(cache_size) > uint64(len(buffer)) {
		return CodeError
	}
	s.Cache.Begin = int(cache_size)
	s.Cache.End = int(cache_size)
	s.Cache.Buffer = buffer[dict_size : uint64(dict_size)+uint64(cache_size)]
	s.Cache.Reader = reader
	s.Cache.err = nil
	s.Dict.Current = 0
	s.Dict.Size = dict_size
	s.Dict.Buffer = buffer[:dict_size:dict_size]
	s.available = 0
	s.result = OkResult
	s.State.Position = 0
	s.State.BackPosition = 1
	s.State.TypeLen = 0
	if NeedLiteralLine {
		s.State.LiteralTypeLen = 0
	}
	s.State.Types = 0
	s.State.TypeCount = 0
	s.State.HaveDataBack = false
	return OkResult
}

func (s *Stream) read() byte {
	var index uint32
	if s.State.Position >= (s.Dict.Size - s.Dict.Current) {
		index = s.State.Position - (s.Dict.Size - s.Dict.Current)
	} else {
		index = s.Dict.Current + s.State.Position
	}
	return s.Dict.Buffer[index]
}

func (s *Stream) write(data byte) {
	if s.available < s.Dict.Size {
		s.available++
	}
	index := s.Dict.Current
	s.Dict.Buffer[index] = data
	index++
	if index < s.Dict.Size {
		s.Dict.Current = index
	} else {
		s.Dict.Current = 0
	}
}

func (s *Stream) PartialDecompress(out []byte, stopAtClipEnd bool) (int, Result) {
	if s.result != OkResult {
		return 0, s.result
	}
	if s.Dict.Size == 0 {
		return 0, DictSizeError
	}
	current := 0
	for {
		if s.State.TypeLen != 0 {
			if current < len(out) {
				data := s.read()
				s.write(data)
				out[current] = data
				current++
				s.State.TypeLen--
				continue
			} else {
				break
			}
		}
		if NeedLiteralLine && s.State.LiteralTypeLen != 0 {
			if current < len(out) {
				data := s.Cache.Read()
				if !s.Cache.Finish() {
					return current, ReadCodeError
				}
				s.write(byte(data))
				out[current] = byte(data)
				current++
				s.State.LiteralTypeLen--
				continue
			} else {
				break
			}
		}
		bit := s.readBit()
		if !s.Cache.Finish() {
			return current, ReadCodeError
		}
		if bit == DictCodeType {
			saved, status := s.length()
			if status != OkResult {
				return current, status
			}
			var dict_pos uint32
			var back uint32
			if s.State.HaveDataBack {
				back = s.readBit()
				if !s.Cache.Finish() {
					return current, ReadCodeError
				}
			}
			if back != 0 {
				dict_pos = s.State.BackPosition
			} else {
				dict_pos, status = s.dictPosition()
				if status != OkResult {
					return current, status
				}
				if dict_pos > BigPositionForLength {
					if saved == ^uint32(0) {
						return current, CodeError
					}
					saved++
				}
			}
			s.State.HaveDataBack = false
			if dict_pos != 0 {
				if dict_pos > s.available {
					return current, DictPositionError
				}
				if saved > ^uint32(0)-MinDictMatchLen {
					return current, CodeError
				}
				s.State.BackPosition = dict_pos
				s.State.TypeLen = saved + MinDictMatchLen
				s.State.Position = s.Dict.Size - dict_pos
				continue
			} else {
				if NeedLiteralLine && saved == uint32(LiteralLine) {
					v, status := s.positionLength()
					if status != OkResult {
						return current, status
					}
					if v > ^uint32(0)-MinLiteralLen {
						return current, CodeError
					}
					s.State.HaveDataBack = true
					s.State.LiteralTypeLen = v + MinLiteralLen
					continue
				}
				s.State.BackPosition = 1
				s.State.TypeCount = 0
				s.State.Types = 0
				if saved == uint32(ClipEnd) {
					if stopAtClipEnd && current != 0 {
						return current, OkResult
					}
					continue
				} else if saved == uint32(StreamEnd) {
					s.result = StreamEndResult
					return current, StreamEndResult
				} else {
					return current, UnknownError
				}
			}
		} else {
			if current < len(out) {
				data := s.Cache.Read()
				if !s.Cache.Finish() {
					return current, ReadCodeError
				}
				s.write(byte(data))
				out[current] = byte(data)
				current++
				s.State.HaveDataBack = true
				continue
			} else {
				s.pushBit(DataCodeType)
				break
			}
		}
	}
	if !s.Cache.Finish() {
		return current, ReadCodeError
	}
	if len(out) == 0 {
		return current, OOBError
	}
	return current, OkResult
}

func (s *memoryStream) read() (uint32, bool) {
	if len(s.Code) == 0 {
		return 0, false
	}
	v := uint32(s.Code[0])
	s.Code = s.Code[1:]
	return v, true
}

func (s *memoryStream) lowBits(bits uint32) (uint32, bool) {
	count := s.TypeCount
	result := s.Types
	if count >= bits {
		s.TypeCount = count - bits
		s.Types = result >> bits
		return result, true
	} else {
		v, ok := s.read()
		if !ok {
			return 0, false
		}
		bits -= count
		s.TypeCount = MaxTypeBitCount - bits
		s.Types = v >> bits
		return result | (v << count), true
	}
}

func (s *memoryStream) readBit() (uint32, bool) {
	v, ok := s.lowBits(1)
	return v & 0x1, ok
}

func (s *memoryStream) unpack(bit uint32) (uint32, Result) {
	var v uint32
	for {
		lowBits, ok := s.lowBits(bit)
		if !ok {
			return 0, ReadCodeError
		}
		if v > (^uint32(0) >> (bit - 1)) {
			return 0, CodeError
		}
		v = (v << (bit - 1)) + (lowBits & ((1 << (bit - 1)) - 1))
		if lowBits&(1<<(bit-1)) == 0 {
			return v, OkResult
		}
		if v == ^uint32(0) {
			return 0, CodeError
		}
		v++
	}
}

func (s *memoryStream) length() (uint32, Result) {
	return s.unpack(2)
}

func (s *memoryStream) positionLength() (uint32, Result) {
	return s.unpack(3)
}

func (s *memoryStream) dictPosition() (uint32, Result) {
	result, ok := s.read()
	if !ok {
		return 0, ReadCodeError
	}
	if result < (1 << 7) {
		return result, OkResult
	} else {
		v, status := s.positionLength()
		if status != OkResult {
			return 0, status
		}
		if v > ((^uint32(0) - (1 << 7)) >> 7) {
			return 0, CodeError
		}
		return (result&((1<<7)-1) | v<<7) + (1 << 7), OkResult
	}
}

func (s *Stream) Read(out []byte) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	n, status := s.PartialDecompress(out, true)
	s.result = status
	switch status {
	case OkResult:
		return n, nil
	case StreamEndResult:
		return n, io.EOF
	case ReadCodeError:
		if s.Cache.err == io.EOF {
			return n, io.ErrUnexpectedEOF
		}
		if s.Cache.err != nil {
			return n, s.Cache.err
		}
	}
	return n, status
}
