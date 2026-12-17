package tinyuzgo

import (
	"bytes"
	"io"
	"math"
)

type encoder struct {
	writer                  io.Writer
	props                   CompressProperties
	buffer                  []byte
	workers                 []*clip
	current                 int
	current_buffer_position int64
	dictSizeMax             uint
}

func newEncoder(writer io.Writer, props *CompressProperties) (*encoder, error) {
	if writer == nil {
		return nil, ErrInvalidArgument
	}
	self := DefaultCompressProperties()
	if props != nil {
		self = *props
		if self.DictSize < uint(MinDictSize) || self.DictSize > uint(MaxDictSize) {
			return nil, ErrInvalidConfig
		}
		if self.MaxSaveLength < MinOfMaxSaveLength || self.MaxSaveLength > MaxOfMaxSaveLength {
			return nil, ErrInvalidConfig
		}
	}
	self.ThreadNum = max(self.ThreadNum, 1)
	return &encoder{writer: writer, props: self, dictSizeMax: uint(MinDictSize)}, nil
}

func (e *encoder) size() int {
	size := (e.props.DictSize + 1) / 3
	return int(max(MinBestClipSize, min(size, uint(MaxBestClipSize))))
}

func (e *encoder) wait() {
	for _, work := range e.workers {
		work.done.Wait()
	}
}

func (e *encoder) write(reader io.Reader, size int, isToStreamEnd bool) error {
	if e.current == len(e.workers) {
		e.workers = append(e.workers, &clip{})
	}
	work := e.workers[e.current]
	if err := work.read(reader, e.buffer, size, e.props); err != nil {
		return err
	}
	e.buffer = work.dataBuffer
	work.pending = true
	work.isToStreamEnd = isToStreamEnd
	if e.props.ThreadNum > 1 {
		work.done.Go(func() error {
			return work.compress(size, isToStreamEnd, e.props)
		})
	} else {
		if err := work.compress(size, isToStreamEnd, e.props); err != nil {
			return err
		}
	}
	e.current++
	if uint(e.current) == e.props.ThreadNum {
		e.current = 0
	}
	if e.current < len(e.workers) {
		return e.flush(e.workers[e.current])
	}
	return nil
}

func flushWorker(writer io.Writer, buffer []byte) (int64, error) {
	n, err := writer.Write(buffer)
	if n != len(buffer) && err == nil {
		err = io.ErrShortWrite
	}
	return int64(n), err
}

func (e *encoder) flush(work *clip) error {
	if !work.pending {
		return nil
	}
	if err := work.done.Wait(); err != nil {
		return err
	}
	work.pending = false
	e.dictSizeMax = max(e.dictSizeMax, work.size)
	if e.current_buffer_position == 0 {
		var coder code
		size := e.props.DictSize
		if work.isToStreamEnd {
			size = e.dictSizeMax
		}
		coder.DictSize(size)
		n, err := flushWorker(e.writer, coder.Buffer)
		e.current_buffer_position += n
		if err != nil {
			return err
		}
	}
	n, err := flushWorker(e.writer, work.buffer)
	e.current_buffer_position += n
	return err
}

func (e *encoder) drain() error {
	for i := range e.workers {
		work := e.workers[(e.current+i)%len(e.workers)]
		if err := e.flush(work); err != nil {
			return err
		}
	}
	e.current = 0
	return nil
}

type Writer struct {
	encoder *encoder
	buffer  []byte
	err     error
}

func NewWriter(writer io.Writer, props *CompressProperties) (*Writer, error) {
	e, err := newEncoder(writer, props)
	if err != nil {
		return nil, err
	}
	return &Writer{encoder: e}, nil
}

func (w *Writer) finish(err error) error {
	w.encoder.wait()
	w.encoder = nil
	w.buffer = nil
	w.err = err
	return err
}

