package locale

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type machineFunc func(context.Context, Batch) ([]MachineResult, error)

func (f machineFunc) Translate(c context.Context, b Batch) ([]MachineResult, error) { return f(c, b) }
func machineOptions(f machineFunc) MachineOptions {
	return MachineOptions{Provider: f, Name: "fake", Source: "en", Target: "de", MaxMessages: 50, MaxBytes: 65536}
}
func TestMachinePartialFailureRetryAndRaces(t *testing.T) {
	s, m, p, _ := setup(t)
	ctx := t.Context()
	a, b, c, private := descriptor("common.a"), descriptor("common.b"), descriptor("common.c"), descriptor("private.key")
	private.External = false
	_, e := s.Sync(ctx, p, metadata(t, a, b, c, private))
	must(t, e)
	calls := 0
	fake := machineFunc(func(ctx context.Context, batch Batch) ([]MachineResult, error) {
		calls++
		if len(batch.Messages) != 3 || batch.Source != "en" || batch.Target != "de" || batch.MaxResponseBytes != 65536 {
			t.Fatal(batch)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded provider call")
		}
		return []MachineResult{{a.Key, Forms{Other: "A {{.Name}}"}}, {b.Key, Forms{Other: "B {{.Wrong}}"}}}, errors.New("raw secret provider failure")
	})
	report, e := s.Machine(ctx, p, machineOptions(fake))
	want(t, e, ErrUnavailable)
	if len(report.Stored) != 1 || len(report.Failed) != 2 || calls != 1 {
		t.Fatal(report)
	}
	tr := m.state.Translations[Pair{a.Key, "de"}]
	if tr.Status != Draft || tr.Machine != "fake" || tr.PublishedRevision != "" {
		t.Fatal(tr)
	}
	report, e = s.Machine(ctx, p, machineOptions(func(ctx context.Context, batch Batch) ([]MachineResult, error) {
		if len(batch.Messages) != 2 {
			t.Fatal("duplicate retry", batch)
		}
		return []MachineResult{{b.Key, Forms{Other: "B {{.Name}}"}}, {c.Key, Forms{Other: "C {{.Name}}"}}}, nil
	}))
	must(t, e)
	if len(report.Stored) != 2 {
		t.Fatal(report)
	}
	report, e = s.Machine(ctx, p, machineOptions(func(context.Context, Batch) ([]MachineResult, error) {
		t.Fatal("unnecessary billed call")
		return nil, nil
	}))
	must(t, e)
	if len(report.Stored) != 0 {
		t.Fatal(report)
	}
	d := descriptor("common.new")
	syncOne(t, s, p, d)
	// Provider I/O can race with sync and human editing. Both must win over an old result.
	report, e = s.Machine(ctx, p, machineOptions(func(_ context.Context, batch Batch) ([]MachineResult, error) {
		d.Source.Other = "Changed {{.Name}}"
		syncOne(t, s, p, d)
		return []MachineResult{{d.Key, Forms{Other: "Old {{.Name}}"}}}, nil
	}))
	must(t, e)
	if len(report.Skipped) != 1 {
		t.Fatal(report)
	}
	report, e = s.Machine(ctx, p, machineOptions(func(_ context.Context, batch Batch) ([]MachineResult, error) {
		must(t, s.Edit(ctx, p, m.state.Version, d.Key, "de", d.Revision(), Forms{Other: "Human {{.Name}}"}))
		return []MachineResult{{d.Key, Forms{Other: "Machine {{.Name}}"}}}, nil
	}))
	must(t, e)
	if len(report.Skipped) != 1 || m.state.Translations[Pair{d.Key, "de"}].Machine != "" {
		t.Fatal(report)
	}
}
func TestMachineBoundsMalformedResultsAndCancellation(t *testing.T) {
	s, m, p, policy := setup(t)
	d := descriptor("common.a")
	syncOne(t, s, p, d)
	ctx := t.Context()
	empty := machineOptions(func(context.Context, Batch) ([]MachineResult, error) { return nil, nil })
	tests := []MachineOptions{empty, empty, empty, empty, empty, empty, empty, empty, empty}
	tests[0].Provider = machineFunc(nil)
	tests[1].Name = ""
	tests[2].MaxMessages = 51
	tests[3].MaxBytes = 65537
	tests[4].Source = "bad!?"
	tests[5].Target = "en"
	tests[6].Target = "und"
	tests[7].Source = "fr"
	tests[8].Target = "fr"
	for i, o := range tests {
		_, e := s.Machine(ctx, p, o)
		if e == nil {
			t.Fatal(i)
		}
	}
	for _, results := range [][]MachineResult{{{d.Key, d.Source}, {d.Key, d.Source}}, {{"unknown", d.Source}}, {{d.Key, Forms{Other: strings.Repeat("a", 65537)}}}} {
		_, e := s.Machine(ctx, p, machineOptions(func(context.Context, Batch) ([]MachineResult, error) { return results, nil }))
		if e == nil {
			t.Fatal("invalid provider results accepted")
		}
	}
	small := empty
	small.MaxBytes = 1
	report, e := s.Machine(ctx, p, small)
	must(t, e)
	if len(report.Stored) != 0 {
		t.Fatal(report)
	}
	s.machineBusy.Store(true)
	_, e = s.Machine(ctx, p, empty)
	want(t, e, ErrLimit)
	s.machineBusy.Store(false)
	cancelCtx, cancel := context.WithCancel(ctx)
	_, e = s.Machine(cancelCtx, p, machineOptions(func(context.Context, Batch) ([]MachineResult, error) {
		cancel()
		return []MachineResult{{d.Key, d.Source}}, nil
	}))
	want(t, e, context.Canceled)
	if len(m.state.Translations) != 0 {
		t.Fatal("cancelled write")
	}
	_, e = s.Machine(ctx, p, machineOptions(func(context.Context, Batch) ([]MachineResult, error) {
		policy.deny = permissions().Machine
		return []MachineResult{{d.Key, d.Source}}, nil
	}))
	want(t, e, ErrDenied)
	policy.deny = ""
	m.err = ErrUnavailable
	_, e = s.Machine(ctx, p, empty)
	want(t, e, ErrUnavailable)
	m.err = nil
	// Cap the number of billed messages in a single call.
	another := descriptor("common.b")
	_, e = s.Sync(ctx, p, metadata(t, d, another))
	must(t, e)
	o := machineOptions(func(_ context.Context, b Batch) ([]MachineResult, error) {
		if len(b.Messages) != 1 {
			t.Fatal(b)
		}
		return nil, nil
	})
	o.MaxMessages = 1
	_, e = s.Machine(ctx, p, o)
	must(t, e)
}
func TestMachineFactoryRegistryAndServiceConfiguration(t *testing.T) {
	var typedNil machineFunc
	must(t, Register("offline", func(bool) (MachineProvider, error) {
		return machineFunc(func(context.Context, Batch) ([]MachineResult, error) { return nil, nil }), nil
	}, nil))
	_, e := NewProvider("OFFLINE", true)
	must(t, e)
	MustRegister("empty", func(bool) (MachineProvider, error) { return typedNil, nil }, nil)
	_, e = NewProvider("empty", true)
	want(t, e, ErrInvalid)
	_, e = NewProvider("absent", true)
	if e == nil {
		t.Fatal("missing provider")
	}
	if len(Providers()) != 2 || Providers()[0] != "empty" {
		t.Fatal(Providers())
	}
	a, e := NewService(Options{})
	want(t, e, ErrInvalid)
	if a != nil {
		t.Fatal(a)
	}
	s, m, _, _ := setup(t)
	duplicate := permissions()
	duplicate.Publish = duplicate.Edit
	_, e = NewService(Options{m, s.authorizer, duplicate})
	want(t, e, ErrInvalid)
	_, e = NewService(Options{(*memory)(nil), s.authorizer, permissions()})
	want(t, e, ErrInvalid)
	if nilValue(3) || !nilValue((chan int)(nil)) || !nilValue((map[string]int)(nil)) {
		t.Fatal("nil handling")
	}
}

func TestMachineRequestOwnershipAndDuplicateResults(t *testing.T) {
	s, m, p, _ := setup(t)
	d := descriptor("common.a")
	syncOne(t, s, p, d)
	report, e := s.Machine(t.Context(), p, machineOptions(func(_ context.Context, batch Batch) ([]MachineResult, error) {
		key := batch.Messages[0].Key
		batch.Messages[0].Key = "provider.changed"
		return []MachineResult{{Key: key, Content: Forms{Other: "Save {{.Name}}"}}}, nil
	}))
	must(t, e)
	if len(report.Stored) != 1 || len(m.state.Translations) != 1 {
		t.Fatal("provider mutated workflow state", report)
	}
	b, c := descriptor("common.b"), descriptor("common.c")
	_, e = s.Sync(t.Context(), p, metadata(t, d, b, c))
	must(t, e)
	_, e = s.Machine(t.Context(), p, machineOptions(func(_ context.Context, batch Batch) ([]MachineResult, error) {
		return []MachineResult{{Key: b.Key, Content: b.Source}, {Key: b.Key, Content: b.Source}}, nil
	}))
	want(t, e, ErrConflict)
}
