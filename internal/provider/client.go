package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ovh/go-ovh/ovh"
)

const attempts = 30

// client adds to go-ovh what the asynchronous OVHcloud objects need.
type client struct {
	api  *ovh.Client
	poll time.Duration
	// Terraform creates resources in parallel: without this, two mailboxes could take the same free account or slot.
	allocation sync.Mutex
}

func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	if err := c.api.CallAPIWithContext(ctx, method, path, in, out, true); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	return nil
}

func (c *client) get(ctx context.Context, path string, out any) error {
	return c.call(ctx, http.MethodGet, path, nil, out)
}

// listV2 reads every page of an APIv2 collection.
func listV2[T any](ctx context.Context, c *client, path string) ([]T, error) {
	var all []T
	cursor := ""
	for {
		req, err := c.api.NewRequest(http.MethodGet, path, nil, true)
		if err != nil {
			return nil, err
		}
		if cursor != "" {
			req.Header.Set("X-Pagination-Cursor", cursor)
		}
		res, err := c.api.Do(req.WithContext(ctx))
		if err != nil {
			return nil, err
		}
		var page []T
		if err := c.api.UnmarshalResponse(res, &page); err != nil {
			return nil, fmt.Errorf("GET %s: %w", path, err)
		}
		all = append(all, page...)
		if cursor = res.Header.Get("X-Pagination-Cursor-Next"); cursor == "" {
			return all, nil
		}
	}
}

// wait polls until done returns true. A 404 means "not there yet".
func (c *client) wait(ctx context.Context, what string, done func() (bool, error)) error {
	for i := 0; i < attempts; i++ {
		ok, err := done()
		if err != nil && !notFound(err) {
			return err
		}
		if ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.poll):
		}
	}
	return fmt.Errorf("%s is still not ready after %d checks", what, attempts)
}

func notFound(err error) bool {
	var apiErr *ovh.APIError
	return errors.As(err, &apiErr) && apiErr.Code == http.StatusNotFound
}

// join builds a path, escaping each segment after the first.
func join(base string, segments ...string) string {
	for _, s := range segments {
		base += "/" + url.PathEscape(s)
	}
	return base
}

func containsFold(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}
