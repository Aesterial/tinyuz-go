package tinyuzgo

import "io"

func ReadDictSize(reader io.Reader) (uint32, error) {
	var saved [DictSizeSavedBytes]byte
	if reader == nil {
		return 0, CodeError
	}
	_, err := io.ReadFull(reader, saved[:])
	if err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return 0, err
	}
	var v uint32
	for i, b := range saved {
		v |= uint32(b) << (8 * i)
	}
	if v < MinDictSize || v > MaxDictSize {
		return 0, DictSizeError
	}
	return v, nil
}