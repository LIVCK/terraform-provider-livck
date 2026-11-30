package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/livck/terraform-provider-livck/internal/client"
)

// readSecurityPolicy runs the data source's Read against a fake API answering
// with body and status, and returns the resulting state and diagnostics.
func readSecurityPolicy(t *testing.T, status int, body string) (securityPolicyModel, datasource.ReadResponse) {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/organization/security-policy" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer lvk_test" {
			t.Errorf("unexpected Authorization header %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	ctx := context.Background()
	ds := &securityPolicyDataSource{client: client.New(srv.URL, "lvk_test")}

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)

	resp := datasource.ReadResponse{State: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}
	ds.Read(ctx, datasource.ReadRequest{}, &resp)

	var got securityPolicyModel
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	}
	return got, resp
}

func TestSecurityPolicyDataSourceReadsThePolicy(t *testing.T) {
	got, resp := readSecurityPolicy(t, http.StatusOK, `{"data":{"mfa_level":"mfa","mfa_enforced_from":"2026-12-10T00:00:00+00:00","idle_timeout_minutes":60,"members_noncompliant":2}}`)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}

	if got.MfaLevel.ValueString() != "mfa" {
		t.Errorf("mfa_level = %s, want mfa", got.MfaLevel)
	}
	if got.MfaEnforcedFrom.ValueString() != "2026-12-10T00:00:00+00:00" {
		t.Errorf("mfa_enforced_from = %s", got.MfaEnforcedFrom)
	}
	if got.IdleTimeoutMinutes.ValueInt64() != 60 {
		t.Errorf("idle_timeout_minutes = %s, want 60", got.IdleTimeoutMinutes)
	}
	if got.MembersNoncompliant.ValueInt64() != 2 {
		t.Errorf("members_noncompliant = %s, want 2", got.MembersNoncompliant)
	}
}

// Without a saved policy the API answers none with nulls; nulls must stay null
// in the state, not turn into "" or 0.
func TestSecurityPolicyDataSourceKeepsNullsNull(t *testing.T) {
	got, resp := readSecurityPolicy(t, http.StatusOK, `{"data":{"mfa_level":"none","mfa_enforced_from":null,"idle_timeout_minutes":null,"members_noncompliant":0}}`)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}

	if got.MfaLevel.ValueString() != "none" {
		t.Errorf("mfa_level = %s, want none", got.MfaLevel)
	}
	if !got.MfaEnforcedFrom.IsNull() {
		t.Errorf("mfa_enforced_from = %s, want null", got.MfaEnforcedFrom)
	}
	if !got.IdleTimeoutMinutes.IsNull() {
		t.Errorf("idle_timeout_minutes = %s, want null", got.IdleTimeoutMinutes)
	}
	if got.MembersNoncompliant.IsNull() || got.MembersNoncompliant.ValueInt64() != 0 {
		t.Errorf("members_noncompliant = %s, want 0", got.MembersNoncompliant)
	}
}

func TestSecurityPolicyDataSourceSurfacesAMissingAbility(t *testing.T) {
	_, resp := readSecurityPolicy(t, http.StatusForbidden, `{"message":"This token lacks the required 'organization.members.view' permission."}`)
	if !resp.Diagnostics.HasError() {
		t.Fatal("a 403 must become an error diagnostic")
	}

	detail := resp.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, "organization.members.view") {
		t.Errorf("the error should name the missing ability, got %q", detail)
	}
}

func TestSecurityPolicyDataSourceIsRegistered(t *testing.T) {
	p := New("test")()
	for _, f := range p.DataSources(context.Background()) {
		var meta datasource.MetadataResponse
		f().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "livck"}, &meta)
		if meta.TypeName == "livck_security_policy" {
			return
		}
	}
	t.Fatal("livck_security_policy is not registered in the provider")
}
