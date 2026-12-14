package httpx

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLimitedBody(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		limit   int64
		want    string
		wantErr error
	}{
		{
			name:  "below limit",
			data:  "ABC",
			limit: 5,
			want:  "ABC",
		},
		{
			name:  "exact limit",
			data:  "ABCDE",
			limit: 5,
			want:  "ABCDE",
		},
		{
			name:    "exceeds limit",
			data:    "ABCDEFG",
			limit:   5,
			want:    "ABCDE",
			wantErr: ErrBodyTooLarge,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := &limitedBody{
				body: io.NopCloser(
					strings.NewReader(tt.data),
				),
				remaining: tt.limit,
			}
			defer body.Close()

			data, err := io.ReadAll(body)

			assert.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.want, string(data))
		})
	}
}
