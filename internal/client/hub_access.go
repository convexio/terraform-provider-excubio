package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ServiceAccount is the service subset of the Hub User response.
type ServiceAccount struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	DisplayName string `json:"display_name"`
	CreatedAt   string `json:"created_at"`
}

func (c *Client) CreateServiceAccount(ctx context.Context, name string) (*ServiceAccount, error) {
	var account ServiceAccount
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/service-accounts", nil, nil, map[string]string{"display_name": name}, &account)
	return &account, err
}

func (c *Client) GetServiceAccount(ctx context.Context, id string) (*ServiceAccount, error) {
	var account ServiceAccount
	if err := c.Get(ctx, "/api/v1/users/"+Seg(id), nil, &account); err != nil {
		return nil, err
	}
	if account.Kind != "service" {
		return nil, fmt.Errorf("Hub user %s is not a service account", id)
	}
	return &account, nil
}

func (c *Client) DeleteServiceAccount(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/api/v1/service-accounts/"+Seg(id), nil, nil, nil, nil)
	return err
}

type RoleBinding struct {
	ID        string  `json:"id,omitempty"`
	UserID    *string `json:"user_id,omitempty"`
	IDPGroup  *string `json:"idp_group,omitempty"`
	Role      string  `json:"role"`
	ScopeTeam *string `json:"scope_team,omitempty"`
	State     string  `json:"state,omitempty"`
}

func (c *Client) CreateRoleBinding(ctx context.Context, binding RoleBinding) (*RoleBinding, error) {
	var out RoleBinding
	binding.ID, binding.State = "", ""
	_, err := c.Do(ctx, http.MethodPost, "/api/v1/role-bindings", nil, nil, binding, &out)
	return &out, err
}

func (c *Client) GetRoleBinding(ctx context.Context, id string) (*RoleBinding, error) {
	var b RoleBinding
	return &b, c.Get(ctx, "/api/v1/role-bindings/"+Seg(id), nil, &b)
}

func (c *Client) DeleteRoleBinding(ctx context.Context, id string) error {
	_, err := c.Do(ctx, http.MethodDelete, "/api/v1/role-bindings/"+Seg(id), nil, nil, nil, nil)
	return err
}

type ServiceAccountTokenRequest struct {
	ServiceAccount string   `json:"service_account"`
	Name           string   `json:"name"`
	Roles          []string `json:"roles,omitempty"`
	Scopes         []string `json:"scopes,omitempty"`
	Selector       *string  `json:"selector,omitempty"`
	ExpiresAt      *string  `json:"expires_at,omitempty"`
}

type ServiceAccountToken struct {
	ID        string   `json:"id"`
	UserID    string   `json:"user_id,omitempty"`
	Name      string   `json:"name,omitempty"`
	Roles     []string `json:"roles,omitempty"`
	Scopes    []string `json:"scopes,omitempty"`
	Selector  *string  `json:"selector,omitempty"`
	ExpiresAt *string  `json:"expires_at,omitempty"`
	Token     string   `json:"token,omitempty"`
	CreatedAt string   `json:"created_at"`
}

func (c *Client) CreateServiceAccountToken(ctx context.Context, in ServiceAccountTokenRequest) (*ServiceAccountToken, error) {
	var out ServiceAccountToken
	// A keyed write stores the entire response on the Hub. Never cache or
	// automatically repeat a mint, even when the response is lost.
	_, err := c.do(ctx, http.MethodPost, "/api/v1/tokens", nil, nil, in, &out, "")
	return &out, err
}

func (c *Client) GetServiceAccountToken(ctx context.Context, serviceAccountID, tokenID string) (*ServiceAccountToken, error) {
	cursor := ""
	for {
		query := url.Values{
			"user":    {serviceAccountID},
			"revoked": {"false"},
			"limit":   {"200"},
		}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		var page struct {
			Items      []ServiceAccountToken `json:"items"`
			NextCursor *string               `json:"next_cursor"`
		}
		if err := c.Get(ctx, "/api/v1/tokens", query, &page); err != nil {
			return nil, err
		}
		for i := range page.Items {
			if page.Items[i].ID == tokenID {
				return &page.Items[i], nil
			}
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			return nil, &Error{Status: http.StatusNotFound, Code: "object.not_found"}
		}
		cursor = *page.NextCursor
	}
}

func (c *Client) RevokeServiceAccountToken(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/api/v1/tokens/"+Seg(id), nil, nil, nil, nil, "")
	return err
}
