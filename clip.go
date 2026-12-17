package tinyuzgo

import (
	"io"

	"golang.org/x/sync/errgroup"
)

type clip struct {
	dataBuffer    []byte
	buffer        []byte
	size          uint
	done          errgroup.Group
	pending       bool
	isToStreamEnd bool
}

func (c *clip) read(reader io.Reader, buffer []byte, clip int, props CompressProperties) error {
	if clip == 0 {
		return nil
	}
	dict := min(len(buffer), int(props.DictSize))
	size := dict + clip
	if cap(c.dataBuffer) < size {
		c.dataBuffer = make([]byte, size)
	} else {
		c.dataBuffer = c.dataBuffer[:size]
	}
	copy(c.dataBuffer, buffer[len(buffer)-dict:])
	_, err := io.ReadFull(reader, c.dataBuffer[dict:])
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

func data(back []byte, coder *code, props CompressProperties) {
	for len(back) != 0 {
		unmatched := min(len(back), int(props.MaxSaveLength))
		coder.Data(back[:unmatched])
		back = back[unmatched:]
	}
}

func (c *clip) compress(clip_size int, isToStreamEnd bool, props CompressProperties) error {
	coder := newCode(c.buffer[:0], props.NeedLiteralLine)
	if clip_size > 0 {
		finder, err := newFinder(c.dataBuffer, coder, props)
		if err != nil {
			return err
		}
		current := len(c.dataBuffer) - clip_size
		back := current
		for current != len(c.dataBuffer) {
			matched, match_len, ok := finder.match(current)
			if ok {
				if current > back {
					data(c.dataBuffer[back:current], coder, props)
				}
				dict_position := current - matched - 1
				coder.Dict(uint(match_len), uint(dict_position))
				current += match_len
				back = current
			} else {
				current++
			}
		}
		if current > back {
			data(c.dataBuffer[back:current], coder, props)
		}
	}
	if !isToStreamEnd {
		coder.ClipEnd()
	} else {
		coder.StreamEnd()
	}
	c.size = coder.MaxDictsize
	c.buffer = coder.Buffer
	return nil
}
