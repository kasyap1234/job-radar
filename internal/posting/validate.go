package posting

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

func (p Posting) Validate() error {
	if strings.TrimSpace(p.ExternalID) == "" {
		return errors.New("external ID is required ")

	}
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("title is required ")
	}
	if strings.TrimSpace(p.URL) == "" {
		return errors.New("URL is required")
	}
	parsedURL, err := url.Parse(p.URL)
	if err != nil {
		return fmt.Errorf("Parsed url is :%w", err)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return errors.New("URL muse use https or HTTPS")
	}
	if parsedURL.Hostname() == "" {
		return errors.New("URL must contain a hostname")
	}
	switch p.WorkplaceType {
	case "",
		WorkplaceHybrid,
		WorkplaceOnsite,
		WorkplaceUnknown,
		WorkplaceRemote:
	default:
		return fmt.Errorf("invalid workplace type: %q", p.WorkplaceType)
	}
	return nil
}
