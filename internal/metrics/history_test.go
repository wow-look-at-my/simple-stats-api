package metrics

import (
	"math"
	"testing"
)

func TestNewValueHistory(t *testing.T) {
	h := NewValueHistory()
	if h.count != 0 {
		t.Errorf("expected count 0, got %d", h.count)
	}
	if h.Avg() != nil {
		t.Error("expected nil avg for empty history")
	}
	if h.Stddev() != nil {
		t.Error("expected nil stddev for empty history")
	}
	if h.ObservedMin() != nil {
		t.Error("expected nil observed min")
	}
	if h.ObservedMax() != nil {
		t.Error("expected nil observed max")
	}
	hist := h.History()
	if len(hist) != 0 {
		t.Errorf("expected empty history, got %d", len(hist))
	}
}

func TestSampleAndHistory(t *testing.T) {
	h := NewValueHistory()
	h.Sample(10)
	// Single sample: History() returns all except newest → empty
	if got := h.History(); len(got) != 0 {
		t.Errorf("expected empty history with 1 sample, got %d", len(got))
	}

	h.Sample(20)
	hist := h.History()
	if len(hist) != 1 {
		t.Fatalf("expected 1 history entry, got %d", len(hist))
	}
	if hist[0] != 10 {
		t.Errorf("expected history[0]=10, got %f", hist[0])
	}

	h.Sample(30)
	hist = h.History()
	if len(hist) != 2 {
		t.Fatalf("expected 2 history entries, got %d", len(hist))
	}
	// Newest first: buffer is [30, 20, 10], History returns [20, 10]
	if hist[0] != 20 || hist[1] != 10 {
		t.Errorf("unexpected history: %v", hist)
	}
}

func TestCircularBufferOverflow(t *testing.T) {
	h := NewValueHistory()
	for i := 0; i < HistorySize+10; i++ {
		h.Sample(float64(i))
	}
	if h.count != HistorySize {
		t.Errorf("expected count %d, got %d", HistorySize, h.count)
	}
	hist := h.History()
	if len(hist) != HistorySize-1 {
		t.Errorf("expected %d history entries, got %d", HistorySize-1, len(hist))
	}
}

func TestObservedMinMax(t *testing.T) {
	h := NewValueHistory()
	h.Sample(50)
	h.Sample(10)
	h.Sample(90)

	if *h.ObservedMin() != 10 {
		t.Errorf("expected min 10, got %f", *h.ObservedMin())
	}
	if *h.ObservedMax() != 90 {
		t.Errorf("expected max 90, got %f", *h.ObservedMax())
	}
}

func TestAvgAndStddev(t *testing.T) {
	h := NewValueHistory()
	h.Sample(10)
	h.Sample(20)
	h.Sample(30)

	avg := *h.Avg()
	if avg != 20 {
		t.Errorf("expected avg 20, got %f", avg)
	}

	// Population stddev of [30, 20, 10]
	// variance = ((30-20)^2 + (20-20)^2 + (10-20)^2) / 3 = 200/3
	expected := math.Sqrt(200.0 / 3.0)
	stddev := *h.Stddev()
	if math.Abs(stddev-expected) > 0.0001 {
		t.Errorf("expected stddev %f, got %f", expected, stddev)
	}
}

func TestLazyCacheInvalidation(t *testing.T) {
	h := NewValueHistory()
	h.Sample(10)
	h.Sample(20)

	avg1 := *h.Avg()

	h.Sample(30)
	avg2 := *h.Avg()

	if avg1 == avg2 {
		t.Error("avg should change after new sample")
	}
}
