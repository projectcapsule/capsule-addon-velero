// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package cronutil_test

import (
	"testing"
	"time"

	"github.com/projectcapsule/capsule-addon-velero/internal/cronutil"
)

func TestMinInterval(t *testing.T) {
	t.Parallel()

	ref := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

	cases := map[string]struct {
		spec    string
		want    time.Duration
		wantErr bool
	}{
		"daily":              {spec: "0 2 * * *", want: 24 * time.Hour},
		"every five minutes": {spec: "*/5 * * * *", want: 5 * time.Minute},
		"twice a day uneven": {spec: "0 1,3 * * *", want: 2 * time.Hour},
		"every descriptor":   {spec: "@every 6h", want: 6 * time.Hour},
		"hourly descriptor":  {spec: "@hourly", want: time.Hour},
		"weekly":             {spec: "0 0 * * 0", want: 7 * 24 * time.Hour},
		"empty":              {spec: "", wantErr: true},
		"garbage":            {spec: "not a cron", wantErr: true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := cronutil.MinInterval(tc.spec, ref)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %s", got)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
