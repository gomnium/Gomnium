package locale

import (
	"context"
	"slices"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/registry"
)

// MachineProvider is an injected trusted dependency. Adapters must honor context,
// bound their wire requests/responses BEFORE decoding, and disable hidden retries.
// Source and Target are canonical explicit tags, never inferred from user data.
// Partial successful results may accompany an error; omitted keys are retryable.
type MachineProvider interface {
	Translate(context.Context, Batch) ([]MachineResult, error)
}
type MachineMessage struct {
	Key, Revision string
	Source        Forms
}
type Batch struct {
	Source, Target   string
	Messages         []MachineMessage
	MaxResponseBytes int
}
type MachineResult struct {
	Key     string
	Content Forms
}

var machineFactories = registry.New[MachineProvider]()

func Register[O any](name string, factory func(O) (MachineProvider, error), decode func(map[string]any) (O, error)) error {
	return registry.Register(machineFactories, name, factory, decode)
}
func MustRegister[O any](name string, factory func(O) (MachineProvider, error), decode func(map[string]any) (O, error)) {
	registry.MustRegister(machineFactories, name, factory, decode)
}
func Providers() []string { return machineFactories.Names() }
func NewProvider(name string, options any) (MachineProvider, error) {
	p, e := machineFactories.Create(name, options)
	if e != nil {
		return nil, e
	}
	if nilValue(p) {
		return nil, ErrInvalid
	}
	return p, nil
}

type MachineOptions struct {
	Provider MachineProvider
	// Name is retained for provenance, not provider response text or credentials.
	Name           string
	Source, Target string
	// MaxMessages and MaxBytes bound the entire administrative call (one batch).
	// No automatic retries or additional billed calls are made.
	MaxMessages, MaxBytes int
}
type MachineReport struct{ Stored, Skipped, Failed []string }

// Machine translates only absent entries with External explicitly enabled. A
// single service admits one billed call at a time; multi-replica/global currency
// budgets belong in the injected provider. No record values are accepted here.
func (s *Service) Machine(ctx context.Context, p auth.Principal, o MachineOptions) (MachineReport, error) {
	var report MachineReport
	if e := s.allow(ctx, p, s.permissions.Machine); e != nil {
		return report, e
	}
	if nilValue(o.Provider) || len(o.Name) == 0 || len(o.Name) > 128 || !keyPattern.MatchString(o.Name) || o.MaxMessages < 1 || o.MaxMessages > 50 || o.MaxBytes < 1 || o.MaxBytes > 65536 {
		return report, ErrInvalid
	}
	source, e := CanonicalTag(o.Source)
	if e != nil {
		return report, e
	}
	target, e := CanonicalTag(o.Target)
	if e != nil || source == target {
		return report, ErrInvalid
	}
	if !s.machineBusy.CompareAndSwap(false, true) {
		return report, ErrLimit
	}
	defer s.machineBusy.Store(false)
	state, e := s.store.Load(ctx)
	if e != nil {
		return report, e
	}
	if _, ok := state.Languages[source]; !ok {
		return report, ErrNotFound
	}
	l, ok := state.Languages[target]
	if !ok || !l.Enabled {
		return report, ErrNotFound
	}
	keys := make([]string, 0, len(state.Messages))
	for k := range state.Messages {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	batch := Batch{Source: source, Target: target, MaxResponseBytes: o.MaxBytes}
	size := 0
	planned := map[string]MachineMessage{}
	for _, key := range keys {
		m := state.Messages[key]
		if m.Obsolete || !m.External || m.SourceLanguage != source {
			continue
		}
		if _, exists := state.Translations[Pair{key, target}]; exists {
			continue
		}
		n := len(key) + len(m.Revision)
		for _, v := range formValues(m.Source) {
			n += len(v)
		}
		if size+n > o.MaxBytes {
			continue
		}
		size += n
		item := MachineMessage{key, m.Revision, m.Source}
		batch.Messages = append(batch.Messages, item)
		planned[key] = item
		if len(batch.Messages) == o.MaxMessages {
			break
		}
	}
	if len(batch.Messages) == 0 {
		return report, nil
	}
	// Deadline is bounded even when the caller supplies none.
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request := batch
	request.Messages = slices.Clone(batch.Messages)
	results, providerErr := o.Provider.Translate(callCtx, request)
	if ctx.Err() != nil {
		return report, ctx.Err()
	}
	if len(results) > len(batch.Messages) {
		return report, ErrLimit
	}
	received := map[string]Forms{}
	seen := map[string]bool{}
	bytes := 0
	for _, r := range results {
		item, ok := planned[r.Key]
		if !ok {
			return report, ErrInvalid
		}
		if seen[r.Key] {
			return report, ErrConflict
		}
		seen[r.Key] = true
		bytes += len(r.Key)
		for _, v := range formValues(r.Content) {
			bytes += len(v)
		}
		if bytes > o.MaxBytes {
			return report, ErrLimit
		}
		if ValidateTranslation(item.Source, r.Content) != nil {
			report.Failed = append(report.Failed, r.Key)
			continue
		}
		received[r.Key] = r.Content
	}
	e = s.mutate(ctx, p, s.permissions.Machine, func(current *State) error {
		for _, item := range batch.Messages {
			forms, ok := received[item.Key]
			if !ok {
				if !slices.Contains(report.Failed, item.Key) {
					report.Failed = append(report.Failed, item.Key)
				}
				continue
			}
			m, exists := current.Messages[item.Key]
			_, translated := current.Translations[Pair{item.Key, target}]
			if !exists || m.Obsolete || m.Revision != item.Revision || !m.External || translated || !current.Languages[target].Enabled {
				report.Skipped = append(report.Skipped, item.Key)
				continue
			}
			t := Translation{Key: item.Key, Language: target, Content: forms, Status: Draft, Revision: item.Revision, Machine: o.Name, UpdatedAt: time.Now().UTC().Truncate(time.Microsecond)}
			record(current, p, t, "machine")
			report.Stored = append(report.Stored, item.Key)
		}
		return nil
	})
	if e != nil {
		return MachineReport{}, e
	}
	slices.Sort(report.Failed)
	if providerErr != nil {
		return report, ErrUnavailable
	}
	return report, nil
}
