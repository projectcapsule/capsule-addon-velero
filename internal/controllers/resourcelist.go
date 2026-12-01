// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package controllers

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// maxResourceListSize bounds the decompressed resource list of a backup.
const maxResourceListSize = 64 << 20

// ResourceListFetcher downloads the list of objects contained in a backup.
type ResourceListFetcher interface {
	Fetch(ctx context.Context, url string, caCert []byte) (map[string][]string, error)
}

// HTTPResourceListFetcher downloads resource lists through the signed URL Velero provides.
type HTTPResourceListFetcher struct {
	Timeout time.Duration
}

// Fetch implements ResourceListFetcher.
func (f *HTTPResourceListFetcher) Fetch(ctx context.Context, url string, caCert []byte) (map[string][]string, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}

	if len(caCert) > 0 && !pool.AppendCertsFromPEM(caCert) {
		return nil, errors.New("invalid CA certificate of the storage location")
	}

	timeout := f.Timeout
	if timeout == 0 {
		timeout = time.Minute
	}

	httpClient := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		},
		// Signed URLs never redirect: refusing redirects prevents being bounced elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %s downloading the resource list", resp.Status)
	}

	return DecodeResourceList(resp.Body)
}

// DecodeResourceList decodes the gzipped JSON resource list of a Velero backup.
func DecodeResourceList(r io.Reader) (map[string][]string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("invalid resource list: %w", err)
	}
	defer gz.Close()

	limited := &io.LimitedReader{R: gz, N: maxResourceListSize + 1}

	out := map[string][]string{}
	if err = json.NewDecoder(limited).Decode(&out); err != nil {
		return nil, fmt.Errorf("invalid resource list: %w", err)
	}

	if limited.N <= 0 {
		return nil, errors.New("resource list too large")
	}

	return out, nil
}

// ParseGVK parses the keys of a Velero resource list: "apps/v1/Deployment" or "v1/Secret".
func ParseGVK(key string) (schema.GroupVersionKind, bool) {
	parts := strings.Split(key, "/")

	switch len(parts) {
	case 2:
		return schema.GroupVersionKind{Version: parts[0], Kind: parts[1]}, parts[0] != "" && parts[1] != ""
	case 3:
		return schema.GroupVersionKind{Group: parts[0], Version: parts[1], Kind: parts[2]}, parts[1] != "" && parts[2] != ""
	default:
		return schema.GroupVersionKind{}, false
	}
}
