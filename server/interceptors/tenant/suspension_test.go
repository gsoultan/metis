package tenant

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/gsoultan/metis/server/domains/entities"
)

// A suspended organization is closed to everybody in it. An account in two
// keeps working in the other, a worker may still finish what it holds, and
// the event stream finds no tenant there.
func TestASuspendedOrganizationIsClosed(t *testing.T) {
	held, running := uuid.New(), uuid.New()
	user := entities.User{
		Organizations:          []*entities.Organization{{ID: held}, {ID: running}},
		SuspendedOrganizations: []uuid.UUID{held},
	}
	only := entities.User{
		Organizations:          []*entities.Organization{{ID: held}},
		SuspendedOrganizations: []uuid.UUID{held},
	}

	tests := []struct {
		name       string
		principal  entities.User
		requested  string
		worker     bool
		wantErr    error
		wantActive uuid.UUID
	}{
		{name: "naming it is refused", principal: user, requested: held.String(), wantErr: ErrOrganizationSuspended},
		{name: "naming none chooses the other", principal: user, wantActive: running},
		{name: "naming the other works", principal: user, requested: running.String(), wantActive: running},
		{name: "an account only there is refused", principal: only, wantErr: ErrOrganizationSuspended},
		{name: "a worker finishing what it holds is let through", principal: only, worker: true, wantActive: held},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got reached
			handler := NewEndpointTenantResolver().Intercept(endpointRecording(&got))
			ctx := withPrincipal(t, tc.principal)
			ctx = WithRequestedOrganization(ctx, tc.requested)
			if tc.worker {
				ctx = AllowWhileSuspended(ctx)
			}
			_, err := handler(ctx, nil)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if got.called {
					t.Error("the endpoint ran in a suspended organization")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.tenant.TenantID != tc.wantActive.String() {
				t.Errorf("tenant = %q, want %q", got.tenant.TenantID, tc.wantActive)
			}

			stream, ok := ResolveFromContext(WithRequestedOrganization(withPrincipal(t, tc.principal), tc.requested))
			if tc.worker {
				if ok {
					t.Error("the event stream found a suspended organization")
				}
				return
			}
			if !ok || stream.TenantID != tc.wantActive.String() {
				t.Errorf("the event stream resolved %+v (ok %v), want %s", stream, ok, tc.wantActive)
			}
		})
	}
}

// The mark is a context value nobody outside the chain can set from a request.
func TestOnlyTheChainAllowsASuspendedOrganization(t *testing.T) {
	if allowedWhileSuspended(context.Background()) {
		t.Fatal("a bare context is allowed into a suspended organization")
	}
	if !allowedWhileSuspended(AllowWhileSuspended(context.Background())) {
		t.Fatal("the worker chain's mark is not seen")
	}
}
