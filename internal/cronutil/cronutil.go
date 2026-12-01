// Copyright 2026 Project Capsule Authors
// SPDX-License-Identifier: Apache-2.0

// Package cronutil validates schedules with the same parser Velero uses.
package cronutil

import (
	"fmt"
	"time"

	cron "github.com/netresearch/go-cron"
)

// maxIterations bounds the number of runs inspected to compute the minimum interval.
const maxIterations = 4096

// Parse parses a schedule as Velero does.
func Parse(spec string) (sched cron.Schedule, err error) {
	if spec == "" {
		return nil, fmt.Errorf("schedule must be a non-empty cron expression")
	}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("invalid schedule: %v", r)
		}
	}()

	sched, err = cron.ParseStandard(spec)
	if err != nil {
		return nil, fmt.Errorf("invalid schedule: %w", err)
	}

	return sched, nil
}

// MinInterval returns the shortest interval between two consecutive runs of the schedule,
// inspected over a full year starting at the given reference time.
func MinInterval(spec string, from time.Time) (time.Duration, error) {
	sched, err := Parse(spec)
	if err != nil {
		return 0, err
	}

	horizon := from.AddDate(1, 0, 1)
	prev := sched.Next(from)

	if prev.IsZero() {
		return 0, fmt.Errorf("schedule %q never runs", spec)
	}

	var minimum time.Duration

	for range maxIterations {
		next := sched.Next(prev)
		if next.IsZero() || next.After(horizon) {
			break
		}

		if gap := next.Sub(prev); minimum == 0 || gap < minimum {
			minimum = gap
		}

		prev = next
	}

	if minimum == 0 {
		// A single run over the horizon: the schedule is at most yearly.
		minimum = horizon.Sub(from)
	}

	return minimum, nil
}
