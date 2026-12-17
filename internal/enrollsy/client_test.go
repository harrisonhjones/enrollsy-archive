package enrollsy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// All IDs and names here are made up.

func fakeJWT(exp int64) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(fmt.Sprintf(`{"exp":%d}`, exp))) + ".sig"
}

func testClient(srv *httptest.Server, token string) *Client {
	c := New(token)
	c.GraphQL = srv.URL + "/"
	c.Files = srv.URL + "/file/"
	c.Sleep = func(time.Duration) {}
	return c
}

func TestQuoteKey(t *testing.T) {
	got := QuoteKey("company/abc 1/photo:x+y.JPG")
	want := "company%2Fabc%201%2Fphoto%3Ax%2By.JPG"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestExpiry(t *testing.T) {
	exp, err := Expiry(fakeJWT(1_900_000_000))
	if err != nil || exp.Unix() != 1_900_000_000 {
		t.Fatalf("got %v, %v", exp, err)
	}
	if _, err := Expiry("garbage"); err == nil {
		t.Fatal("want error")
	}
}

func TestLoginAndActivities(t *testing.T) {
	tok := fakeJWT(time.Now().Add(14 * 24 * time.Hour).Unix())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OperationName string         `json:"operationName"`
			Variables     map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.OperationName {
		case "AuthenticateParentAccount":
			if r.Header.Get("authorization") != "" {
				t.Error("login sent a token")
			}
			if req.Variables["password"] != "pw" {
				fmt.Fprint(w, `{"errors":[{"message":"Invalid credentials"}]}`)
				return
			}
			if req.Variables["email"] == "owner@example.com" {
				fmt.Fprintf(w, `{"data":{"authenticateParentAccount":{"id":null,"token":%q,"parentAccount":{"id":"own1"},"parentAccountAccesses":[]}}}`, tok)
				return
			}
			// A secondary login (for example a spouse's) has no account of its own.
			fmt.Fprintf(w, `{"data":{"authenticateParentAccount":{"id":null,"token":%q,"parentAccount":null,"parentAccountAccesses":[{"id":"acc1","accessFromParentAccount":{"id":"parent1"}}]}}}`, tok)
		case "getActivitiesAsParentAccount":
			if r.Header.Get("authorization") != "Bearer "+tok {
				w.WriteHeader(401)
				return
			}
			if req.Variables["after"] == nil {
				fmt.Fprint(w, `{"data":{"activitiesConnection":{"edges":[{"node":{"id":"a1"}},{"node":{"id":"a2"}}],"pageInfo":{"hasNextPage":true,"endCursor":"c2"}}}}`)
			} else {
				fmt.Fprint(w, `{"data":{"activitiesConnection":{"edges":[],"pageInfo":{"hasNextPage":false,"endCursor":null}}}}`)
			}
		default:
			t.Errorf("unexpected op %q", req.OperationName)
		}
	}))
	defer srv.Close()
	ctx := context.Background()

	c := testClient(srv, "")
	if _, _, err := c.Login(ctx, "co1", "a@example.com", "wrong"); !errors.Is(err, ErrAuth) {
		t.Fatalf("bad password: got %v, want ErrAuth", err)
	}
	pid, got, err := c.Login(ctx, "co1", "a@example.com", "pw")
	if err != nil || pid != "parent1" || got != tok || c.Token != tok {
		t.Fatalf("secondary login: %q %v", pid, err)
	}
	if pid, _, err := c.Login(ctx, "co1", "owner@example.com", "pw"); err != nil || pid != "own1" {
		t.Fatalf("owner login: %q %v", pid, err)
	}
	p, err := c.Activities(ctx, "co1", "en1", "")
	if err != nil || len(p.Nodes) != 2 || !p.HasNextPage || p.EndCursor != "c2" {
		t.Fatalf("page 1: %+v %v", p, err)
	}
	p, err = c.Activities(ctx, "co1", "en1", "c2")
	if err != nil || len(p.Nodes) != 0 || p.HasNextPage {
		t.Fatalf("page 2: %+v %v", p, err)
	}
	c.Token = "stale"
	if _, err := c.Activities(ctx, "co1", "en1", ""); !errors.Is(err, ErrAuth) {
		t.Fatalf("401: got %v", err)
	}
}

func TestDownload(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		io.WriteString(w, "JPEGDATA")
	}))
	defer srv.Close()
	c := testClient(srv, "")
	dest := filepath.Join(t.TempDir(), "x.jpg")
	when := time.Date(2025, 3, 4, 9, 30, 0, 0, time.UTC)
	did, err := c.Download(context.Background(), "co/a b.jpg", dest, when)
	if err != nil || !did {
		t.Fatal(did, err)
	}
	if gotPath != "/file/co%2Fa%20b.jpg" {
		t.Errorf("path %q", gotPath)
	}
	st, _ := os.Stat(dest)
	if !st.ModTime().Equal(when) {
		t.Errorf("mtime %v", st.ModTime())
	}
	if did, _ := c.Download(context.Background(), "co/a b.jpg", dest, when); did {
		t.Error("downloaded an existing file again")
	}
}

func TestIsAuthMessage(t *testing.T) {
	for msg, want := range map[string]bool{
		"Unauthorized request": true,
		"Invalid credentials":  true,
		`Cannot query field "x" on type "AuthenticateParentAccountPayload".`: false,
		"Something broke": false,
	} {
		if got := isAuthMessage([]gqlError{{Message: msg}}); got != want {
			t.Errorf("%q: got %v", msg, got)
		}
	}
}

func TestLoginServerErrorIsNotAuthError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprint(w, "upstream trouble")
	}))
	defer srv.Close()
	_, _, err := testClient(srv, "").Login(context.Background(), "co1", "a@example.com", "pw")
	if err == nil || errors.Is(err, ErrAuth) {
		t.Fatalf("want a plain error, got %v", err)
	}
	// A rejected password still is an auth error.
	rejected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"errors":[{"message":"Invalid credentials"}]}`)
	}))
	defer rejected.Close()
	if _, _, err := testClient(rejected, "").Login(context.Background(), "co1", "a@example.com", "bad"); !errors.Is(err, ErrAuth) {
		t.Fatalf("want ErrAuth, got %v", err)
	}
}
