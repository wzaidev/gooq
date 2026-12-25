package androidlogin

import "context"

// GetSKey returns the cached SKey or acquires one through Tickets.
func (c *Client) GetSKey(ctx context.Context) (string, error) {
	return c.Tickets.GetSKey(ctx)
}

// GetPSKey returns the cached domain PSKey or acquires one through Tickets.
func (c *Client) GetPSKey(ctx context.Context, domain string) (string, error) {
	return c.Tickets.GetPSKey(ctx, domain)
}

// GetCookies returns the domain cookies composed by Tickets.
func (c *Client) GetCookies(ctx context.Context, domain string) (map[string]string, error) {
	return c.Tickets.GetCookies(ctx, domain)
}

// GetCsrfToken derives a CSRF token from the Tickets SKey.
func (c *Client) GetCsrfToken(ctx context.Context) (int32, error) {
	return c.Tickets.GetCSRFToken(ctx)
}
