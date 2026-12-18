// Package enrollsy is a small, read-only client for the Enrollsy parent-portal
// GraphQL API. It has no GUI dependencies.
package enrollsy

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const PageSize = 25

// The endpoints and the pause are variables only so demo mode can point the
// app at its built-in fake server; nothing else changes them.
var (
	GraphQLURL = "https://gql.enrollsy.com/"
	FileURL    = "https://gql.enrollsy.com/file/"
	// Pause between requests; be gentle with Enrollsy's servers.
	Pause = 500 * time.Millisecond
)

//go:embed queries/activities.graphql
var activitiesQuery string

// ErrAuth means the token was missing, expired, or rejected.
var ErrAuth = errors.New("enrollsy: not authorised")

// AuthError wraps ErrAuth with detail.
type AuthError struct{ Msg string }

func (e *AuthError) Error() string { return "auth: " + e.Msg }
func (e *AuthError) Unwrap() error { return ErrAuth }

// Client talks to gql.enrollsy.com. Token may be empty for Login.
type Client struct {
	HTTP  *http.Client
	Token string
	// Sleep is called between requests; tests replace it.
	Sleep func(time.Duration)
	// GraphQL and Files are the endpoints; tests point them at a fake server.
	GraphQL, Files string
}

func New(token string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 60 * time.Second}, Token: token, Sleep: time.Sleep,
		GraphQL: GraphQLURL, Files: FileURL}
}

func (c *Client) setHeaders(h http.Header) {
	h.Set("apollographql-client-name", "web")
	h.Set("apollographql-client-version", "1.0")
	h.Set("origin", "https://app.enrollsy.com")
	h.Set("referer", "https://app.enrollsy.com/")
	h.Set("user-agent", "enrollsy-archive (personal family archive)")
	if c.Token != "" {
		h.Set("authorization", "Bearer "+c.Token)
	}
}

type gqlError struct {
	Message string `json:"message"`
}

