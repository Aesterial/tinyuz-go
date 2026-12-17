package tinyuzgo

func Decompress(in []byte, out []byte) (int, Result) {
	if len(in) < DictSizeSavedBytes {
		return 0, ReadCodeError
	}
	s := memoryStream{
		Code: in[DictSizeSavedBytes:],
	}
	current := 0
	var dict_back_position uint32 = 1
	haveDataBack := false
	for {
		bit, ok := s.readBit()
		if !ok {
			return current, ReadCodeError
		}
		if bit == DictCodeType {
			saved, status := s.length()
			if status != OkResult {
				return current, status
			}
			var dict_pos uint32
			var back uint32
			if haveDataBack {
				back, ok = s.readBit()
				if !ok {
					return current, ReadCodeError
				}
			}
			if back != 0 {
				dict_pos = dict_back_position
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
			haveDataBack = false
			if dict_pos != 0 {
				if saved > ^uint32(0)-MinDictMatchLen {
					return current, CodeError
				}
				typeLen := saved + MinDictMatchLen
				dict_back_position = dict_pos
				if uint64(dict_pos) > uint64(current) {
					return current, DictPositionError
				}
				if uint64(typeLen) > uint64(len(out)-current) {
					return current, OOBError
				}
				src := current - int(dict_pos)
				for typeLen != 0 {
					out[current] = out[src]
					current++
					src++
					typeLen--
				}
			} else {
				if NeedLiteralLine && saved == uint32(LiteralLine) {
					v, status := s.positionLength()
					if status != OkResult {
						return current, status
					}
					if v > ^uint32(0) - MinLiteralLen {
						return current, CodeError
					}
					literalTypeLen := v + MinLiteralLen
					if uint64(literalTypeLen) > uint64(len(s.Code)) {
						return current, ReadCodeError
					}
					if uint64(literalTypeLen) > uint64(len(out) - current) {
						return current, OOBError
					}
					current += copy(out[current:], s.Code[:literalTypeLen])
					s.Code = s.Code[literalTypeLen:]
					haveDataBack = true
					continue
				}
				dict_back_position = 1
				s.TypeCount = 0
				s.Types = 0
				if saved == uint32(ClipEnd) {
					continue
				} else if saved == uint32(StreamEnd) {
					return current, StreamEndResult
				} else {
					return current, UnknownError
				}
			}
		} else {
			if current < len(out) {
				data, ok := s.read()
				if !ok {
					return current, ReadCodeError
				}
				haveDataBack = true
				out[current] = byte(data)
				current++
			} else {
				return current, OOBError
			}
		}
	}
}
