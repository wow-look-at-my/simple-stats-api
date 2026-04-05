package metrics

import (
	"testing"
	"time"
)

func newTestRegistry() *Registry {
	return &Registry{}
}

func TestRegistryRegisterVariable(t *testing.T) {
	r := newTestRegistry()
	m := NewVariableMetric("test/var", ValueTypePercent, nil)
	r.RegisterVariable(m)

	vars := r.Variables()
	if len(vars) != 1 {
		t.Fatalf("expected 1 variable, got %d", len(vars))
	}
	if vars[0].Path() != "test/var" {
		t.Errorf("expected path test/var, got %s", vars[0].Path())
	}
}

func TestRegistryRegisterConstant(t *testing.T) {
	r := newTestRegistry()
	m := NewConstantMetric("test/const", 42, ValueTypeCount, nil)
	r.RegisterConstant(m)

	consts := r.Constants()
	if len(consts) != 1 {
		t.Fatalf("expected 1 constant, got %d", len(consts))
	}
	if consts[0].Value() != 42 {
		t.Errorf("expected value 42, got %f", consts[0].Value())
	}
}

func TestRegistryAllMetrics(t *testing.T) {
	r := newTestRegistry()
	r.RegisterVariable(NewVariableMetric("a/b", ValueTypePercent, nil))
	r.RegisterConstant(NewConstantMetric("c/d", 1, ValueTypeCount, nil))

	all := r.AllMetrics()
	if len(all) != 2 {
		t.Fatalf("expected 2 metrics, got %d", len(all))
	}
}

func TestRegistryLastSampleTime(t *testing.T) {
	r := newTestRegistry()
	if r.LastSampleTime() != nil {
		t.Error("expected nil LastSampleTime initially")
	}

	now := time.Now()
	r.SetLastSampleTime(now)
	got := r.LastSampleTime()
	if got == nil {
		t.Fatal("expected non-nil LastSampleTime")
	}
	if !got.Equal(now) {
		t.Errorf("expected %v, got %v", now, *got)
	}
}
