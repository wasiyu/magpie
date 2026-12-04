//go:build jellytool

package gui

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// New onboarding waits for explicit model selection; upgrading an existing
// key must retain both implicit vendor-list mode and saved model choices.
func TestJellytoolKeyPreservesExistingModelChoices(t *testing.T) {
	for _, tc := range []struct {
		name         string
		first, saved bool
		changed      bool
		models       []string
		best         bool
		delisted     []string
		wantNone     bool
	}{
		{"first key", true, false, false, nil, false, nil, true},
		{"legacy key without provider row", false, false, false, nil, false, nil, false},
		{"explicit vendor list on reconnect", true, true, false, nil, false, nil, false},
		{"saved picks on replacement", false, true, false, []string{"vendor/text.v1:exact"}, false, nil, false},
		{"method change clears saved picks", false, true, true, []string{"vendor/text.v1:exact"}, false, nil, true},
		{"method change clears vendor list", false, true, true, nil, false, nil, true},
		{"method change clears best in family and delisted", false, true, true, nil, true, []string{"vendor/gone.v1:exact"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := jellytoolFixture(t)
			if tc.saved {
				p, err := provider.Find("jellytoken")
				if err != nil {
					t.Fatal(err)
				}
				p.Models, p.NoModels = tc.models, false
				p.BestInFamily, p.Delisted = tc.best, tc.delisted
				if len(tc.delisted) > 0 {
					p.DelistedAt = time.Now()
				}
				if err := provider.Save(*p); err != nil {
					t.Fatal(err)
				}
			}
			was := jellytoolManageConnection
			t.Cleanup(func() { jellytoolManageConnection = was })
			jellytoolManageConnection = func(_ context.Context, in map[string]any) (map[string]any, error) {
				if in["action"] != "save" {
					t.Fatalf("unexpected operation: %v", in["action"])
				}
				return map[string]any{"first": tc.first, "methodChanged": tc.changed, "baseURL": "https://fixture.invalid/v1", "api": "openai"}, nil
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/api/jellytool/key", strings.NewReader(`{"key":"fixture-key"}`)))
			if w.Code != 200 {
				t.Fatalf("%d: %s", w.Code, w.Body.String())
			}
			p, err := provider.Find("jellytoken")
			wantModels := tc.models
			if tc.changed {
				wantModels = nil
			}
			if err != nil || p.NoModels != tc.wantNone || !reflect.DeepEqual(p.Models, wantModels) {
				t.Fatalf("model choice changed: models=%v noModels=%v, err=%v", p.Models, p.NoModels, err)
			}
			if tc.changed && (p.BestInFamily || len(p.PickedFrom) > 0 || len(p.Delisted) > 0 || !p.DelistedAt.IsZero()) {
				t.Fatalf("old method's derived picks stayed: best=%v pickedFrom=%v delisted=%v at=%v", p.BestInFamily, p.PickedFrom, p.Delisted, p.DelistedAt)
			}
		})
	}
}
