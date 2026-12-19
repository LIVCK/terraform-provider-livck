package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/livck/terraform-provider-livck/internal/client"
)

// Run the framework's planning step so the test exercises both computed
// attributes and the provider's plan modifiers before inspecting the PUT.
func planOrganizationLocationsUpdate(t *testing.T, state, config organizationLocationsModel) resource.UpdateRequest {
	t.Helper()
	ctx := t.Context()
	var schema resource.SchemaResponse
	NewOrganizationLocationsResource().Schema(ctx, resource.SchemaRequest{}, &schema)

	raw := func(m organizationLocationsModel) tftypes.Value {
		t.Helper()
		p := tfsdk.Plan{Schema: schema.Schema}
		if d := p.Set(ctx, &m); d.HasError() {
			t.Fatal(d)
		}
		return p.Raw
	}
	dynamic := func(v tftypes.Value) *tfprotov6.DynamicValue {
		t.Helper()
		dv, err := tfprotov6.NewDynamicValue(v.Type(), v)
		if err != nil {
			t.Fatal(err)
		}
		return &dv
	}

	// Terraform proposes the prior value for omitted computed attributes.
	proposed := config
	proposed.ID = state.ID
	if config.DefaultReserveProbes.IsNull() {
		proposed.DefaultReserveProbes = state.DefaultReserveProbes
	}
	if config.DefaultProbeRoles.IsNull() {
		proposed.DefaultProbeRoles = state.DefaultProbeRoles
	}

	prior, configured := raw(state), raw(config)
	server := providerserver.NewProtocol6(New("test")())()
	resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "livck_organization_locations",
		PriorState:       dynamic(prior),
		Config:           dynamic(configured),
		ProposedNewState: dynamic(raw(proposed)),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("planning: %s: %s", d.Summary, d.Detail)
		}
	}
	plan, err := resp.PlannedState.Unmarshal(prior.Type())
	if err != nil {
		t.Fatal(err)
	}
	return resource.UpdateRequest{
		Config: tfsdk.Config{Schema: schema.Schema, Raw: configured},
		Plan:   tfsdk.Plan{Schema: schema.Schema, Raw: plan},
		State:  tfsdk.State{Schema: schema.Schema, Raw: prior},
	}
}

