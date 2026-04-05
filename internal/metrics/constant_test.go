package metrics

import "testing"

func TestConstantMetricBasic(t *testing.T) {
	m := NewConstantMetric("ram/total", 1024, ValueTypeBytes, nil)

	if m.Path() != "ram/total" {
		t.Errorf("expected path ram/total, got %s", m.Path())
	}
	if m.Type() != MetricTypeConstant {
		t.Errorf("expected type constant, got %s", m.Type())
	}
	if m.Value() != 1024 {
		t.Errorf("expected value 1024, got %f", m.Value())
	}
	if m.ValueType() != ValueTypeBytes {
		t.Errorf("expected valueType bytes, got %s", m.ValueType())
	}
	if m.RangePossible() != nil {
		t.Error("expected nil rangePossible")
	}
}

func TestConstantMetricToJSON(t *testing.T) {
	m := NewConstantMetric("test/c", 50, ValueTypeCount, nil)
	j := m.ToJSON()

	if j.Value != 50 {
		t.Errorf("expected value 50, got %f", j.Value)
	}
	if j.RangePossible != nil {
		t.Error("expected nil rangePossible")
	}
	if j.Percent != nil {
		t.Error("expected nil percent")
	}
	if len(j.History) != 0 {
		t.Errorf("expected empty history, got %d", len(j.History))
	}
	if j.Avg == nil || *j.Avg != 50 {
		t.Error("expected avg=50")
	}
	if j.Stddev == nil || *j.Stddev != 0 {
		t.Error("expected stddev=0")
	}
	if j.RangeObserved[0] != 50 || j.RangeObserved[1] != 50 {
		t.Errorf("expected rangeObserved [50,50], got %v", j.RangeObserved)
	}
}

func TestConstantMetricWithRange(t *testing.T) {
	r := &Range{0, 200}
	m := NewConstantMetric("test/c", 100, ValueTypeBytes, r)
	j := m.ToJSON()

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
}
