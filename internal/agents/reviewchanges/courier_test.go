package reviewchanges

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/mkubasz/agentink/internal/agents/domain/review"
	"github.com/mkubasz/agentink/internal/platform/api"
)

// A hub that stops ends the attempts under way and leaves the waiting reviews to the
// owner, not sent.
func TestCourier_DropsWhatWaitsWhenItStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var (
			c      *courier
			mu     sync.Mutex
			sent   []string
			queued []string
			hold   = make(chan struct{})
		)

		c = newCourier(func(_ context.Context, d delivery) {
			<-hold
			mu.Lock()
			defer mu.Unlock()

			sent = append(sent, d.review)
			c.done(d.review)
		})

		for i := range deliveryWorkers + 2 {
			id := "R" + strconv.Itoa(i)
			queued = append(queued, id)

			if err := c.send(delivery{review: id}); err != nil {
				t.Fatal(err)
			}

			synctest.Wait()
		}

		var stop sync.WaitGroup

		stop.Go(c.close)
		synctest.Wait()

		if err := c.send(delivery{review: "late"}); !errors.Is(err, ErrDeliveryBusy) {
			t.Errorf("a stopping hub takes a review: %v", err)
		}

		close(hold)
		stop.Wait()
		c.close()

		if slices.Sort(sent); !slices.Equal(sent, queued[:deliveryWorkers]) || slices.ContainsFunc(queued, c.has) {
			t.Errorf("sent %q of %q", sent, queued)
		}
	})
}

// The event of a review that was sent meanwhile may still wait for its turn.
func TestAsOfNow_LeavesASentReview(t *testing.T) {
	t.Parallel()

	h := &Handler{courier: &courier{inFlight: map[string]struct{}{"R1": {}}}}

	for was, want := range map[string]string{
		review.ReviewNotSent: review.ReviewSending, review.ReviewSent: review.ReviewSent, "": "",
	} {
		rev := api.MissionReview{ID: "R1", Delivery: was, DeliveryHeldBy: "HOLDER"}
		if h.asOfNow(&rev); rev.Delivery != want || (want == review.ReviewSending) != (rev.DeliveryHeldBy == "") {
			t.Errorf("%q is shown as %q, held by %q, want %q", was, rev.Delivery, rev.DeliveryHeldBy, want)
		}
	}
}
