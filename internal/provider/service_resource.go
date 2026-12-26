package provider

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/livck/terraform-provider-livck/internal/client"
)

var (
	_ resource.Resource                = (*serviceResource)(nil)
	_ resource.ResourceWithConfigure   = (*serviceResource)(nil)
	_ resource.ResourceWithImportState = (*serviceResource)(nil)
)

type serviceResource struct {
	client *client.Client
}

type serviceModel struct {
	ID        types.String   `tfsdk:"id"`
	Name      types.String   `tfsdk:"name"`
	CheckType types.String   `tfsdk:"check_type"`
	Target    types.String   `tfsdk:"target"`
	Paused    types.Bool     `tfsdk:"paused"`
	Status    types.String   `tfsdk:"status"`
	Tags      types.Set      `tfsdk:"tags"`
	Settings  *settingsModel `tfsdk:"settings"`
}

type settingsModel struct {
	IntervalSeconds types.Int64          `tfsdk:"interval_seconds"`
	TimeoutSeconds  types.Int64          `tfsdk:"timeout_seconds"`
	Retries         types.Int64          `tfsdk:"retries"`
	AssignedProbes  types.Set            `tfsdk:"assigned_probes"`
	ReserveProbes   types.List           `tfsdk:"reserve_probes"`
	ProbeRoles      types.Map            `tfsdk:"probe_roles"`
	Config          jsontypes.Normalized `tfsdk:"config"`
}

func NewServiceResource() resource.Resource { return &serviceResource{} }

func (r *serviceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

func (r *serviceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A monitored service (HTTP, TCP, DNS, ICMP, SSL or manual). " +
			"Interval bounds, timeout/retry limits and per-check-type config fields are " +
			"validated server-side against your plan and the check type. Fetch the live " +
			"catalog via the `livck_check_types` data source.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Stable public identifier (NanoID). Used for `terraform import`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required: true,
			},
			"check_type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "One of `http`, `tcp`, `dns`, `icmp`, `ssl`, `manual`. Immutable: changing it replaces the service.",
				Validators: []validator.String{
					stringvalidator.OneOf("http", "tcp", "dns", "icmp", "ssl", "manual"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"target": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Check target (URL for http, `host:port` for tcp, hostname for dns/icmp/ssl). Required for every check type except `manual`.",
			},
			"paused": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Pause/resume monitoring declaratively. Note: the platform " +
					"may pause services server-side on plan downgrades; the next apply resumes " +
					"them (or fails at the plan limit).",
			},
			"status": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Live monitoring status (runtime state, read-only). Deliberately NOT " +
					"UseStateForUnknown: checks run continuously, so the status can legitimately change " +
					"between plan and apply, and promising the prior value would abort the apply with " +
					"'inconsistent result after apply'.",
			},
			"tags": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				MarkdownDescription: "Tag ids (`livck_tag.env_prod.id`) attached to this service. Set, the " +
					"assignment is fully managed: the list REPLACES whatever is attached (an empty set " +
					"clears it). Omitted (null), tags stay unmanaged and console-side tagging is left " +
					"untouched. Services carrying a tag referenced by a tag-synced statuspage group " +
					"appear on that group automatically.",
			},
			"settings": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Monitoring configuration. Declared, Terraform manages it. " +
					"Omitted on a new service, the service is created unconfigured and no checks " +
					"run. Omitted on a service that already has settings, they stay as they are " +
					"and simply go untracked, so removing the block stops managing the config " +
					"rather than clearing it. An imported service starts with settings unset.",
				Attributes: map[string]schema.Attribute{
					"interval_seconds": schema.Int64Attribute{
						Optional:            true,
						Computed:            true,
						MarkdownDescription: "Check interval. Floor/ceiling depend on your plan and the check type (e.g. SSL checks run at most hourly).",
						PlanModifiers:       []planmodifier.Int64{serverDefaultInt64()},
					},
					"timeout_seconds": schema.Int64Attribute{
						Optional:      true,
						Computed:      true,
						PlanModifiers: []planmodifier.Int64{serverDefaultInt64()},
					},
					"retries": schema.Int64Attribute{
						Optional:      true,
						Computed:      true,
						PlanModifiers: []planmodifier.Int64{serverDefaultInt64()},
					},
					"assigned_probes": schema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Probe location codes (see the `livck_probes` data source). Omitted, the organization's default locations apply, and so do its reserves: removing the attribute clears own locations, including ones set in the console.",
					},
					// Optional-only like probe_roles: a service that inherits reads back
					// null, one with own locations and no reserves reads back [] and is
					// kept null when the attribute is omitted.
					"reserve_probes": schema.ListAttribute{
						ElementType: types.StringType,
						Optional:    true,
						Validators:  []validator.List{listvalidator.UniqueValues(), listvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 10))},
						MarkdownDescription: "Ranked backup locations, only with your own " +
							"`assigned_probes` and separate from them. The first available backup replaces a missing location. " +
							"A free backup on a separate network checks continuously for two voting networks, " +
							"or joins a tie for four or more. Backups are free, up to your plan's location limit. " +
							"Omit this attribute for no service-specific backups.",
					},
					// Optional-only (no Computed): the API echoes back the raw
					// per-service override, so a service that merely inherits
					// reads back null and the plan stays clean.
					"probe_roles": schema.MapAttribute{
						ElementType: types.StringType,
						Optional:    true,
						MarkdownDescription: "Role per monitoring location, keyed by probe code: `full` " +
							"(default \u2014 counts for outage detection AND for uptime/response-time " +
							"metrics) or `reachability` (still checks and still raises incidents, but " +
							"is excluded from the metrics). Locations left out of the map are `full`, " +
							"and at least one location must remain `full`. Omitted entirely, the " +
							"organization's roles apply: removing the attribute clears an override, " +
							"including one set in the console.",
					},
					"config": schema.StringAttribute{
						CustomType: jsontypes.NormalizedType{},
						Optional:   true,
						Sensitive:  true,
						MarkdownDescription: "Check-type specific config as JSON (fields, conditions, headers, auth). " +
							"Secret values (header values, auth credentials) are write-only: the API returns " +
							"a keep-sentinel which the provider transparently resolves against the state, " +
							"so plans stay clean. After `terraform import`, secrets cannot be recovered and " +
							"must be re-applied.",
					},
				},
			},
		},
	}
}