func (w *Writer) Write(data []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.encoder == nil {
		return 0, io.ErrClosedPipe
	}
	size := w.encoder.size()
	current := 0
	for len(data)-current > size-len(w.buffer) {
		n := size - len(w.buffer)
		clip := data[current : current+n]
		if len(w.buffer) != 0 {
			w.buffer = append(w.buffer, clip...)
			clip = w.buffer
		}
		if err := w.encoder.write(bytes.NewReader(clip), size, false); err != nil {
			return current, w.finish(err)
		}
		w.buffer = w.buffer[:0]
		current += n
	}
	w.buffer = append(w.buffer, data[current:]...)
	return len(data), nil
}

func (w *Writer) Flush() error {
	if w.err != nil {
		return w.err
	}
	if w.encoder == nil {
		return io.ErrClosedPipe
	}
	if len(w.buffer) != 0 {
		if err := w.encoder.write(bytes.NewReader(w.buffer), len(w.buffer), false); err != nil {
			return w.finish(err)
		}
		w.buffer = w.buffer[:0]
	}
	if err := w.encoder.drain(); err != nil {
		return w.finish(err)
	}
	return nil
}

func (w *Writer) Close() error {
	if w.encoder == nil {
		return w.err
	}
	if err := w.encoder.write(bytes.NewReader(w.buffer), len(w.buffer), true); err != nil {
		return w.finish(err)
	}
	return w.finish(w.encoder.drain())
}

func MaxCompressedSize(data uint64) uint64 {
	u := data/8 + 1
	count := data/MinBestClipSize + 1
	extra := u + 1 + MaxPackedPositionByteSize + 4*count + 4
	if data > math.MaxUint64-extra {
		return math.MaxUint64
	}
	return data + extra
}

func updateDictSize(writer io.Writer, current_buffer_position int64, size uint) error {
	var coder code
	coder.DictSize(size)
	switch out := writer.(type) {
	case *bytes.Buffer:
		copy(out.Bytes()[int64(out.Len())-current_buffer_position:], coder.Buffer)
	case io.WriteSeeker:
		position, err := out.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil
		}
		if writer, ok := out.(io.WriterAt); ok {
			n, err := writer.WriteAt(coder.Buffer, position-current_buffer_position)
			if err == nil && n != len(coder.Buffer) {
				err = io.ErrShortWrite
			}
			return err
		}
		if _, err := out.Seek(-current_buffer_position, io.SeekCurrent); err != nil {
			return err
		}
		if _, err := flushWorker(out, coder.Buffer); err != nil {
			return err
		}
		_, err = out.Seek(position, io.SeekStart)
		return err
	}
	return nil
}

func Compress(writer io.Writer, reader io.Reader, size int64, props *CompressProperties) (int64, error) {
	if reader == nil || size < 0 {
		return 0, ErrInvalidArgument
	}
	enc, err := newEncoder(writer, props)
	if err != nil {
		return 0, err
	}
	defer enc.wait()
	if int64(enc.props.DictSize) > size {
		enc.props.DictSize = uint(max(size, 1))
	}
	clipSize := int64(enc.size())
	clipCount := size/clipSize + 1
	if size > 0 {
		clipSize = (size-1)/clipCount + 1
		clipCount = (size-1)/clipSize + 1
	}
	enc.props.ThreadNum = uint(min(uint64(enc.props.ThreadNum), uint64(clipCount)))
	for begin := int64(0); ; {
		end := begin + min(clipSize, size-begin)
		isToStreamEnd := end == size
		if err := enc.write(reader, int(end-begin), isToStreamEnd); err != nil {
			return enc.current_buffer_position, err
		}
		if isToStreamEnd {
			break
		}
		begin = end
	}
	if err := enc.drain(); err != nil {
		return enc.current_buffer_position, err
	}
	if clipCount > 1 && enc.dictSizeMax < enc.props.DictSize {
		if err := updateDictSize(writer, enc.current_buffer_position, enc.dictSizeMax); err != nil {
			return enc.current_buffer_position, err
		}
	}
	return enc.current_buffer_position, nil
}
