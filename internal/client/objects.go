package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Team is the API's Team.
type Team struct {
	Slug      string       `json:"slug"`
	Name      string       `json:"name"`
	Mail      *string      `json:"mail"`
	IdpGroup  *string      `json:"idp_group"`
	Members   []TeamMember `json:"members,omitempty"`
	Rotations []string     `json:"rotations,omitempty"`
}

// TeamMember is the API's TeamMember.
type TeamMember struct {
	PersonID    string `json:"person_id"`
	DisplayName string `json:"display_name,omitempty"`
	Role        string `json:"role"`
	Source      string `json:"source,omitempty"`
}

// MemberRole is an entry of setTeamMembers.
type MemberRole struct {
	PersonID string `json:"person_id"`
	Role     string `json:"role"`
}

func teamPath(slug string) string { return "/api/v1/teams/" + Seg(slug) }

// GetTeam reads a team with its members.
func (c *Client) GetTeam(ctx context.Context, slug string) (*Team, error) {
	var t Team
	return &t, c.Get(ctx, teamPath(slug), nil, &t)
}

// CreateTeam creates a team.
func (c *Client) CreateTeam(ctx context.Context, t Team) (*Team, error) {
	var out Team
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/teams", nil, nil, Team{Slug: t.Slug, Name: t.Name, Mail: t.Mail, IdpGroup: t.IdpGroup}, &out)
	return &out, err
}

// UpdateTeam changes a team's name, mail address and IdP group.
func (c *Client) UpdateTeam(ctx context.Context, t Team) (*Team, error) {
	var out Team
	_, err := c.Do(ctx, http.MethodPatch, teamPath(t.Slug), nil, nil, Team{Slug: t.Slug, Name: t.Name, Mail: t.Mail, IdpGroup: t.IdpGroup}, &out)
	return &out, err
}

// DeleteTeam deletes a team with its rotations.
func (c *Client) DeleteTeam(ctx context.Context, slug string) error {
	_, err := c.Do(ctx, http.MethodDelete, teamPath(slug), nil, nil, nil, nil)
	return err
}

// SetTeamMembers sets the team's manually managed members and the roles.
func (c *Client) SetTeamMembers(ctx context.Context, team string, members []MemberRole) ([]TeamMember, error) {
	if members == nil {
		members = []MemberRole{}
	}
	var out []TeamMember
	_, err := c.Do(ctx, http.MethodPut, teamPath(team)+"/members", nil, nil, members, &out)
	return out, err
}

// Window is a restriction of a layer.
type Window struct {
	Days []string `json:"days"`
	From string   `json:"from"`
	To   string   `json:"to"`
}

// Layer is the API's Layer.
type Layer struct {
	Name         string   `json:"name"`
	Pattern      string   `json:"pattern"`
	Length       *string  `json:"length,omitempty"`
	Handover     *string  `json:"handover,omitempty"`
	HandoverDay  *int64   `json:"handover_day,omitempty"`
	Mode         *string  `json:"mode,omitempty"`
	MinOnDuty    *int64   `json:"min_on_duty,omitempty"`
	MaxDuty      *string  `json:"max_duty,omitempty"`
	People       []string `json:"people"`
	StartsAt     string   `json:"starts_at"`
	EndsAt       *string  `json:"ends_at,omitempty"`
	Anchor       *string  `json:"anchor,omitempty"`
	Restrictions []Window `json:"restrictions"`
	CalendarID   *string  `json:"calendar_id,omitempty"`
	Holidays     *string  `json:"holidays,omitempty"`
}

// Level is an escalation level.
type Level struct {
	Target string `json:"target"`
	After  string `json:"after"`
}

// Escalation is a rotation's escalation.
type Escalation struct {
	Levels     []Level `json:"levels"`
	Repeat     int64   `json:"repeat"`
	AckTimeout *string `json:"ack_timeout"`
}

// Grouping is a rotation's grouping of alerts into incidents.
type Grouping struct {
	Window         string `json:"window"`
	StormIncidents int64  `json:"storm_incidents"`
	StormWindow    string `json:"storm_window"`
}

// NumberTest is a rotation's weekly number test.
type NumberTest struct {
	Days []string `json:"days"`
	Time string   `json:"time"`
}

// HandsetStep is a step of a handset's media chain.
type HandsetStep struct {
	Medium string `json:"medium"`
	Wait   string `json:"wait"`
}

// Handset is the phone a rotation passes on at hand-over.
type Handset struct {
	Number       *string       `json:"number,omitempty"`
	NumberMasked string        `json:"number_masked,omitempty"`
	MediaChain   []HandsetStep `json:"media_chain"`
}

