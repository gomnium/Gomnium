package locale

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
)

// FillResult describes one bounded pass through a language's missing entries.
type FillResult struct {
	Next   string `json:"next"`
	Saved  int    `json:"saved"`
	Failed int    `json:"failed"`
}

// FillMissing uses a key cursor so provider I/O stays outside the store transaction.
// Existing published values (including stale human edits) survive retries and concurrent edits.
func (e Editor) FillMissing(ctx context.Context, provider MachineProvider, actor, tag, after string) (FillResult, error) {
	var result FillResult
	if actor == "" {
		return result, ErrDenied
	}
	if nilValue(provider) {
		return result, ErrUnavailable
	}
	state, err := e.Store.Load(ctx)
	if err != nil {
		return result, err
	}
	if !state.Languages[tag].Enabled {
		return result, ErrInvalid
	}
	batch := Batch{Target: tag, MaxResponseBytes: 65536}
	bytes := 0
	for _, key := range slices.Sorted(maps.Keys(state.Messages)) {
		m := state.Messages[key]
		tr := state.Translations[Pair{key, tag}]
		if key <= after || !m.Public || !m.External || m.Obsolete || m.SourceLanguage == tag || tr.PublishedRevision != "" {
			continue
		}
		size := 0
		for _, v := range formValues(m.Source) {
			size += len(v)
		}
		if len(batch.Messages) > 0 && (len(batch.Messages) >= 12 || batch.Source != m.SourceLanguage || bytes+size > 16384) {
			result.Next = batch.Messages[len(batch.Messages)-1].Key
			break
		}
		batch.Source = m.SourceLanguage
		batch.Messages = append(batch.Messages, MachineMessage{key, m.Revision, m.Source})
		bytes += size
	}
	if len(batch.Messages) == 0 {
		return result, nil
	}
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	replies, err := provider.Translate(call, batch)
	if err != nil && len(replies) == 0 && !errors.Is(err, ErrInvalid) {
		return FillResult{}, ErrUnavailable
	}
	if len(replies) > len(batch.Messages) {
		return FillResult{}, ErrInvalid
	}
	values := map[string]Forms{}
	for _, r := range replies {
		if _, duplicate := values[r.Key]; duplicate {
			return FillResult{}, ErrInvalid
		}
		values[r.Key] = r.Content
	}
	err = e.Store.Update(ctx, func(current *State) error {
		if !current.Languages[tag].Enabled {
			return ErrInvalid
		}
		for _, item := range batch.Messages {
			pair := Pair{item.Key, tag}
			m := current.Messages[item.Key]
			if !m.Public || !m.External || m.Obsolete || m.Revision != item.Revision || current.Translations[pair] != state.Translations[pair] {
				continue
			}
			v, ok := values[item.Key]
			if !ok || ValidateTranslation(item.Source, v) != nil {
				result.Failed++
				continue
			}
			tr := Translation{Key: item.Key, Language: tag, Revision: m.Revision, PublishedRevision: m.Revision, Content: v, Published: v, Status: Published, UpdatedAt: time.Now().UTC().Truncate(time.Microsecond)}
			current.Translations[pair] = tr
			current.Changes = append(current.Changes, Change{Translation: tr, Actor: actor, Action: "machine", At: tr.UpdatedAt})
			result.Saved++
		}
		return nil
	})
	return result, err
}
