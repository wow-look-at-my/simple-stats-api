package metrics

import "testing"

func TestVariableMetricBasic(t *testing.T) {
	r := &Range{0, 100}
	m := NewVariableMetric("cpu/percent", ValueTypePercent, r)

	if m.Path() != "cpu/percent" {
		t.Errorf("expected path cpu/percent, got %s", m.Path())
	}
	if m.Type() != MetricTypeVariable {
		t.Errorf("expected type variable, got %s", m.Type())
	}
	if m.ValueType() != ValueTypePercent {
		t.Errorf("expected valueType percent, got %s", m.ValueType())
	}
	if m.RangePossible() == nil {
		t.Fatal("expected non-nil rangePossible")
	}
	if m.Value() != 0 {
		t.Errorf("expected initial value 0, got %f", m.Value())
	}
}

func TestVariableMetricUpdateValue(t *testing.T) {
	m := NewVariableMetric("test/m", ValueTypePercent, nil)
	m.UpdateValue(42.5)

	if m.Value() != 42.5 {
		t.Errorf("expected 42.5, got %f", m.Value())
	}
}

func TestVariableMetricToJSON(t *testing.T) {
	r := &Range{0, 200}
	m := NewVariableMetric("test/m", ValueTypeBytes, r)
	m.UpdateValue(50)
	m.UpdateValue(100)

	j := m.ToJSON()
	if j.Value != 100 {
		t.Errorf("expected value 100, got %f", j.Value)
	}
	if j.ValueType != ValueTypeBytes {
		t.Errorf("expected valueType bytes, got %s", j.ValueType)
	}
	if j.RangePossible == nil {
		t.Fatal("expected non-nil rangePossible")
	}
	if j.Percent == nil {
		t.Fatal("expected non-nil percent")
	}
	// 100/200 * 100 = 50%
	if *j.Percent != 50 {
		t.Errorf("expected percent 50, got %f", *j.Percent)
	}
	// History should have 1 entry (all except newest)
	if len(j.History) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(j.History))
	}
	if j.History[0] != 50 {
		t.Errorf("expected history[0]=50, got %f", j.History[0])
	}
	if j.Avg == nil {
		t.Fatal("expected non-nil avg")
	}
	if j.Stddev == nil {
		t.Fatal("expected non-nil stddev")
	}
}

func TestVariableMetricNoRange(t *testing.T) {
	m := NewVariableMetric("test/m", ValueTypeCount, nil)
	m.UpdateValue(42)
	j := m.ToJSON()

	if j.RangePossible != nil {
		t.Error("expected nil rangePossible")
	}
	if j.Percent != nil {
		t.Error("expected nil percent when no range")
	}
}