// Rotation is the API's Rotation; Version is read only.
type Rotation struct {
	Version        string      `json:"version,omitempty"`
	Slug           string      `json:"slug"`
	Name           string      `json:"name"`
	Timezone       string      `json:"timezone"`
	Layers         []Layer     `json:"layers"`
	Grouping       *Grouping   `json:"grouping,omitempty"`
	Escalation     *Escalation `json:"escalation,omitempty"`
	MinMedia       []string    `json:"min_media"`
	GapFallback    []string    `json:"gap_fallback"`
	ResolveMessage *bool       `json:"resolve_message,omitempty"`
	NumberTest     *NumberTest `json:"number_test"`
	Handset        *Handset    `json:"handset"`
}

func rotationPath(team, slug string) string {
	return teamPath(team) + "/rotations/" + Seg(slug)
}

// writable drops what the API reads but doesn't take.
func (r Rotation) writable() Rotation {
	r.Version = ""
	if r.Handset != nil {
		h := *r.Handset
		h.NumberMasked = ""
		r.Handset = &h
	}
	return r
}

// GetRotation reads a rotation.
func (c *Client) GetRotation(ctx context.Context, team, slug string) (*Rotation, error) {
	var r Rotation
	return &r, c.Get(ctx, rotationPath(team, slug), nil, &r)
}

// CreateRotation creates a rotation in a team.
func (c *Client) CreateRotation(ctx context.Context, team string, r Rotation) (*Rotation, error) {
	var out Rotation
	_, err := c.Do(ctx, http.MethodPost, teamPath(team)+"/rotations", nil, nil, r.writable(), &out)
	return &out, err
}

// ReplaceRotation replaces a rotation; with a version, only if the rotation
// is still at it.
func (c *Client) ReplaceRotation(ctx context.Context, team string, r Rotation, version string) (*Rotation, error) {
	var headers map[string]string
	if version != "" {
		headers = map[string]string{"If-Match": `"` + version + `"`}
	}
	var out Rotation
	_, err := c.Do(ctx, http.MethodPut, rotationPath(team, r.Slug), nil, headers, r.writable(), &out)
	return &out, err
}

// DeleteRotation deletes a rotation.
func (c *Client) DeleteRotation(ctx context.Context, team, slug string) error {
	_, err := c.Do(ctx, http.MethodDelete, rotationPath(team, slug), nil, nil, nil, nil)
	return err
}

// Hub is the API's Hub.
type Hub struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Version          *string  `json:"version"`
	Connected        bool     `json:"connected"`
	LastSeenAt       *string  `json:"last_seen_at"`
	CertExpiresAt    *string  `json:"cert_expires_at"`
	RevokedAt        *string  `json:"revoked_at"`
	DecommissionedAt *string  `json:"decommissioned_at"`
	Rotations        []string `json:"rotations"`
	WatchRotation    string   `json:"watch_rotation"`
	State            string   `json:"state"`
	Hosting          string   `json:"hosting"`
	URL              *string  `json:"url"`
	// Why its installation failed to set it up (state failed).
	ProvisioningError *string `json:"provisioning_error"`
}

// HubChange is the body of createHub and updateHub.
type HubChange struct {
	Name                 string   `json:"name,omitempty"`
	WatchRotation        string   `json:"watch_rotation,omitempty"`
	WatchFallbackNumbers []string `json:"watch_fallback_numbers,omitempty"`
	Rotations            []string `json:"rotations"`
}

// HubCreate is the body of createHub: a hub the customer runs (hosting
// self) or one the vendor runs (hosting vendor), with its host label and
// first admin.
type HubCreate struct {
	HubChange
	Hosting      string `json:"hosting,omitempty"`
	HostLabel    string `json:"host_label,omitempty"`
	AdminSubject string `json:"admin_subject,omitempty"`
}

// EnrolmentToken is a one-time token of a hub.
type EnrolmentToken struct {
	Token     string `json:"enrolment_token"`
	ExpiresAt string `json:"expires_at"`
}

// GetHub reads a hub.
func (c *Client) GetHub(ctx context.Context, id string) (*Hub, error) {
	var e Hub
	return &e, c.Get(ctx, "/api/v1/hubs/"+Seg(id), nil, &e)
}

