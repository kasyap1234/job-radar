package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClientDo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()

	client := New(time.Second, "JobRadar/1.0")
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

}

func TestUserAgent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "JobRadar/1.0", r.UserAgent())
			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()
	client := New(time.Second, "JobRadar/1.0")
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

}

func TestPreserveUserAgent(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {

			assert.Equal(t, "CustomAgent/2.0", r.UserAgent())
			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()

	client := New(time.Second, "JobRadar/1.0")
	req, err := http.NewRequest(http.MethodGet, server.URL, nil)

	require.NoError(t, err)
	req.Header.Set("User-Agent", "CustomAgent/2.0")
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

}

func TestClientTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		},
	))
	defer server.Close()

	client := New(50*time.Millisecond, "JobRadar/1.0")

	req, err := http.NewRequest(http.MethodGet, server.URL, nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	if resp != nil {
		defer resp.Body.Close()
	}

	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Nil(t, resp)
}
