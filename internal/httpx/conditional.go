package httpx

import "net/http"

type Validators struct {
	ETag         string
	LastModified string
}

func ExtractValidators(resp *http.Response) Validators {
	etag := resp.Header.Get("ETag")
	lastModified := resp.Header.Get("Last-Modified")
	return Validators{
		ETag:         etag,
		LastModified: lastModified,
	}
}

func ApplyValidators(req *http.Request, v Validators) {
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if v.ETag != "" {
		req.Header.Set("If-None-Match", v.ETag)

	}
	if v.LastModified != "" {
		req.Header.Set("If-Modified-Since", v.LastModified)
	}
}
