// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestCachedLookup(t *testing.T) {
	t.Parallel()

	calls := 0
	fail := true
	clock := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

	l := NewCachedLookup(func(_ context.Context, name string) (metav1.Object, error) {
		calls++
		if fail {
			return nil, errors.New("boom")
		}

		return &metav1.ObjectMeta{Name: name}, nil
	}, time.Minute)
	l.now = func() time.Time { return clock }

	if _, err := l.Get(context.Background(), "a"); err == nil {
		t.Fatal("expected the error to surface")
	}

	fail = false

	if _, err := l.Get(context.Background(), "a"); err != nil || calls != 2 {
		t.Fatalf("errors must not be cached (calls=%d, err=%v)", calls, err)
	}

	if _, err := l.Get(context.Background(), "a"); err != nil || calls != 2 {
		t.Fatalf("hits must be served from the cache (calls=%d)", calls)
	}

	clock = clock.Add(2 * time.Minute)

	if _, err := l.Get(context.Background(), "a"); err != nil || calls != 3 {
		t.Fatalf("expired entries must be refreshed (calls=%d)", calls)
	}
}
