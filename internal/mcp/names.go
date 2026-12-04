package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/freemanjava/ha-explorer-mcp/internal/ha"
	"github.com/freemanjava/ha-explorer-mcp/internal/model"
	"github.com/freemanjava/ha-explorer-mcp/internal/policy"
)

// nameRegistryReader is the slice of the registries the name set draws on.
// Options.Inventory satisfies it.
type nameRegistryReader interface {
	Entities(ctx context.Context) ([]model.Entity, time.Time, error)
	Devices(ctx context.Context) ([]model.DeviceRef, time.Time, error)
	Areas(ctx context.Context) ([]model.Area, time.Time, error)
}

// registryNames builds the registry name set for the text scrubber (D-10-7,
// D-10-9). It lives here because the readers are Options fields; policy only
// receives the names. It keeps no state of its own: the set is rebuilt on every
// call, so a rename shows up within the readers' own TTL and no second cache
// exists.
type registryNames struct {
	reader  nameRegistryReader
	profile policy.Profile
}

func newRegistryNames(reader nameRegistryReader, profile policy.Profile) *registryNames {
	return &registryNames{reader: reader, profile: profile}
}

// classifier returns the classifier carrying the current name set. Under allow
// names pass, so nothing is read and it returns nil, which knows no names. Under
// mask and deny a registry that cannot be read fails the call: text with names
// left in, passed off as masked, would break the profile's promise (rules 3, 7).
func (r *registryNames) classifier(ctx context.Context) (*policy.TextClassifier, error) {
	if r.profile.Private == policy.HandlingAllow {
		return nil, nil
	}
	if r.reader == nil {
		return nil, fmt.Errorf("%w: the registry is not wired, so names cannot be masked", ha.ErrUpstreamUnavailable)
	}
	names, err := r.collect(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: reading registry names: %w", ha.ErrUpstreamUnavailable, err)
	}
	return policy.NewTextClassifier(names), nil
}

// collect gathers the user-visible names of person entities, other entities,
// devices and areas. An entity's own name wins; its original name is the
// fallback HA shows when the user set none.
func (r *registryNames) collect(ctx context.Context) ([]string, error) {
	entities, _, err := r.reader.Entities(ctx)
	if err != nil {
		return nil, err
	}
	devices, _, err := r.reader.Devices(ctx)
	if err != nil {
		return nil, err
	}
	areas, _, err := r.reader.Areas(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entities)+len(devices)+len(areas))
	for _, e := range entities {
		names = append(names, firstNonBlank(e.Name, e.OriginalName))
	}
	for _, d := range devices {
		names = append(names, d.Name)
	}
	for _, a := range areas {
		names = append(names, a.Name)
	}
	return names, nil
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
