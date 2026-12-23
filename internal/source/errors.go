package source

import (
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("source not found")

var ErrBlocked = errors.New("source blocked")

var ErrPolicy = errors.New("blocked by policy ")

type RateLimitedError struct {
	RetryAfter time.Duration
}

func (r *RateLimitedError) Error() string {
	return fmt.Sprintf("retry after %s", r.RetryAfter)
}

type ParseError struct {
	Err error
}

func (p *ParseError) Error() string {
	return fmt.Sprintf("parse error :%v", p.Err)
}

func (p *ParseError) Unwrap() error {
	return p.Err
}
