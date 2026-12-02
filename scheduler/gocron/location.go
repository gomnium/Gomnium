package gocron

import (
	"fmt"
	"time"

	"github.com/gomnium/gomnium/registry"
)

func canonicalLocation(supplied *time.Location) (*time.Location, error) {
	if supplied == nil {
		return time.UTC, nil
	}
	name := supplied.String()
	if supplied == time.Local || name == "Local" || name == "" {
		return nil, fmt.Errorf("%w: location must be UTC or an IANA timezone", registry.ErrInvalidOptions)
	}
	canonical, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w: unknown location", registry.ErrInvalidOptions)
	}
	// Validate observable behavior, without comparing Go's private representation.
	// A fixed zone masquerading as Europe/Vienna has no real transition bounds,
	// even when its offset happens to match today's CET/CEST offset.
	now := time.Now()
	actual, want := now.In(supplied), now.In(canonical)
	actualName, actualOffset := actual.Zone()
	wantName, wantOffset := want.Zone()
	actualStart, actualEnd := actual.ZoneBounds()
	wantStart, wantEnd := want.ZoneBounds()
	if actualName != wantName || actualOffset != wantOffset || !actualStart.Equal(wantStart) || !actualEnd.Equal(wantEnd) {
		return nil, fmt.Errorf("%w: location must match its named IANA timezone", registry.ErrInvalidOptions)
	}
	// The name selects canonical rules, including future transitions. Equivalent
	// UTC locations are harmless; no reliance on private cache/table layout.
	return canonical, nil
}
