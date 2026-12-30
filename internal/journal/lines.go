package journal

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

const lineBufferBytes = 64 << 10

// transcriptLine is one line of a transcript. A line of maxTranscriptLine
// bytes or more is oversized: its content is not kept.
type transcriptLine struct {
	data       []byte // without the line break; valid until the next call
	size       int    // bytes taken from the input, the line break included
	oversized  bool
	terminated bool
	header     map[string]string // short fields of an oversized line
}

// lineReader splits a transcript into lines in bounded memory: it holds one
// read buffer and at most maxTranscriptLine bytes of the current line.
type lineReader struct {
	input *bufio.Reader
	line  []byte
}

func newLineReader(input io.Reader) *lineReader {
	return &lineReader{input: bufio.NewReaderSize(input, lineBufferBytes)}
}

// next returns the following line, or io.EOF after the last one.
func (r *lineReader) next() (transcriptLine, error) {
	var out transcriptLine
	var header *lineHeader
	r.line = r.line[:0]
	for {
		chunk, err := r.input.ReadSlice('\n')
		out.size += len(chunk)
		switch {
		case out.oversized:
			header.write(chunk)
		case len(r.line)+len(chunk) > maxTranscriptLine:
			out.oversized = true
			header = newLineHeader()
			header.write(r.line)
			header.write(chunk)
			out.header = header.fields
			r.line = r.line[:0]
		default:
			r.line = append(r.line, chunk...)
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case err == nil:
			out.terminated = true
		case !errors.Is(err, io.EOF) || out.size == 0:
			return transcriptLine{}, err
		}
		out.data = bytes.TrimSuffix(bytes.TrimSuffix(r.line, []byte{'\n'}), []byte{'\r'})
		return out, nil
	}
}

// firstNewline returns the offset of the first line break in [from, to) of the
// input, or -1 when there is none. It reads through a fixed buffer.
func firstNewline(input io.ReaderAt, from, to int) (int, error) {
	buffer := make([]byte, lineBufferBytes)
	for from < to {
		chunk := buffer[:min(len(buffer), to-from)]
		if read, err := input.ReadAt(chunk, int64(from)); read != len(chunk) {
			if err == nil || errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		if at := bytes.IndexByte(chunk, '\n'); at >= 0 {
			return from + at, nil
		}
		from += len(chunk)
	}
	return -1, nil
}

// followsOversizedLine reports whether the line ending just before offset, a
// line start, is oversized. It reads back through a fixed buffer and stops at
// the previous line break.
func followsOversizedLine(input io.ReaderAt, offset int) (bool, error) {
	to := offset - 1 // the line's own break
	limit := max(0, to-maxTranscriptLine+1)
	buffer := make([]byte, lineBufferBytes)
	for to > limit {
		chunk := buffer[:min(len(buffer), to-limit)]
		if read, err := input.ReadAt(chunk, int64(to-len(chunk))); read != len(chunk) {
			if err == nil || errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return false, err
		}
		if bytes.IndexByte(chunk, '\n') >= 0 {
			return false, nil
		}
		to -= len(chunk)
	}
	return limit > 0, nil
}
