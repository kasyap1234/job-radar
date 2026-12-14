package httpx

import (
	"net/http"
	"time"
)

const maxBodyBytes int64 = 10 * 1024 * 1024

type Client struct {
	client    *http.Client
	userAgent string
}

func New(timeout time.Duration, userAgent string) *Client {
	return &Client{
		client: &http.Client{
			Timeout: timeout,
		},
		userAgent: userAgent,
	}
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	// return c.client.Do(req)
	resp, err := c.client.Do(req)
	if err != nil {
		return resp, err
	}
	resp.Body = &limitedBody{
		body:      resp.Body,
		remaining: maxBodyBytes,
	}
	return resp, nil
}
