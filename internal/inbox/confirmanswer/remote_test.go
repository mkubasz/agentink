package confirmanswer_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkubasz/agentink/internal/inbox/confirmanswer"
	"github.com/mkubasz/agentink/internal/inbox/domain"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/bus"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const tabletName = "tablet"

type oneDevice struct{}

func (oneDevice) AuthenticateBearer(string) (api.Device, bool) {
	return api.Device{Name: tabletName}, true
}
func (oneDevice) OnRevoked(func(string)) func() { return func() {} }

// TestConfirmAnswer_RecordsTheRemoteDevice: the log says which device answered, whatever the
// request claims, and nothing for the panel on the hub's own machine.
func TestConfirmAnswer_RecordsTheRemoteDevice(t *testing.T) {
	t.Parallel()

	const (
		one   = "/v1/questions/" + batchQ1 + "/confirm"
		batch = "/v1/questions/confirm-batch"
	)

	for name, tc := range map[string]struct {
		path, body string
		remote     bool
		wantType   string
		wantDevice string
	}{
		"one answer":       {one, `{"question_rev":1,"words":"A"}`, true, domain.EventConfirmed, tabletName},
		"a batch":          {batch, `{"answers":[{"question_id":"` + batchQ1 + `","question_rev":1,"words":"A"}]}`, true, domain.EventConfirmed, tabletName},
		"a stale revision": {one, `{"question_rev":2,"words":"A"}`, true, domain.EventRejected, tabletName},
		"a stale batch":    {batch, `{"answers":[{"question_id":"` + batchQ1 + `","question_rev":2,"words":"A"}]}`, true, domain.EventRejected, tabletName},
		"the local panel":  {one, `{"question_rev":1,"words":"A"}`, false, domain.EventConfirmed, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store, err := eventlog.OpenStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() { _ = store.Close() })

			b := bus.New(store, slog.New(slog.DiscardHandler))
			qs := domain.NewQuestions()
			devices := map[string]string{}

			b.Subscribe("capture", func(_ context.Context, e eventlog.Envelope) error {
				var answer struct {
					Source struct{ Kind, Device string }
				}

				if err := json.Unmarshal(e.Data, &answer); err != nil {
					return err
				}

				devices[e.Type] = answer.Source.Device

				return nil
			})
			seedQuestion(t, qs, "proj-a", batchQ1, 1, false, "r1")

			h := confirmanswer.New(b, qs, nil)
			mux := http.NewServeMux()
			mux.Handle("POST /v1/questions/{id}/confirm", h)
			mux.HandleFunc("POST "+batch, h.HandleBatch)

			var served http.Handler = mux

			if tc.remote {
				bearer := httpapi.NewBearer(oneDevice{})
				t.Cleanup(bearer.Close)

				served = bearer.Wrap(mux)
			}

			rec := httptest.NewRecorder()
			served.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, tc.path, strings.NewReader(tc.body)))

			if got, ok := devices[tc.wantType]; !ok || got != tc.wantDevice {
				t.Errorf("%d %s; device in %s = %q (recorded: %t), want %q", rec.Code, rec.Body, tc.wantType, got, ok, tc.wantDevice)
			}
		})
	}
}