func TestOrganizationLocationsUpdate(t *testing.T) {
	state := organizationLocationsModel{
		ID:                   types.StringValue(organizationLocationsID),
		DefaultProbes:        mustSet(t, "ffm", "hel"),
		DefaultReserveProbes: mustList(t, "waw", "vie"),
		DefaultProbeRoles:    mustMap(t, map[string]string{"hel": "reachability"}),
	}

	omitted := organizationLocationsModel{
		DefaultProbes:        state.DefaultProbes,
		DefaultReserveProbes: types.ListNull(types.StringType),
		DefaultProbeRoles:    types.MapNull(types.StringType),
	}

	// An empty expected JSON string means the key must be absent.
	update := func(t *testing.T, config organizationLocationsModel, wantReserves, wantRoles, echo string) (plan, saved organizationLocationsModel) {
		t.Helper()
		ctx := t.Context()
		req := planOrganizationLocationsUpdate(t, state, config)
		if d := req.Plan.Get(ctx, &plan); d.HasError() {
			t.Fatal(d)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Probes   []string        `json:"default_probes"`
				Reserves json.RawMessage `json:"default_reserve_probes"`
				Roles    json.RawMessage `json:"default_probe_roles"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if probes, d := types.SetValueFrom(ctx, types.StringType, body.Probes); d.HasError() || !probes.Equal(config.DefaultProbes) {
				t.Errorf("sent default_probes %v, want %s", body.Probes, config.DefaultProbes)
			}
			if got := string(body.Reserves); got != wantReserves {
				t.Errorf("sent default_reserve_probes %q, want %q", got, wantReserves)
			}
			if got := string(body.Roles); got != wantRoles {
				t.Errorf("sent default_probe_roles %q, want %q", got, wantRoles)
			}
			_, _ = w.Write([]byte(`{"data":` + echo + `}`))
		}))
		defer srv.Close()
		r := organizationLocationsResource{client: client.New(srv.URL, "lvk_test")}
		resp := resource.UpdateResponse{State: req.State}
		r.Update(ctx, req, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		if d := resp.State.Get(ctx, &saved); d.HasError() {
			t.Fatal(d)
		}
		if !plan.DefaultReserveProbes.IsUnknown() && !saved.DefaultReserveProbes.Equal(plan.DefaultReserveProbes) {
			t.Errorf("reserves changed from %s to %s after apply", plan.DefaultReserveProbes, saved.DefaultReserveProbes)
		}
		if !plan.DefaultProbeRoles.IsUnknown() && !saved.DefaultProbeRoles.Equal(plan.DefaultProbeRoles) {
			t.Errorf("roles changed from %s to %s after apply", plan.DefaultProbeRoles, saved.DefaultProbeRoles)
		}
		return plan, saved
	}

	t.Run("promoting a reserve lets the server prune omitted reserves and roles", func(t *testing.T) {
		config := omitted
		config.DefaultProbes = mustSet(t, "ffm", "waw")
		plan, saved := update(t, config, "", "",
			`{"default_probes":["ffm","waw"],"default_reserve_probes":["vie"],"default_probe_roles":null}`)
		if !plan.DefaultReserveProbes.IsUnknown() || !plan.DefaultProbeRoles.IsUnknown() {
			t.Errorf("expected unknown reserves and roles, got %s and %s", plan.DefaultReserveProbes, plan.DefaultProbeRoles)
		}
		if !saved.DefaultReserveProbes.Equal(mustList(t, "vie")) || !saved.DefaultProbeRoles.IsNull() {
			t.Errorf("expected only vie and no roles, got %s and %s", saved.DefaultReserveProbes, saved.DefaultProbeRoles)
		}
	})

	t.Run("clearing reserves keeps omitted roles in the plan only", func(t *testing.T) {
		config := omitted
		config.DefaultReserveProbes = mustList(t)
		plan, _ := update(t, config, `[]`, "",
			`{"default_probes":["ffm","hel"],"default_reserve_probes":[],"default_probe_roles":{"hel":"reachability"}}`)
		if !plan.DefaultReserveProbes.Equal(config.DefaultReserveProbes) || !plan.DefaultProbeRoles.Equal(state.DefaultProbeRoles) {
			t.Errorf("expected empty reserves and prior roles, got %s and %s", plan.DefaultReserveProbes, plan.DefaultProbeRoles)
		}
	})

	t.Run("clearing roles keeps omitted reserves in the plan only", func(t *testing.T) {
		config := omitted
		config.DefaultProbes = mustSet(t, "hel", "ffm") // same set in a different order
		config.DefaultProbeRoles = mustMap(t, map[string]string{})
		plan, _ := update(t, config, "", `{}`,
			`{"default_probes":["ffm","hel"],"default_reserve_probes":["waw","vie"],"default_probe_roles":null}`)
		if !plan.DefaultReserveProbes.Equal(state.DefaultReserveProbes) || !plan.DefaultProbeRoles.Equal(config.DefaultProbeRoles) {
			t.Errorf("expected prior reserves and empty roles, got %s and %s", plan.DefaultReserveProbes, plan.DefaultProbeRoles)
		}
	})

	t.Run("changing locations sends declared reserves in order and declared roles", func(t *testing.T) {
		config := organizationLocationsModel{
			DefaultProbes:        mustSet(t, "ffm", "waw"),
			DefaultReserveProbes: mustList(t, "vie", "hel"),
			DefaultProbeRoles:    mustMap(t, map[string]string{"waw": "reachability"}),
		}
		plan, _ := update(t, config, `["vie","hel"]`, `{"waw":"reachability"}`,
			`{"default_probes":["ffm","waw"],"default_reserve_probes":["vie","hel"],"default_probe_roles":{"waw":"reachability"}}`)
		if !plan.DefaultReserveProbes.Equal(config.DefaultReserveProbes) || !plan.DefaultProbeRoles.Equal(config.DefaultProbeRoles) {
			t.Errorf("expected declared reserves and roles, got %s and %s", plan.DefaultReserveProbes, plan.DefaultProbeRoles)
		}
	})
}
