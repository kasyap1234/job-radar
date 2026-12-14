package httpx

import (
	"errors"
	"io"
)

var ErrBodyTooLarge = errors.New("response body too large")

type limitedBody struct {
	body      io.ReadCloser
	remaining int64
	exceeded  bool
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	if b.exceeded {
		return 0, ErrBodyTooLarge
	}

	if b.remaining == 0 {
		var extra [1]byte

		n, err := b.body.Read(extra[:])

		if n > 0 {
			b.exceeded = true
			return 0, ErrBodyTooLarge
		}

		return 0, err
	}

	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}

	n, err := b.body.Read(p)
	b.remaining -= int64(n)

	return n, err
}

func (b *limitedBody) Close() error {
	return b.body.Close()
}
