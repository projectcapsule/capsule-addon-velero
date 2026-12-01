// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package addrcheck checks the endpoints of storage provided by Tenants, so that
// a Velero instance cannot be used as a pivot towards internal networks.
package addrcheck

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// specialPurpose lists ranges that are refused unless explicitly allowed,
// on top of loopback, private, link-local, multicast and unspecified addresses.
var specialPurpose = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this" network
	netip.MustParsePrefix("100.64.0.0/10"),   // shared address space (CGNAT)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64, may reach IPv4 internal ranges
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local-use NAT64
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
}

// ErrUnresolved means the host of an endpoint could not be resolved: the endpoint is neither
// accepted nor refused, and the check must be run again later.
var ErrUnresolved = errors.New("endpoint cannot be resolved")

// LookupFunc resolves a host name.
type LookupFunc func(ctx context.Context, host string) ([]netip.Addr, error)

// Checker validates endpoints against allowed and denied networks.
type Checker struct {
	Allowed []netip.Prefix
	Denied  []netip.Prefix
	Lookup  LookupFunc
}

// New builds a Checker from CIDR strings, resolving with the system resolver.
func New(allowed, denied []string) (*Checker, error) {
	c := &Checker{Lookup: systemLookup}

	for _, cidr := range allowed {
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, fmt.Errorf("invalid allowed CIDR %q: %w", cidr, err)
		}

		c.Allowed = append(c.Allowed, p.Masked())
	}

	for _, cidr := range denied {
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			return nil, fmt.Errorf("invalid denied CIDR %q: %w", cidr, err)
		}

		c.Denied = append(c.Denied, p.Masked())
	}

	return c, nil
}

func systemLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// CheckEndpoint validates an HTTPS endpoint: every address it resolves to must be acceptable.
func (c *Checker) CheckEndpoint(ctx context.Context, endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("invalid endpoint: %w", err)
	}

	if u.Scheme != "https" {
		return fmt.Errorf("endpoint must use https")
	}

	if u.User != nil {
		return fmt.Errorf("endpoint must not embed credentials")
	}

	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("endpoint has no host")
	}

	var addrs []netip.Addr

	if a, perr := netip.ParseAddr(strings.Trim(host, "[]")); perr == nil {
		addrs = []netip.Addr{a}
	} else {
		if addrs, err = c.Lookup(ctx, host); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrUnresolved, host, err)
		}

		if len(addrs) == 0 {
			return fmt.Errorf("%w: %s has no address", ErrUnresolved, host)
		}
	}

	for _, a := range addrs {
		if err := c.CheckAddr(a); err != nil {
			return fmt.Errorf("%s resolves to %s: %w", host, a, err)
		}
	}

	return nil
}

// CheckAddr validates a single address.
func (c *Checker) CheckAddr(a netip.Addr) error {
	a = a.Unmap()

	for _, p := range c.Denied {
		if p.Contains(a) {
			return fmt.Errorf("address is in denied network %s", p)
		}
	}

	for _, p := range c.Allowed {
		if p.Contains(a) {
			return nil
		}
	}

	switch {
	case a.IsLoopback(), a.IsPrivate(), a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast(),
		a.IsInterfaceLocalMulticast(), a.IsMulticast(), a.IsUnspecified():
		return fmt.Errorf("address is not public")
	case a == netip.MustParseAddr("255.255.255.255"):
		return fmt.Errorf("address is not public")
	}

	for _, p := range specialPurpose {
		if p.Contains(a) {
			return fmt.Errorf("address is in special-purpose network %s", p)
		}
	}

	return nil
}
