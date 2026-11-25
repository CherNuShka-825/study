// Package buffer: its just a buffer
package buffer

type Buffer struct {
	data  []byte
	start int
	end   int
}

func New(size int) *Buffer {
	return &Buffer{
		data: make([]byte, size),
	}
}

func (b *Buffer) Len() int {
	return b.end - b.start
}

func (b *Buffer) Readable() []byte {
	return b.data[b.start:b.end]
}

func (b *Buffer) Writable() []byte {
	if b.end == len(b.data) && b.start > 0 {
		copy(b.data, b.data[b.start:b.end])
		b.end -= b.start
		b.start = 0
	}

	return b.data[b.end:]
}

func (b *Buffer) Produced(n int) {
	b.end += n
}

func (b *Buffer) Consumed(n int) {
	b.start += n

	if b.start == b.end {
		b.start = 0
		b.end = 0
	}
}
