package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/livck/terraform-provider-livck/internal/client"
)

func mustSet(t *testing.T, codes ...string) types.Set {
	t.Helper()
	v, d := types.SetValueFrom(context.Background(), types.StringType, codes)
	if d.HasError() {
		t.Fatalf("building set: %v", d)
	}
	return v
}

func mustList(t *testing.T, codes ...string) types.List {
	t.Helper()
	if codes == nil {
		codes = []string{}
	}
	v, d := types.ListValueFrom(context.Background(), types.StringType, codes)
	if d.HasError() {
		t.Fatalf("building list: %v", d)
	}
	return v
}

func TestSettingsInputLocations(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name         string
		assigned     types.Set
		reserves     types.List
		wantAssigned string // raw JSON of the key, "" when the key must be absent
		wantReserves string
	}{
		{"own locations with reserves in rank order", mustSet(t, "ffm", "hel"), mustList(t, "waw", "vie"), `["ffm","hel"]`, `["waw","vie"]`},
		{"declared empty reserves are sent as []", mustSet(t, "ffm", "hel"), mustList(t), `["ffm","hel"]`, `[]`},
		{"omitted reserves are sent as null, which is none", mustSet(t, "ffm", "hel"), types.ListNull(types.StringType), `["ffm","hel"]`, `null`},
		{"omitted locations are sent as null, so the organization's apply again", types.SetNull(types.StringType), types.ListNull(types.StringType), `null`, `null`},
		{"unknown values leave the keys out", types.SetUnknown(types.StringType), types.ListUnknown(types.StringType), "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := settingsPlan(types.MapNull(types.StringType))
			plan.AssignedProbes = c.assigned
			plan.ReserveProbes = c.reserves

			in, d := settingsInputFromModel(ctx, plan)
			if d.HasError() {
				t.Fatalf("unexpected diags: %v", d)
			}
			body := settingsWire(t, in)

			for key, want := range map[string]string{"assigned_probes": c.wantAssigned, "reserve_probes": c.wantReserves} {
				got, sent := body[key]
				if want == "" {
					if sent {
						t.Fatalf("%s must be absent, got %s", key, got)
					}
					continue
				}
				if !sent || string(got) != want {
					t.Fatalf("%s: want %s, got %s (sent: %v)", key, want, got, sent)
				}
			}
		})
	}
}

func TestServiceModelFromAPIReserves(t *testing.T) {
	ctx := context.Background()

	remote := func(assigned, reserves []string) *client.Service {
		return &client.Service{
			ID: "svc_1", Name: "Website", CheckType: "http", Status: "up",
			Settings: &client.ServiceSettings{IntervalSeconds: 60, TimeoutSeconds: 10, Retries: 2, AssignedProbes: assigned, ReserveProbes: reserves},
		}
	}
	prior := func(reserves types.List) *serviceModel {
		p := settingsPlan(types.MapNull(types.StringType))
		p.ReserveProbes = reserves
		return &serviceModel{Tags: types.SetNull(types.StringType), Settings: p}
	}
	read := func(t *testing.T, r *client.Service, p *serviceModel) *serviceModel {
		t.Helper()
		m, d := serviceModelFromAPI(ctx, r, p)
		if d.HasError() {
			t.Fatalf("unexpected diags: %v", d)
		}
		return m
	}

	t.Run("reserves read back in rank order", func(t *testing.T) {
		want := mustList(t, "waw", "vie")
		m := read(t, remote([]string{"ffm", "hel"}, []string{"waw", "vie"}), prior(want))
		if !m.Settings.ReserveProbes.Equal(want) {
			t.Fatalf("expected %s, got %s", want, m.Settings.ReserveProbes)
		}
	})

	t.Run("own locations without reserves read back null when omitted", func(t *testing.T) {
		m := read(t, remote([]string{"ffm", "hel"}, []string{}), prior(types.ListNull(types.StringType)))
		if !m.Settings.ReserveProbes.IsNull() {
			t.Fatalf("expected null, got %s", m.Settings.ReserveProbes)
		}
	})

	t.Run("a declared empty list survives the empty and the null echo", func(t *testing.T) {
		for _, echo := range [][]string{{}, nil} {
			m := read(t, remote([]string{"ffm", "hel"}, echo), prior(mustList(t)))
			if m.Settings.ReserveProbes.IsNull() || len(m.Settings.ReserveProbes.Elements()) != 0 {
				t.Fatalf("expected the empty list to be kept for echo %v, got %s", echo, m.Settings.ReserveProbes)
			}
		}
	})

	t.Run("reserves set in the console surface as drift", func(t *testing.T) {
		m := read(t, remote([]string{"ffm", "hel"}, []string{"vie"}), prior(types.ListNull(types.StringType)))
		if !m.Settings.ReserveProbes.Equal(mustList(t, "vie")) {
			t.Fatalf("expected the console reserves, got %s", m.Settings.ReserveProbes)
		}
	})

	t.Run("an empty assignment inherits without changing its declared shape", func(t *testing.T) {
		p := prior(types.ListNull(types.StringType))
		p.Settings.AssignedProbes = mustSet(t, []string{}...)
		for _, echo := range [][]string{nil, {}} {
			m := read(t, remote(echo, nil), p)
			if m.Settings.AssignedProbes.IsNull() || len(m.Settings.AssignedProbes.Elements()) != 0 {
				t.Fatalf("explicit empty assignment changed to %s", m.Settings.AssignedProbes)
			}
		}
	})

	t.Run("an inheriting service reads back null locations", func(t *testing.T) {
		m := read(t, remote(nil, nil), prior(types.ListNull(types.StringType)))
		if !m.Settings.AssignedProbes.IsNull() || !m.Settings.ReserveProbes.IsNull() {
			t.Fatalf("expected null lists, got %s and %s", m.Settings.AssignedProbes, m.Settings.ReserveProbes)
		}
	})
}
