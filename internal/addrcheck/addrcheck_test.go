// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

package addrcheck_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/projectcapsule/capsule-addon-velero/internal/addrcheck"
)

func TestCheckEndpoint(t *testing.T) {
	t.Parallel()

	resolver := func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "s3.example.com":
			return []netip.Addr{netip.MustParseAddr("8.8.4.4")}, nil
		case "rebind.example.com":
			return []netip.Addr{netip.MustParseAddr("8.8.4.4"), netip.MustParseAddr("10.0.0.5")}, nil
		case "partner.example.com":
			return []netip.Addr{netip.MustParseAddr("172.20.1.10")}, nil
		case "flaky.example.com":
			return nil, errors.New("i/o timeout")
		default:
			return nil, nil
		}
	}

	cases := map[string]struct {
		allowed, denied []string
		endpoint        string
		ok              bool
		// unresolved errors leave the endpoint undecided: they are not a refusal.
		unresolved bool
	}{
		"public host":                {endpoint: "https://s3.example.com", ok: true},
		"public ip":                  {endpoint: "https://8.8.8.8:9000", ok: true},
		"http refused":               {endpoint: "http://s3.example.com"},
		"credentials refused":        {endpoint: "https://user:pass@s3.example.com"},
		"loopback":                   {endpoint: "https://127.0.0.1"},
		"metadata service":           {endpoint: "https://169.254.169.254"},
		"private":                    {endpoint: "https://10.1.2.3"},
		"cgnat":                      {endpoint: "https://100.64.1.1"},
		"ipv6 loopback":              {endpoint: "https://[::1]:443"},
		"ipv4 mapped private":        {endpoint: "https://[::ffff:10.0.0.1]"},
		"one private answer":         {endpoint: "https://rebind.example.com"},
		"unresolvable":               {endpoint: "https://nowhere.example.com", unresolved: true},
		"resolver failure":           {endpoint: "https://flaky.example.com", unresolved: true},
		"allowed private network":    {endpoint: "https://partner.example.com", allowed: []string{"172.20.0.0/16"}, ok: true},
		"denied public network":      {endpoint: "https://s3.example.com", denied: []string{"8.8.0.0/16"}},
		"deny wins over allow":       {endpoint: "https://partner.example.com", allowed: []string{"172.20.0.0/16"}, denied: []string{"172.20.1.0/24"}},
		"nat64 refused":              {endpoint: "https://[64:ff9b::a00:1]"},
		"documentation range public": {endpoint: "https://192.0.2.10"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c, err := addrcheck.New(tc.allowed, tc.denied)
			if err != nil {
				t.Fatal(err)
			}

			c.Lookup = resolver

			err = c.CheckEndpoint(context.Background(), tc.endpoint)
			if tc.ok && err != nil {
				t.Fatalf("expected success, got %v", err)
			}

			if !tc.ok && err == nil {
				t.Fatal("expected an error")
			}

			if got := errors.Is(err, addrcheck.ErrUnresolved); got != tc.unresolved {
				t.Fatalf("unresolved = %t, want %t: %v", got, tc.unresolved, err)
			}
		})
	}
}