// FindHub finds a hub by name among the tenant's hubs; nil: none.
func (c *Client) FindHub(ctx context.Context, name string) (*Hub, error) {
	cursor := ""
	for {
		q := url.Values{"limit": {"500"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Items      []Hub   `json:"items"`
			NextCursor *string `json:"next_cursor"`
		}
		if err := c.Get(ctx, "/api/v1/hubs", q, &page); err != nil {
			return nil, err
		}
		for i := range page.Items {
			if page.Items[i].Name == name {
				return &page.Items[i], nil
			}
		}
		if page.NextCursor == nil {
			return nil, nil
		}
		cursor = *page.NextCursor
	}
}

// CreateHub creates a hub and, for one the customer runs, its first
// enrolment token; a hub the vendor runs has none (empty).
func (c *Client) CreateHub(ctx context.Context, e HubCreate) (*Hub, *EnrolmentToken, error) {
	var out struct {
		Hub Hub `json:"hub"`
		EnrolmentToken
	}
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/hubs", nil, nil, e, &out)
	return &out.Hub, &out.EnrolmentToken, err
}

// UpdateHub changes a hub's allowlist, Watch rotation and fallback numbers.
func (c *Client) UpdateHub(ctx context.Context, id string, e HubChange) (*Hub, error) {
	e.Name = ""
	var out Hub
	_, err := c.Do(ctx, http.MethodPatch, "/api/v1/hubs/"+Seg(id), nil, nil, e, &out)
	return &out, err
}

// IssueEnrolmentToken issues a new enrolment token for a hub.
func (c *Client) IssueEnrolmentToken(ctx context.Context, id string) (*EnrolmentToken, error) {
	var out EnrolmentToken
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/hubs/"+Seg(id)+"/enrolment-token", nil, nil, nil, &out)
	return &out, err
}

// RevokeHub revokes a hub's certificate, with decommission for good.
func (c *Client) RevokeHub(ctx context.Context, id string, decommission bool) error {
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/hubs/"+Seg(id)+"/revoke", nil, nil, map[string]bool{"decommission": decommission}, nil)
	return err
}

// Person is the API's PersonSummary.
type Person struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"display_name"`
	Email       *string `json:"email"`
}

// FindPerson finds the person with an exact e-mail address or login.
func (c *Client) FindPerson(ctx context.Context, emailOrLogin string) (*Person, error) {
	var page struct {
		Items []Person `json:"items"`
	}
	if err := c.Get(ctx, "/api/v1/people", url.Values{"email": {emailOrLogin}}, &page); err != nil {
		return nil, err
	}
	switch len(page.Items) {
	case 0:
		return nil, fmt.Errorf("no person of the tenant has the e-mail address or login %q; people come from the identity provider at their first login", emailOrLogin)
	case 1:
		return &page.Items[0], nil
	default:
		ids := make([]string, len(page.Items))
		for i, p := range page.Items {
			ids[i] = p.ID
		}
		return nil, fmt.Errorf("%d people have the e-mail address or login %q: %s", len(ids), emailOrLogin, strings.Join(ids, ", "))
	}
}

// TenantSettings is the API's TenantSettings.
type TenantSettings struct {
	RotationMinimums struct {
		EscalationLevels *int64 `json:"escalation_levels"`
		NumberTest       *bool  `json:"number_test"`
		MinPeople        *int64 `json:"min_people"`
	} `json:"rotation_minimums"`
	PersonReporting string `json:"person_reporting"`
	OfficeHours     *struct {
		Days []string `json:"days"`
		From string   `json:"from"`
		To   string   `json:"to"`
	} `json:"office_hours"`
	ContactCallingCodes     []string `json:"contact_calling_codes"`
	IncidentRetentionMonths int64    `json:"incident_retention_months"`
	SmsAckCode              bool     `json:"sms_ack_code"`
}

// GetTenantSettings reads the tenant's settings.
func (c *Client) GetTenantSettings(ctx context.Context) (*TenantSettings, error) {
	var s TenantSettings
	return &s, c.Get(ctx, "/api/v1/tenant/settings", nil, &s)
}

// Number is a sender, caller or Watch number of the tenant.
type Number struct {
	Number  string   `json:"number"`
	Media   []string `json:"media"`
	Country string   `json:"country"`
	Part    string   `json:"part"`
}

// ListNumbers lists the tenant's sender and caller numbers and Watch's.
func (c *Client) ListNumbers(ctx context.Context) ([]Number, error) {
	var all []Number
	cursor := ""
	for {
		q := url.Values{"limit": {"500"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Items      []Number `json:"items"`
			NextCursor *string  `json:"next_cursor"`
		}
		if err := c.Get(ctx, "/api/v1/numbers", q, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.NextCursor == nil {
			return all, nil
		}
		cursor = *page.NextCursor
	}
}
