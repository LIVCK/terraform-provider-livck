package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/livck/terraform-provider-livck/internal/client"
)

var (
	_ datasource.DataSource              = (*securityPolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*securityPolicyDataSource)(nil)
)

type securityPolicyDataSource struct {
	client *client.Client
}

type securityPolicyModel struct {
	MfaLevel            types.String `tfsdk:"mfa_level"`
	MfaEnforcedFrom     types.String `tfsdk:"mfa_enforced_from"`
	IdleTimeoutMinutes  types.Int64  `tfsdk:"idle_timeout_minutes"`
	MembersNoncompliant types.Int64  `tfsdk:"members_noncompliant"`
}

func NewSecurityPolicyDataSource() datasource.DataSource { return &securityPolicyDataSource{} }

func (d *securityPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_policy"
}

func (d *securityPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The security policy of the token's organization: the sign-in strength it requires, " +
			"the idle sign-out and how many active members do not meet the level yet. Read only, for compliance " +
			"checks in CI. The policy itself is changed in the console. The token needs the " +
			"`organization.members.view` ability.",
		Attributes: map[string]schema.Attribute{
			"mfa_level": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Required sign-in strength: `none`, `mfa` (a second factor) or `phishing_resistant` (passkey).",
			},
			"mfa_enforced_from": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the level applies from (ISO 8601). Null when it applied at once or nothing is required.",
			},
			"idle_timeout_minutes": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Minutes without activity before a session is signed out. Null when off.",
			},
			"members_noncompliant": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Active members, the owner included, whose account cannot meet the level today.",
			},
		},
	}
}

func (d *securityPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *securityPolicyDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	policy, err := d.client.GetSecurityPolicy(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the security policy failed", err)
		return
	}

	state := securityPolicyModel{
		MfaLevel:            types.StringValue(policy.MfaLevel),
		MfaEnforcedFrom:     types.StringPointerValue(policy.MfaEnforcedFrom),
		IdleTimeoutMinutes:  types.Int64PointerValue(policy.IdleTimeoutMinutes),
		MembersNoncompliant: types.Int64Value(policy.MembersNoncompliant),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