// do runs one GraphQL operation and decodes data into out.
func (c *Client) do(ctx context.Context, op, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"operationName": op, "query": query, "variables": vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.GraphQL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	c.setHeaders(req.Header)
	req.Header.Set("content-type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return &AuthError{fmt.Sprintf("HTTP %d from GraphQL", resp.StatusCode)}
	}
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	if len(env.Errors) > 0 {
		msg, _ := json.Marshal(env.Errors)
		s := truncate(string(msg), 500)
		if isAuthMessage(env.Errors) {
			return &AuthError{s}
		}
		return fmt.Errorf("graphql: %s", s)
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.Unmarshal(env.Data, out)
}

// isAuthMessage spots sign-in problems ("Unauthorized request", "Invalid
// credentials", expired JWT) but not schema errors that merely name a type
// such as AuthenticateParentAccountPayload.
func isAuthMessage(errs []gqlError) bool {
	for _, e := range errs {
		l := strings.ToLower(e.Message)
		if strings.Contains(l, "cannot query field") || strings.Contains(l, "variable \"") {
			continue
		}
		for _, w := range []string{"unauthorized", "not authorized", "unauthenticated", "credential",
			"password", "jwt", "token", "permission", "forbidden"} {
			if strings.Contains(l, w) {
				return true
			}
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

const loginMutation = `mutation AuthenticateParentAccount($companyId: ID!, $email: String!, $password: String!) {
  authenticateParentAccount(companyId: $companyId, email: $email, password: $password) {
    id
    token
    parentAccount { id }
    parentAccountAccesses { id accessFromParentAccount { id } }
  }
}`

// Login signs in with email and password (legacy mutation; the only mutation
// this app ever calls). It returns the parent-account ID and a 14-day JWT, and
// sets c.Token. A login that is a secondary access (for example a spouse's) has
// no parent account of its own; like the web app, the ID is then the first
// account it has access to. The payload's own id is null.
func (c *Client) Login(ctx context.Context, companyID, email, password string) (parentID, token string, err error) {
	var out struct {
		Auth *struct {
			Token         string `json:"token"`
			ParentAccount *struct {
				ID string `json:"id"`
			} `json:"parentAccount"`
			Accesses []struct {
				From *struct {
					ID string `json:"id"`
				} `json:"accessFromParentAccount"`
			} `json:"parentAccountAccesses"`
		} `json:"authenticateParentAccount"`
	}
	saved := c.Token
	c.Token = ""
	err = c.do(ctx, "AuthenticateParentAccount", loginMutation,
		map[string]any{"companyId": companyID, "email": email, "password": password}, &out)
	if err != nil {
		c.Token = saved
		if errors.Is(err, ErrAuth) {
			return "", "", err
		}
		// Network and server errors are not a wrong password; pass them on as they are.
		return "", "", fmt.Errorf("password login: %w", err)
	}
	if out.Auth == nil || out.Auth.Token == "" {
		c.Token = saved
		return "", "", &AuthError{"password login returned no token"}
	}
	c.Token = out.Auth.Token
	if pa := out.Auth.ParentAccount; pa != nil && pa.ID != "" {
		return pa.ID, out.Auth.Token, nil
	}
	for _, a := range out.Auth.Accesses {
		if a.From != nil && a.From.ID != "" {
			return a.From.ID, out.Auth.Token, nil
		}
	}
	return "", out.Auth.Token, nil
}

// Enrollment is one child's enrollment at the school.
type Enrollment struct {
	ID        string `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

// Adapted from getParentPortalAccountEnrollees in the web app's bundle. The web
// app asks only for ACTIVE enrollments; leaving out the status filter would also
// return deleted ones, so this keeps the filter and callers merge with config.
const enrolleesQuery = `query getParentPortalAccountEnrollees($id: ID!, $companyId: ID!) {
  parentAccounts(where: {id: $id, registrations_some: {company: {id: $companyId}, status_in: [ACTIVE, INACTIVE]}}, first: 1) {
    id
    enrollees(where: {enrollments_some: {status: ACTIVE, company: {id: $companyId}}}) {
      id
      enrollments(where: {status: ACTIVE, company: {id: $companyId}}) {
        id
        firstName
        lastName
      }
    }
  }
}`

// Enrollments lists the signed-in parent's children's active enrollments.
func (c *Client) Enrollments(ctx context.Context, parentID, companyID string) ([]Enrollment, error) {
	var out struct {
		ParentAccounts []struct {
			Enrollees []struct {
				Enrollments []Enrollment `json:"enrollments"`
			} `json:"enrollees"`
		} `json:"parentAccounts"`
	}
	if err := c.do(ctx, "getParentPortalAccountEnrollees", enrolleesQuery,
		map[string]any{"id": parentID, "companyId": companyID}, &out); err != nil {
		return nil, err
	}
	var res []Enrollment
	for _, pa := range out.ParentAccounts {
		for _, e := range pa.Enrollees {
			res = append(res, e.Enrollments...)
		}
	}
	return res, nil
}

// Page is one page of a child's timeline, newest first. Nodes are kept raw so
// the archive stores exactly what the server sent.
type Page struct {
	Nodes       []json.RawMessage
	HasNextPage bool
	EndCursor   string
}

// Activities fetches one timeline page. after is "" for the first page.
func (c *Client) Activities(ctx context.Context, companyID, enrollmentID, after string) (*Page, error) {
	vars := map[string]any{
		"first": PageSize,
		"activityWhereInput": map[string]any{
			"deletedAt":  nil,
			"company":    map[string]any{"id": companyID},
			"enrollment": map[string]any{"id": enrollmentID},
			"OR": []any{
				map[string]any{"definition": nil},
				map[string]any{"definition": map[string]any{"visibleTo_some": map[string]any{"type": "PARENT_ACCOUNT"}}},
			},
		},
	}
	if after != "" {
		vars["after"] = after
	}
	var out struct {
		Conn struct {
			Edges []struct {
				Node json.RawMessage `json:"node"`
			} `json:"edges"`
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
		} `json:"activitiesConnection"`
	}
	if err := c.do(ctx, "getActivitiesAsParentAccount", activitiesQuery, vars, &out); err != nil {
		return nil, err
	}
	p := &Page{HasNextPage: out.Conn.PageInfo.HasNextPage, EndCursor: out.Conn.PageInfo.EndCursor}
	for _, e := range out.Conn.Edges {
		p.Nodes = append(p.Nodes, e.Node)
	}
	return p, nil
}

// Download saves a file (no auth needed) to dest via a .part file, unless dest
// exists. It sets the file's times to when, and pauses afterwards. It reports
// whether it downloaded anything.
func (c *Client) Download(ctx context.Context, key, dest string, when time.Time) (bool, error) {
	if _, err := os.Stat(dest); err == nil {
		return false, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Files+QuoteKey(key), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("user-agent", "enrollsy-archive (personal family archive)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false, fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return false, err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return false, err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return false, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return false, err
	}
	_ = os.Chtimes(dest, when, when)
	c.Sleep(Pause)
	return true, nil
}

// Claims are the JWT fields this app cares about.
type Claims struct {
	Exp int64 `json:"exp"`
}

// ParseClaims decodes a JWT payload without verifying it.
func ParseClaims(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return Claims{}, errors.New("not a JWT")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return Claims{}, err
	}
	var c Claims
	return c, json.Unmarshal(b, &c)
}

// Expiry returns the token's expiry time.
func Expiry(token string) (time.Time, error) {
	c, err := ParseClaims(token)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(c.Exp, 0), nil
}
