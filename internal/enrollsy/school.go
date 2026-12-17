package enrollsy

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// School is a company in Enrollsy terms.
type School struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	TimeZone string `json:"timeZone"`
	LogoURL  string `json:"logoUrl"`
}

// ErrNoSchool means no school matched.
var ErrNoSchool = errors.New("no school found")

const schoolQuery = `query getCompanyBySlug($slug: String!) {
  company(where: {slug: $slug}) { id name slug timeZone logoUrl }
}`

const schoolByIDQuery = `query getCompanyById($id: ID!) {
  company(where: {id: $id}) { id name slug timeZone logoUrl }
}`

// SchoolBySlug looks a school up by its portal slug. It needs no sign-in.
func (c *Client) SchoolBySlug(ctx context.Context, slug string) (*School, error) {
	var out struct {
		Company *School `json:"company"`
	}
	if err := c.do(ctx, "getCompanyBySlug", schoolQuery, map[string]any{"slug": slug}, &out); err != nil {
		return nil, err
	}
	if out.Company == nil {
		return nil, ErrNoSchool
	}
	return out.Company, nil
}

// SchoolByID looks a school up by its company ID.
func (c *Client) SchoolByID(ctx context.Context, id string) (*School, error) {
	var out struct {
		Company *School `json:"company"`
	}
	if err := c.do(ctx, "getCompanyById", schoolByIDQuery, map[string]any{"id": id}, &out); err != nil {
		return nil, err
	}
	if out.Company == nil {
		return nil, ErrNoSchool
	}
	return out.Company, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// SlugCandidates turns what a parent typed (a portal link, a slug, or the
// school's name) into slugs to try, best first.
func SlugCandidates(input string) []string {
	s := strings.TrimSpace(input)
	if s == "" {
		return nil
	}
	var out []string
	add := func(v string) {
		v = strings.Trim(v, "-")
		for _, o := range out {
			if o == v {
				return
			}
		}
		if v != "" {
			out = append(out, v)
		}
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" || strings.Contains(s, "enrollsy.com/") {
		if u == nil || u.Host == "" {
			u, _ = url.Parse("https://" + s)
		}
		if u != nil {
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			// Links look like /sign-in/<slug>, /portal/<slug>/activities or /<slug>.
			for i, p := range parts {
				switch p {
				case "sign-in", "portal", "p", "enroll", "parent-portal":
					if i+1 < len(parts) {
						add(parts[i+1])
					}
				}
			}
			if len(parts) > 0 {
				add(parts[0])
			}
			return out
		}
	}
	lower := strings.ToLower(s)
	add(nonSlug.ReplaceAllString(lower, "-"))
	// Also try with apostrophes dropped rather than turned into hyphens
	// ("Kids' Corner" -> "kids-corner").
	add(nonSlug.ReplaceAllString(strings.ReplaceAll(lower, "'", ""), "-"))
	return out
}
