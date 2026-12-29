package wordpress

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/Adrixan/multiposter/gocore/social"
	"github.com/google/uuid"
)

const redirect = "multiposter://wordpress"

// BeginSignIn returns the page on which WordPress asks the user to approve an application password.
func (c *Client) BeginSignIn(ctx context.Context, raw string) (string, error) {
	_, page, err := c.discover(ctx, raw)
	if err != nil {
		return "", err
	}
	q := page.Query()
	q.Set("app_name", "Multiposter")
	q.Set("app_id", uuid.NewString())
	q.Set("success_url", redirect)
	page.RawQuery = q.Encode()
	return page.String(), nil
}

// FinishSignIn takes the address that WordPress opened after the approval.
func (c *Client) FinishSignIn(ctx context.Context, raw, result string) error {
	fields, ok := strings.CutPrefix(result, redirect+"?")
	q, err := url.ParseQuery(fields)
	if !ok || err != nil || q.Get("user_login") == "" || q.Get("password") == "" {
		return social.CodeInvalid
	}
	addr, _, err := c.discover(ctx, raw)
	if err != nil {
		return err
	}
	return c.Link(ctx, addr, q.Get("user_login"), q.Get("password"))
}

// discover asks the blog for its approval page. No credential is involved, so a
// blog that redirects may be asked again under its name with or without www.
func (c *Client) discover(ctx context.Context, raw string) (string, *url.URL, error) {
	addr, err := address(raw)
	if err != nil {
		return "", nil, err
	}
	page, err := c.approval(ctx, addr)
	if err == social.Rejected {
		other, bare := strings.CutPrefix(addr, "www.")
		if !bare {
			other = "www." + addr
		}
		if p, e := c.approval(ctx, other); e == nil {
			return other, p, nil
		}
	}
	return addr, page, err
}

func (c *Client) approval(ctx context.Context, addr string) (*url.URL, error) {
	var index struct {
		Authentication json.RawMessage
	}
	for _, route := range []string{"/wp-json/?", "/?rest_route=/&"} {
		r, err := c.http.Do(ctx, social.Request{URL: "https://" + addr + route + "_fields=authentication"})
		if err != nil {
			return nil, err
		}
		if r.OK() && json.Unmarshal(r.Data, &index) == nil && len(index.Authentication) > 0 {
			break
		}
	}
	// PHP writes an empty list instead of an object when the blog offers no sign-in.
	var methods map[string]struct {
		Endpoints struct{ Authorization string }
	}
	if json.Unmarshal(index.Authentication, &methods) != nil {
		return nil, social.ServerUnsupported
	}
	page, err := url.Parse(methods["application-passwords"].Endpoints.Authorization)
	if err != nil || page.Scheme != "https" || page.Hostname() == "" || page.User != nil {
		return nil, social.ServerUnsupported
	}
	return page, nil
}
