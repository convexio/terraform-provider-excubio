package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

type serviceAccountTokenResource struct{ hubAccess }

func newServiceAccountTokenResource() resource.Resource {
	return &serviceAccountTokenResource{hubAccess{remove: (*client.Client).RevokeServiceAccountToken}}
}

func (r *serviceAccountTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hub_service_account_token"
}

func (r *serviceAccountTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	permissions := func(description string, allowed ...string) schema.SetAttribute {
		return schema.SetAttribute{
			Optional:      true,
			ElementType:   types.StringType,
			Description:   description,
			PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
			Validators: []validator.Set{
				setvalidator.SizeAtLeast(1),
				setvalidator.NoNullValues(),
				setvalidator.ValueStringsAre(stringvalidator.OneOf(allowed...)),
			},
		}
	}
	resp.Schema = schema.Schema{
		Description: "A persistent Hub service-account token. Set exactly one of roles and scopes. " +
			"The one-time token value is stored in state so write-only consumers can receive it; encrypt OpenTofu state.",
		Attributes: map[string]schema.Attribute{
			"service_account_id": immutableString(true, "Hub service account UUID.", uuidValidator()),
			"name":               immutableString(true, "Token name in the Hub audit log.", trimmedValidator()),
			"roles":              permissions("One or more active roles of the account from viewer, responder, author and approver.", "viewer", "responder", "author", "approver"),
			"scopes":             permissions("One or both of tickets and metrics.", "tickets", "metrics"),
			"selector":           immutableString(false, "Hub selector restricting alerts and downtimes."),
			"expires_at":         immutableString(false, "Expiry in RFC 3339 format.", rfc3339Validator{}),
			"token_version":      immutableString(false, "Rotation marker. Change it to replace the token and revoke the previous one."),
			"token": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "One-time token value shown at creation; null after import. Encrypt OpenTofu state.",
				PlanModifiers: keep,
			},
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Token UUID.",
				PlanModifiers: keep,
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation time in RFC 3339 format.",
				PlanModifiers: keep,
			},
		},
	}
}

func (r *serviceAccountTokenResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{resourcevalidator.ExactlyOneOf(path.MatchRoot("roles"), path.MatchRoot("scopes"))}
}

func (r *serviceAccountTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m tokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.ServiceAccountTokenRequest{
		ServiceAccount: m.ServiceAccountID.ValueString(),
		Name:           m.Name.ValueString(),
		Roles:          setStrings(ctx, m.Roles, &resp.Diagnostics),
		Scopes:         setStrings(ctx, m.Scopes, &resp.Diagnostics),
		Selector:       strPtr(m.Selector),
		ExpiresAt:      strPtr(m.ExpiresAt),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.c.CreateServiceAccountToken(ctx, in)
	if err != nil {
		apiError(&resp.Diagnostics, "Creating Hub service account token failed", err)
		return
	}
	if !uuidRe.MatchString(out.ID) {
		resp.Diagnostics.AddError("Missing Hub token ID", "Check the Hub token.create audit event and revoke the issued token.")
		return
	}
	if out.Token == "" {
		resp.Diagnostics.AddError("Missing Hub token value", "The Hub did not return the one-time token.")
		if revokeErr := r.c.RevokeServiceAccountToken(ctx, out.ID); revokeErr != nil {
			apiError(&resp.Diagnostics, "Could not confirm revocation of Hub token "+out.ID, revokeErr)
		}
		return
	}
	m.ID = types.StringValue(out.ID)
	m.CreatedAt = types.StringValue(out.CreatedAt)
	m.Token = types.StringValue(out.Token)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *serviceAccountTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m tokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tok, err := r.c.GetServiceAccountToken(ctx, m.ServiceAccountID.ValueString(), m.ID.ValueString())
	if client.NotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading Hub service account token failed", err)
		return
	}
	m.ID = types.StringValue(tok.ID)
	m.Name = types.StringValue(tok.Name)
	if len(tok.Roles) > 0 {
		m.Roles = setOf(tok.Roles)
	} else {
		m.Roles = types.SetNull(types.StringType)
	}
	if len(tok.Scopes) > 0 {
		m.Scopes = setOf(tok.Scopes)
	} else {
		m.Scopes = types.SetNull(types.StringType)
	}
	m.Selector = types.StringPointerValue(tok.Selector)
	m.ExpiresAt = sameTime(m.ExpiresAt, tok.ExpiresAt)
	m.CreatedAt = types.StringValue(tok.CreatedAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *serviceAccountTokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || !uuidRe.MatchString(parts[0]) || !uuidRe.MatchString(parts[1]) {
		resp.Diagnostics.AddError("Invalid Hub token import ID", "Import by <service_account_id>/<token_id> with both UUIDs in lower case.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_account_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
