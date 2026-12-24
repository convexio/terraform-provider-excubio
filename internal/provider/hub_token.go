package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework-validators/ephemeralvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

type serviceAccountToken struct{ c *client.Client }

func newServiceAccountToken() ephemeral.EphemeralResource { return &serviceAccountToken{} }

type tokenModel struct {
	ServiceAccountID types.String `tfsdk:"service_account_id"`
	Name             types.String `tfsdk:"name"`
	Roles            types.Set    `tfsdk:"roles"`
	Scopes           types.Set    `tfsdk:"scopes"`
	Selector         types.String `tfsdk:"selector"`
	ExpiresAt        types.String `tfsdk:"expires_at"`
	TokenVersion     types.String `tfsdk:"token_version"`
	Token            types.String `tfsdk:"token"`
	ID               types.String `tfsdk:"id"`
	CreatedAt        types.String `tfsdk:"created_at"`
}

func (r *serviceAccountToken) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hub_service_account_token"
}

func (r *serviceAccountToken) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	r.c = configuredHub(req.ProviderData, &resp.Diagnostics)
}

func (r *serviceAccountToken) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	permissions := func(description string, allowed ...string) schema.SetAttribute {
		return schema.SetAttribute{
			Optional: true, ElementType: types.StringType, Description: description,
			Validators: []validator.Set{setvalidator.SizeAtLeast(1), setvalidator.NoNullValues(), setvalidator.ValueStringsAre(stringvalidator.OneOf(allowed...))},
		}
	}
	resp.Schema = schema.Schema{
		Description: "A temporary Hub service-account token. Set exactly one of roles and scopes.",
		Attributes: map[string]schema.Attribute{
			"service_account_id": schema.StringAttribute{Required: true, Description: "Hub service account UUID.", Validators: []validator.String{uuidValidator()}},
			"name":               schema.StringAttribute{Required: true, Description: "Token name in the Hub audit log.", Validators: []validator.String{trimmedValidator()}},
			"roles":              permissions("One or more active roles of the account from viewer, responder, author and approver.", "viewer", "responder", "author", "approver"),
			"scopes":             permissions("One or both of tickets and metrics.", "tickets", "metrics"),
			"selector":           schema.StringAttribute{Optional: true, Description: "Hub selector restricting alerts and downtimes."},
			"expires_at":         schema.StringAttribute{Optional: true, Description: "Expiry in RFC 3339 format. Choose a time just beyond the expected run.", Validators: []validator.String{rfc3339Validator{}}},
			"token_version":      schema.StringAttribute{Optional: true, Description: "Rotation marker. Change it with the write-only consumer's version."},
			"token":              schema.StringAttribute{Computed: true, Sensitive: true, Description: "One-time value valid until Close or expiry."},
			"id":                 schema.StringAttribute{Computed: true, Description: "Token UUID."},
			"created_at":         schema.StringAttribute{Computed: true, Description: "Creation time in RFC 3339 format."},
		},
	}
}

func (r *serviceAccountToken) ConfigValidators(context.Context) []ephemeral.ConfigValidator {
	return []ephemeral.ConfigValidator{ephemeralvalidator.ExactlyOneOf(path.MatchRoot("roles"), path.MatchRoot("scopes"))}
}

func (r *serviceAccountToken) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var m tokenModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.ServiceAccountTokenRequest{
		ServiceAccount: m.ServiceAccountID.ValueString(), Name: m.Name.ValueString(),
		Roles: setStrings(ctx, m.Roles, &resp.Diagnostics), Scopes: setStrings(ctx, m.Scopes, &resp.Diagnostics),
		Selector: strPtr(m.Selector), ExpiresAt: strPtr(m.ExpiresAt),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	// Every Open mints afresh, including after a token_version change.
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
	} else {
		m.ID, m.CreatedAt, m.Token = types.StringValue(out.ID), types.StringValue(out.CreatedAt), types.StringValue(out.Token)
		id, _ := json.Marshal(out.ID)
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, "id", id)...)
		resp.Diagnostics.Append(resp.Result.Set(ctx, &m)...)
	}
	if resp.Diagnostics.HasError() {
		r.revoke(ctx, out.ID, &resp.Diagnostics)
	}
}

func (r *serviceAccountToken) Close(ctx context.Context, req ephemeral.CloseRequest, resp *ephemeral.CloseResponse) {
	data, diags := req.Private.GetKey(ctx, "id")
	resp.Diagnostics.Append(diags...)
	var id string
	if json.Unmarshal(data, &id) != nil || !uuidRe.MatchString(id) {
		resp.Diagnostics.AddError("Missing Hub token ID", "Check the Hub token.create audit event and revoke the issued token.")
		return
	}
	r.revoke(ctx, id, &resp.Diagnostics)
}

func (r *serviceAccountToken) revoke(ctx context.Context, id string, diags *diag.Diagnostics) {
	// A 404 can also mean the caller lost permission to revoke this token.
	if err := r.c.RevokeServiceAccountToken(ctx, id); err != nil {
		apiError(diags, "Could not confirm revocation of Hub token "+id, err)
	}
}
