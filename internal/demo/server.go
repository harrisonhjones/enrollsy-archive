package demo

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Server is the fake Enrollsy API: GraphQL at URL+"/" and files at
// URL+"/file/". It answers only on this computer (127.0.0.1).
type Server struct {
	URL   string
	store *store
	now   func() time.Time
}

// Start serves the demo school on a free local port until the app exits.
func Start() (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("demo server: %w", err)
	}
	s := New(time.Now)
	s.URL = "http://" + ln.Addr().String()
	go func() { _ = http.Serve(ln, s) }()
	return s, nil
}

// New makes a server without listening (tests use httptest).
func New(now func() time.Time) *Server {
	return &Server{store: newStore(now()), now: now}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if key, ok := strings.CutPrefix(r.URL.EscapedPath(), "/file/"); ok {
		k, err := url.PathUnescape(key)
		if err != nil || !strings.HasPrefix(k, "demo/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(Picture(k))
		return
	}
	var req struct {
		OperationName string         `json:"operationName"`
		Variables     map[string]any `json:"variables"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	reply := func(data any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}
	fail := func(msg string) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": msg}}})
	}
	switch req.OperationName {
	case "getCompanyBySlug", "getCompanyById":
		reply(map[string]any{"company": map[string]any{
			"id": SchoolID, "name": SchoolName, "slug": SchoolSlug, "timeZone": TimeZone, "logoUrl": LogoDataURL(),
		}})
	case "AuthenticateParentAccount":
		if pw, _ := req.Variables["password"].(string); pw == "" {
			fail("Invalid email or password")
			return
		}
		reply(map[string]any{"authenticateParentAccount": map[string]any{
			"id": nil, "token": token(s.now().Add(14 * 24 * time.Hour)),
			"parentAccount": map[string]any{"id": ParentID}, "parentAccountAccesses": []any{},
		}})
	case "getParentPortalAccountEnrollees":
		var ens []any
		for _, k := range kids {
			ens = append(ens, map[string]any{"id": "e-" + k.First, "enrollments": []any{
				map[string]any{"id": k.EnrollmentID, "firstName": k.First, "lastName": k.Last}}})
		}
		reply(map[string]any{"parentAccounts": []any{map[string]any{"id": ParentID, "enrollees": ens}}})
	case "getActivitiesAsParentAccount":
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		where, _ := req.Variables["activityWhereInput"].(map[string]any)
		en, _ := where["enrollment"].(map[string]any)
		id, _ := en["id"].(string)
		after, _ := req.Variables["after"].(string)
		first := 25
		if f, ok := req.Variables["first"].(float64); ok && f > 0 {
			first = int(f)
		}
		posts, more, cursor := s.store.page(id, after, first, s.now())
		edges := make([]any, 0, len(posts))
		for _, p := range posts {
			edges = append(edges, map[string]any{"node": node(p, id), "__typename": "ActivityEdge"})
		}
		reply(map[string]any{"activitiesConnection": map[string]any{
			"edges":    edges,
			"pageInfo": map[string]any{"hasNextPage": more, "endCursor": cursor},
		}})
	default:
		fail("the demo server doesn't know " + req.OperationName)
	}
}

// node is a post in the shape Enrollsy's timeline query returns.
func node(p post, enrollmentID string) map[string]any {
	by := map[string]any{"id": "cdemoteacher" + strings.ToLower(p.By.First), "firstName": p.By.First, "lastName": p.By.Last}
	n := map[string]any{
		"id": p.ID, "deletedAt": nil, "visibleCreatedAt": p.At.UTC().Format(time.RFC3339),
		"publicComment": p.Comment, "type": p.Type, "file": nil, "definition": nil,
		"director": by, "createdByDirector": by, "enrollment": map[string]any{"id": enrollmentID},
		"class": map[string]any{"id": "cdemoclass", "name": p.Class}, "customFormInstances": []any{},
		"__typename": "Activity",
	}
	if p.Key != "" {
		n["file"] = map[string]any{"id": "f" + p.ID, "key": p.Key}
	}
	if p.Type == "CUSTOM" {
		var defs, vals []any
		for i, f := range p.Fields {
			fid := fmt.Sprintf("cdemofield%s%d", strings.ToLower(p.Label), i)
			defs = append(defs, map[string]any{"id": fid, "label": f.Label, "children": []any{}})
			v, _ := json.Marshal(f.Value)
			vals = append(vals, map[string]any{"id": fid + p.ID, "value": json.RawMessage(v), "files": []any{},
				"customField": map[string]any{"id": fid}})
		}
		n["definition"] = map[string]any{"id": "cdemodef" + strings.ToLower(p.Label), "label": p.Label,
			"customForms": []any{map[string]any{"id": "form", "customFields": defs}}}
		n["customFormInstances"] = []any{map[string]any{"id": "inst" + p.ID, "customFieldInstances": vals}}
	}
	return n
}

// token is a JWT-shaped string the app can read the expiry from.
func token(exp time.Time) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(fmt.Sprintf(`{"exp":%d,"demo":true}`, exp.Unix()))) + ".demo"
}