func (r *serviceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (r *serviceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ServiceInput{
		Name:      plan.Name.ValueString(),
		CheckType: plan.CheckType.ValueString(),
	}
	if !plan.Target.IsNull() {
		in.Target = plan.Target.ValueStringPointer()
	}

	settingsIn, diags := settingsInputFromModel(ctx, plan.Settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Settings = settingsIn
	in.Tags = tagIDsFromSet(ctx, plan.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateService(ctx, in)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Creating the service failed", err)
		return
	}

	if plan.Paused.ValueBool() {
		if created, err = r.client.PauseService(ctx, created.ID); err != nil {
			addAPIError(&resp.Diagnostics, "Pausing the service after creation failed", err)
			return
		}
	}

	state, diags := serviceModelFromAPI(ctx, created, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *serviceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	remote, err := r.client.GetService(ctx, state.ID.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "Reading the service failed", err)
		return
	}

	newState, diags := serviceModelFromAPI(ctx, remote, &state)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *serviceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state serviceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ServiceInput{Name: plan.Name.ValueString()}
	if !plan.Target.IsNull() {
		in.Target = plan.Target.ValueStringPointer()
	}

	settingsIn, diags := settingsInputFromModel(ctx, plan.Settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Settings = settingsIn
	in.Tags = tagIDsFromSet(ctx, plan.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateService(ctx, state.ID.ValueString(), in)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Updating the service failed", err)
		return
	}

	if plan.Paused.ValueBool() != updated.IsPaused {
		if plan.Paused.ValueBool() {
			updated, err = r.client.PauseService(ctx, state.ID.ValueString())
		} else {
			updated, err = r.client.ResumeService(ctx, state.ID.ValueString())
		}
		if err != nil {
			addAPIError(&resp.Diagnostics, "Changing the pause state failed", err)
			return
		}
	}

	newState, diags := serviceModelFromAPI(ctx, updated, &plan)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *serviceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteService(ctx, state.ID.ValueString()); err != nil && !errors.Is(err, client.ErrNotFound) {
		addAPIError(&resp.Diagnostics, "Deleting the service failed", err)
	}
}

func (r *serviceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// settingsInputFromModel converts the nested settings block to the API write shape.
func settingsInputFromModel(ctx context.Context, m *settingsModel) (*client.ServiceSettingsInput, diag.Diagnostics) {
	var diags diag.Diagnostics

	if m == nil {
		return nil, diags
	}

	in := &client.ServiceSettingsInput{}

	if !m.IntervalSeconds.IsNull() && !m.IntervalSeconds.IsUnknown() {
		in.IntervalSeconds = m.IntervalSeconds.ValueInt64Pointer()
	}
	if !m.TimeoutSeconds.IsNull() && !m.TimeoutSeconds.IsUnknown() {
		in.TimeoutSeconds = m.TimeoutSeconds.ValueInt64Pointer()
	}
	if !m.Retries.IsNull() && !m.Retries.IsUnknown() {
		in.Retries = m.Retries.ValueInt64Pointer()
	}
	// Omitted means the organization's locations apply, so own locations declared before
	// (or set in the console) are cleared with null. Unknown waits for the next apply.
	switch {
	case m.AssignedProbes.IsUnknown():
	case m.AssignedProbes.IsNull():
		in.AssignedProbes = client.NullableList(nil)
	default:
		probes := []string{}
		diags.Append(m.AssignedProbes.ElementsAs(ctx, &probes, false)...)
		in.AssignedProbes = client.NullableList(&probes)
	}
	// Reserves follow the same rule: omitted is none.
	switch {
	case m.ReserveProbes.IsUnknown():
	case m.ReserveProbes.IsNull():
		in.ReserveProbes = client.NullableList(nil)
	default:
		reserves := []string{}
		diags.Append(m.ReserveProbes.ElementsAs(ctx, &reserves, false)...)
		in.ReserveProbes = client.NullableList(&reserves)
	}
	switch {
	case m.ProbeRoles.IsUnknown():
		// Not known yet: the next apply sends it.
	case m.ProbeRoles.IsNull():
		// Omitted means the organization's roles apply, so an override that was declared
		// before (or set in the console) is cleared with {}. Leaving the key out kept that
		// override and failed the post-apply check against the planned null.
		roles := map[string]string{}
		in.ProbeRoles = &roles
	default:
		roles := map[string]string{}
		diags.Append(m.ProbeRoles.ElementsAs(ctx, &roles, false)...)
		in.ProbeRoles = &roles
	}
	if !m.Config.IsNull() && !m.Config.IsUnknown() {
		in.Config = json.RawMessage(m.Config.ValueString())
	}

	return in, diags
}

// serviceModelFromAPI maps an API service onto the Terraform model. `prior`
// carries the previous state/plan: it decides whether the settings block is
// present at all and supplies the secret values that the API masks with the
// keep-sentinel (see client.MergeSecrets).
func serviceModelFromAPI(ctx context.Context, remote *client.Service, prior *serviceModel) (*serviceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	m := &serviceModel{
		ID:        types.StringValue(remote.ID),
		Name:      types.StringValue(remote.Name),
		CheckType: types.StringValue(remote.CheckType),
		Target:    types.StringPointerValue(remote.Target),
		Paused:    types.BoolValue(remote.IsPaused),
		Status:    types.StringValue(remote.Status),
	}

	// tags: null in config means "unmanaged" - echoing console-side tags into
	// the state would surface them as perpetual drift, so null stays null.
	if prior == nil || prior.Tags.IsNull() {
		m.Tags = types.SetNull(types.StringType)
	} else {
		ids := make([]string, 0, len(remote.Tags))
		for _, t := range remote.Tags {
			ids = append(ids, t.ID)
		}
		set, d := types.SetValueFrom(ctx, types.StringType, ids)
		diags.Append(d...)
		m.Tags = set
	}

	// settings: null means "unmanaged", same as tags above. The API has no way to
	// clear settings (an omitted key leaves them untouched), so a service
	// configured earlier keeps echoing them back. Deciding on that echo would put
	// a value in the state that the plan says is null, which Terraform rejects as
	// an inconsistent result, leaving the block impossible to remove.
	if prior == nil || prior.Settings == nil || remote.Settings == nil {
		m.Settings = nil
		return m, diags
	}

	s := &settingsModel{
		IntervalSeconds: types.Int64Value(remote.Settings.IntervalSeconds),
		TimeoutSeconds:  types.Int64Value(remote.Settings.TimeoutSeconds),
		Retries:         types.Int64Value(remote.Settings.Retries),
	}

	priorAssigned := prior.Settings.AssignedProbes
	switch {
	case len(remote.Settings.AssignedProbes) == 0 && !priorAssigned.IsNull() && !priorAssigned.IsUnknown() && len(priorAssigned.Elements()) == 0:
		// An explicitly empty set also inherits. Keep its shape after the API normalizes it to null.
		s.AssignedProbes = priorAssigned
	case len(remote.Settings.AssignedProbes) == 0:
		s.AssignedProbes = types.SetNull(types.StringType)
	default:
		set, d := types.SetValueFrom(ctx, types.StringType, remote.Settings.AssignedProbes)
		diags.Append(d...)
		s.AssignedProbes = set
	}

	priorReserves := prior.Settings.ReserveProbes
	switch {
	case len(remote.Settings.ReserveProbes) > 0:
		list, d := types.ListValueFrom(ctx, types.StringType, remote.Settings.ReserveProbes)
		diags.Append(d...)
		s.ReserveProbes = list
	case !priorReserves.IsNull() && !priorReserves.IsUnknown() && len(priorReserves.Elements()) == 0:
		// A declared `reserve_probes = []` and an omitted attribute both mean "none". The
		// API answers null while the service inherits and [] with own locations; either
		// way the declared form is kept, so the post-apply check passes.
		s.ReserveProbes = priorReserves
	default:
		s.ReserveProbes = types.ListNull(types.StringType)
	}

	priorRoles := prior.Settings.ProbeRoles
	switch {
	case len(remote.Settings.ProbeRoles) > 0:
		roles, d := types.MapValueFrom(ctx, types.StringType, remote.Settings.ProbeRoles)
		diags.Append(d...)
		s.ProbeRoles = roles
	case !priorRoles.IsNull() && !priorRoles.IsUnknown() && len(priorRoles.Elements()) == 0:
		// The API collapses an empty role map to null, so "no override" has a
		// single representation on the wire. A declared `probe_roles = {}` says
		// the same thing; reading null back against it would fail the
		// post-apply consistency check, so the empty map is kept.
		s.ProbeRoles = priorRoles
	default:
		s.ProbeRoles = types.MapNull(types.StringType)
	}

	// prior and prior.Settings are non-nil here (early return above).
	var priorConfig json.RawMessage
	if !prior.Settings.Config.IsNull() && !prior.Settings.Config.IsUnknown() {
		priorConfig = json.RawMessage(prior.Settings.Config.ValueString())
	}

	reconciled, err := client.ReconcileConfig(remote.Settings.Config, priorConfig)
	if err != nil {
		diags.AddError("Decoding the service config failed", err.Error())
		return m, diags
	}
	if reconciled == nil {
		s.Config = jsontypes.NewNormalizedNull()
	} else {
		s.Config = jsontypes.NewNormalizedValue(string(reconciled))
	}

	m.Settings = s

	return m, diags
}

// tagIDsFromSet turns the plan's tags set into the API input: nil when the
// attribute is null/unknown (assignment unmanaged), a pointer otherwise -
// including a pointer to an EMPTY slice, which explicitly clears the tags.
func tagIDsFromSet(ctx context.Context, set types.Set, diags *diag.Diagnostics) *[]string {
	if set.IsNull() || set.IsUnknown() {
		return nil
	}

	ids := make([]string, 0, len(set.Elements()))
	diags.Append(set.ElementsAs(ctx, &ids, false)...)

	return &ids
}
