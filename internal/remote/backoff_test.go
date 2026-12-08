package remote

import (
	"testing"
	"time"
)

// The waits from RetryFirst double while below RetryMax: 5, 10, 20, 40, 80 s, then 160 s from then on.
func TestBackoffGrowsTo160Seconds(t *testing.T) {
	b := NewBackoff(RetryFirst)
	want := []time.Duration{5, 10, 20, 40, 80, 160, 160, 160}
	for i, w := range want {
		if got := b.Wait(); got != w*time.Second {
			t.Fatalf("wait %d: %v, want %v", i+1, got, w*time.Second)
		}
		b.Grow()
	}
}

// A wait that reaches RetryMax exactly stops there: it doubles only while it is below.
func TestBackoffStopsAtRetryMax(t *testing.T) {
	b := NewBackoff(30 * time.Second)
	want := []time.Duration{30 * time.Second, time.Minute, RetryMax, RetryMax}
	for i, w := range want {
		if got := b.Wait(); got != w {
			t.Fatalf("wait %d: %v, want %v", i+1, got, w)
		}
		b.Grow()
	}
	at := NewBackoff(RetryMax)
	at.Grow()
	if at.Wait() != RetryMax {
		t.Errorf("after growing from RetryMax: %v", at.Wait())
	}
}

// Reset starts over at the first wait, whatever the wait has grown to.
func TestBackoffReset(t *testing.T) {
	b := NewBackoff(20 * time.Second)
	for range 4 {
		b.Grow()
	}
	if b.Wait() != 160*time.Second {
		t.Fatalf("grown to %v", b.Wait())
	}
	b.Reset()
	if b.Wait() != 20*time.Second {
		t.Errorf("after Reset: %v, want 20s", b.Wait())
	}
	b.Grow()
	if b.Wait() != 40*time.Second {
		t.Errorf("growing after Reset: %v, want 40s", b.Wait())
	}
}
