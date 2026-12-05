package filesystem

import (
	"context"
	"maps"
	"os"
	"slices"

	"github.com/gomnium/gomnium/locale"
)

// LiveRevisionBase reserves an ordered version range above bundled catalogs.
// JSON catalog versions must also fit exactly in a JavaScript number.
const LiveRevisionBase uint64 = 1 << 40

// Catalog coordinates an editable catalog and its public filesystem snapshots.
// Source returns installed public copy and optional initial translations.
type Catalog struct {
	Editor    locale.Editor
	Source    func() (locale.State, error)
	Directory string
}

// Initialize reconciles registered public definitions with source text, then
// republishes committed edits. Repeated sync preserves intentional clears.
func (c Catalog) Initialize(ctx context.Context, descriptors []locale.Descriptor) error {
	if c.Source == nil || c.Editor.Store == nil || c.Directory == "" {
		return locale.ErrInvalid
	}
	state, err := c.Source()
	if err != nil {
		return err
	}
	if state.Version >= LiveRevisionBase {
		return locale.ErrLimit
	}
	if len(state.Languages) == 0 {
		return locale.ErrInvalid
	}
	state = state.Clone()
	if state.Messages == nil {
		state.Messages = make(map[string]locale.Message)
	}
	for _, d := range descriptors {
		if !d.Public || d.Source.Other == "" {
			continue
		}
		old, exists := state.Messages[d.Key]
		if exists {
			if !old.Public {
				return locale.ErrConflict
			}
			d.Source, d.SourceLanguage = old.Source, old.SourceLanguage
		}
		msg := locale.Message{Descriptor: d, Revision: d.Revision()}
		state.Messages[d.Key] = msg
		for tag := range state.Languages {
			pair := locale.Pair{Key: d.Key, Language: tag}
			if tr, ok := state.Translations[pair]; ok && exists && tr.Revision == old.Revision && tr.PublishedRevision == old.Revision {
				tr.Revision, tr.PublishedRevision = msg.Revision, msg.Revision
				state.Translations[pair] = tr
			}
		}
	}
	if err = state.Validate(); err != nil {
		return err
	}
	if err = c.Editor.Sync(ctx, state); err != nil {
		return err
	}
	return c.Publish(ctx)
}

// Publish reloads committed state. A failed write can be retried without
// repeating the database update.
func (c Catalog) Publish(ctx context.Context) error {
	if c.Editor.Store == nil || c.Directory == "" {
		return locale.ErrInvalid
	}
	state, err := c.Editor.Store.Load(ctx)
	if err != nil {
		return err
	}
	if state.Version > (1<<53-1)-LiveRevisionBase {
		return locale.ErrLimit
	}
	state.Version += LiveRevisionBase
	return PublishDirectory(ctx, c.Directory, state)
}

// PublishDirectory creates an explicitly selected, trusted output directory and
// publishes a validated snapshot. Only public messages are exported.
func PublishDirectory(ctx context.Context, directory string, state locale.State) error {
	if directory == "" {
		return locale.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	snap, err := locale.NewSnapshot(state)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(directory, 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	pub, err := New(root)
	if err != nil {
		return err
	}
	_, err = pub.Publish(ctx, snap)
	return err
}

// Languages lists the tags in a bounded, validated publication manifest.
// A missing directory or manifest returns an error matching os.ErrNotExist.
func Languages(directory string) ([]string, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	p := Publisher{root: root}
	m, _, err := p.manifest()
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, os.ErrNotExist
	}
	return slices.Sorted(maps.Keys(m.Catalogs)), nil
}
