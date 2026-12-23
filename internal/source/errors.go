package source

import (
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("source not found")

var ErrBlocked = errors.New("source blocked")

var ErrPolicy = errors.New("error in policy ")

type RateLimitedError struct {
	RetryAfter time.Duration
}

func (r *RateLimitedError) Error() string {
	fmt.Sprintf("retry after %s", r.RetryAfter)
}
