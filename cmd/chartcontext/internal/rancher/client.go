// Package rancher reads the facts chartcontext needs from the Rancher API (read-only).
package rancher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Client calls the Rancher API at a base URL with an authenticated HTTP client.
type Client struct {
	base *url.URL
	http *http.Client
}

func New(base *url.URL, hc *http.Client) *Client { return &Client{base: base, http: hc} }

// StatusError is a non-2xx API response.
type StatusError struct {
	Code int
	Path string
}

func (e *StatusError) Error() string { return fmt.Sprintf("GET %s: HTTP %d", e.Path, e.Code) }

// IsForbidden and IsNotFound classify StatusErrors.
func IsForbidden(err error) bool { return statusIs(err, http.StatusForbidden, http.StatusUnauthorized) }
func IsNotFound(err error) bool  { return statusIs(err, http.StatusNotFound) }

func statusIs(err error, codes ...int) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	for _, c := range codes {
		if se.Code == c {
			return true
		}
	}
	return false
}

// get decodes the JSON response of GET <base>/<path>?<query> into out.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	u := c.base.JoinPath(path)
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return &StatusError{Code: resp.StatusCode, Path: path}
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("GET %s: decode: %w", path, err)
	}
	return nil
}
