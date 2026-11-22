package events

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPublishDeliversToEverySubscriber(t *testing.T) {
	h := NewHub[int](4)
	a := h.Subscribe()
	b := h.Subscribe()

	h.Publish(1)
	h.Publish(2)

	require.Equal(t, 1, <-a.C())
	require.Equal(t, 2, <-a.C())
	require.Equal(t, 1, <-b.C())
	require.Equal(t, 2, <-b.C())
}

func TestSlowSubscriberIsDroppedOnOverflow(t *testing.T) {
	h := NewHub[int](2)
	slow := h.Subscribe()
	fast := h.Subscribe()

	h.Publish(1)
	h.Publish(2)
	require.Equal(t, 1, <-fast.C())
	require.Equal(t, 2, <-fast.C())
	h.Publish(3)

	require.True(t, slow.Overflowed())
	require.False(t, fast.Overflowed())
	require.Equal(t, 1, <-slow.C())
	require.Equal(t, 2, <-slow.C())
	_, open := <-slow.C()
	require.False(t, open)
	require.Equal(t, 3, <-fast.C())
}

func TestCloseSubscriptionStopsDeliveryAndIsIdempotent(t *testing.T) {
	h := NewHub[int](1)
	s := h.Subscribe()
	s.Close()
	s.Close()

	h.Publish(1)

	_, open := <-s.C()
	require.False(t, open)
	require.False(t, s.Overflowed())
}

func TestCloseHubClosesSubscriptions(t *testing.T) {
	h := NewHub[int](1)
	s := h.Subscribe()
	h.Close()
	h.Close()

	_, open := <-s.C()
	require.False(t, open)

	late := h.Subscribe()
	_, open = <-late.C()
	require.False(t, open)
	h.Publish(1)
	s.Close()
}

func TestConcurrentUse(t *testing.T) {
	h := NewHub[int](8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			s := h.Subscribe()
			defer s.Close()
			for range 16 {
				select {
				case <-s.C():
				default:
				}
			}
		})
		wg.Go(func() {
			for i := range 64 {
				h.Publish(i)
			}
		})
	}
	wg.Wait()
	h.Close()
}
