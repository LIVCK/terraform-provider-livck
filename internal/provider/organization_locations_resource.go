package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/livck/terraform-provider-livck/internal/client"
)

// organizationLocationsID is the fixed id of the one locations object an
// organization has. The API token decides which organization that is.
const organizationLocationsID = "organization"

var (
	_ resource.Resource                = (*organizationLocationsResource)(nil)
	_ resource.ResourceWithConfigure   = (*organizationLocationsResource)(nil)
	_ resource.ResourceWithImportState = (*organizationLocationsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*organizationLocationsResource)(nil)
)

type organizationLocationsResource struct {
	client *client.Client
}

type organizationLocationsModel struct {
	ID                   types.String `tfsdk:"id"`
	DefaultProbes        types.Set    `tfsdk:"default_probes"`
	DefaultReserveProbes types.List   `tfsdk:"default_reserve_probes"`
	DefaultProbeRoles    types.Map    `tfsdk:"default_probe_roles"`
}

func NewOrganizationLocationsResource() resource.Resource { return &organizationLocationsResource{} }

func (r *organizationLocationsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_organization_locations"
}

func (r *organizationLocationsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	codes := []validator.String{stringvalidator.LengthBetween(1, 10)}

	resp.Schema = schema.Schema{
		MarkdownDescription: "The monitoring locations of the organization: the ones every service " +
			"uses unless it chooses its own (`livck_service.settings.assigned_probes`), and the " +
			"reserves that stand in when one of them is suspended. An organization has exactly " +
			"one of these, so declare it once. Destroying the resource leaves the locations as " +
			"they are; it only stops managing them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Always `organization`. Used for `terraform import`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"default_probes": schema.SetAttribute{
				ElementType: types.StringType,
				Required:    true,
				MarkdownDescription: "Location codes (see the `livck_probes` data source). At least two, " +
					"at most as many as your plan has monitoring locations.",
				Validators: []validator.Set{setvalidator.SizeAtLeast(2), setvalidator.ValueStringsAre(codes...)},
			},
			"default_reserve_probes": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "Ranked backup locations, separate from `default_probes`. " +
					"The first available backup replaces a missing location. A free backup on a separate network " +
					"checks continuously for two voting networks, or joins a tie for four or more. " +
					"Backups are free, up to your plan's location limit. Omit this attribute to keep the " +
					"organization's existing backups. Set it to `[]` to remove them.",
				Validators: []validator.List{listvalidator.UniqueValues(), listvalidator.ValueStringsAre(codes...)},
			},
			"default_probe_roles": schema.MapAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				MarkdownDescription: "Role per location, keyed by location code: `full` (counts for " +
					"outage detection and the metrics) or `reachability` (checks and raises " +
					"incidents, left out of the metrics). Locations left out are `full`; at least " +
					"one must stay `full`. Omitted, the roles stay as they are; `{}` makes every " +
					"location `full`.",
				Validators: []validator.Map{
					mapvalidator.ValueStringsAre(stringvalidator.OneOf("full", "reachability")),
				},
			},
		},
	}
}

func (r *organizationLocationsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan keeps omitted reserves and roles stable when the chosen locations
// stay the same. Otherwise the API may prune both, so leave them unknown.
func (r *organizationLocationsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	var config, plan, state organizationLocationsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !plan.DefaultProbes.Equal(state.DefaultProbes) {
		return
	}

	if config.DefaultReserveProbes.IsNull() {
		plan.DefaultReserveProbes = state.DefaultReserveProbes
	}
	if config.DefaultProbeRoles.IsNull() {
		plan.DefaultProbeRoles = state.DefaultProbeRoles
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func (r *organizationLocationsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.write(ctx, req.Config, req.Plan, &resp.Diagnostics, &resp.State)
}

func (r *organizationLocationsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.write(ctx, req.Config, req.Plan, &resp.Diagnostics, &resp.State)
}

func (r *organizationLocationsResource) write(ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, diags *diag.Diagnostics, state *tfsdk.State) {
	var configured, planned organizationLocationsModel
	diags.Append(config.Get(ctx, &configured)...)
	diags.Append(plan.Get(ctx, &planned)...)
	if diags.HasError() {
		return
	}

	in, d := organizationLocationsInputFromModel(ctx, &configured, &planned)
	diags.Append(d...)
	if diags.HasError() {
		return
	}

	saved, err := r.client.UpdateOrganizationLocations(ctx, in)
	if err != nil {
		addAPIError(diags, "Saving the organization's locations failed", err)
		return
	}

	m, d := organizationLocationsModelFromAPI(ctx, saved, &planned)
	diags.Append(d...)
	diags.Append(state.Set(ctx, m)...)
}

func (r *organizationLocationsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state organizationLocationsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	remote, err := r.client.GetOrganizationLocations(ctx)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the organization's locations failed", err)
		return
	}

	m, d := organizationLocationsModelFromAPI(ctx, remote, &state)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// Delete only forgets the resource: an organization always has locations, and
// removing them from Terraform must not stop its monitoring.
func (r *organizationLocationsResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

func (r *organizationLocationsResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), organizationLocationsID)...)
}

// Only configuration tells us which keys to send. The plan can contain
// known values copied from state even when the user omitted them.
func organizationLocationsInputFromModel(ctx context.Context, config, plan *organizationLocationsModel) (client.OrganizationLocationsInput, diag.Diagnostics) {
	var diags diag.Diagnostics

	in := client.OrganizationLocationsInput{DefaultProbes: []string{}}
	diags.Append(plan.DefaultProbes.ElementsAs(ctx, &in.DefaultProbes, false)...)

	if !config.DefaultReserveProbes.IsNull() {
		reserves := []string{}
		diags.Append(plan.DefaultReserveProbes.ElementsAs(ctx, &reserves, false)...)
		in.DefaultReserveProbes = &reserves
	}

	if !config.DefaultProbeRoles.IsNull() {
		roles := map[string]string{}
		diags.Append(plan.DefaultProbeRoles.ElementsAs(ctx, &roles, false)...)
		in.DefaultProbeRoles = &roles
	}

	return in, diags
}

// organizationLocationsModelFromAPI maps the API answer onto the model. `prior`
// keeps a declared empty role map, which the API stores and echoes as null.
func organizationLocationsModelFromAPI(ctx context.Context, remote *client.OrganizationLocations, prior *organizationLocationsModel) (*organizationLocationsModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	m := &organizationLocationsModel{ID: types.StringValue(organizationLocationsID)}

	probes, d := types.SetValueFrom(ctx, types.StringType, nonNil(remote.DefaultProbes))
	diags.Append(d...)
	m.DefaultProbes = probes

	reserves, d := types.ListValueFrom(ctx, types.StringType, nonNil(remote.DefaultReserveProbes))
	diags.Append(d...)
	m.DefaultReserveProbes = reserves

	priorRoles := types.MapNull(types.StringType)
	if prior != nil {
		priorRoles = prior.DefaultProbeRoles
	}

	switch {
	case len(remote.DefaultProbeRoles) > 0:
		roles, d := types.MapValueFrom(ctx, types.StringType, remote.DefaultProbeRoles)
		diags.Append(d...)
		m.DefaultProbeRoles = roles
	case !priorRoles.IsNull() && !priorRoles.IsUnknown() && len(priorRoles.Elements()) == 0:
		m.DefaultProbeRoles = priorRoles
	default:
		m.DefaultProbeRoles = types.MapNull(types.StringType)
	}

	return m, diags
}

func nonNil(codes []string) []string {
	if codes == nil {
		return []string{}
	}
	return codes
}
