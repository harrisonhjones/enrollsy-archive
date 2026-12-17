// Package archive writes the on-disk archive, in the same layout as the Python
// prototype so existing archives carry over:
//
//	<root>/<Child>/<YYYY-MM>/<YYYY-MM-DD_HHMMSS>_<type>_<id8>.<ext|json>
//	<root>/<Child>/timeline.md
//	<root>/new-items.log
package archive

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Person is a teacher (director).
type Person struct {
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

// FileRef is a stored file.
type FileRef struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

type CustomField struct {
	ID       string        `json:"id"`
	Label    string        `json:"label"`
	Children []CustomField `json:"children"`
}

// Activity is the part of a timeline post this package reads. The archive
// stores the full raw JSON alongside.
type Activity struct {
	ID               string   `json:"id"`
	VisibleCreatedAt string   `json:"visibleCreatedAt"`
	Type             string   `json:"type"`
	PublicComment    string   `json:"publicComment"`
	File             *FileRef `json:"file"`
	Definition       *struct {
		Label       string `json:"label"`
		CustomForms []struct {
			CustomFields []CustomField `json:"customFields"`
		} `json:"customForms"`
	} `json:"definition"`
	Director          *Person `json:"director"`
	CreatedByDirector *Person `json:"createdByDirector"`
	Class             *struct {
		Name string `json:"name"`
	} `json:"class"`
	CustomFormInstances []struct {
		CustomFieldInstances []struct {
			Value       json.RawMessage `json:"value"`
			Files       []FileRef       `json:"files"`
			CustomField struct {
				ID string `json:"id"`
			} `json:"customField"`
		} `json:"customFieldInstances"`
	} `json:"customFormInstances"`
}

// Parse decodes the fields this package needs.
func Parse(raw []byte) (*Activity, error) {
	var a Activity
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, err
	}
	if a.ID == "" || a.VisibleCreatedAt == "" || a.Type == "" {
		return nil, fmt.Errorf("activity is missing id, visibleCreatedAt or type")
	}
	return &a, nil
}

// Time is the post time in loc.
func (a *Activity) Time(loc *time.Location) time.Time {
	t, err := time.Parse(time.RFC3339Nano, a.VisibleCreatedAt)
	if err != nil {
		return time.Time{}
	}
	return t.In(loc)
}

// BaseName is "<YYYY-MM-DD_HHMMSS>_<type>_<last 8 of id>".
func (a *Activity) BaseName(loc *time.Location) string {
	id := a.ID
	if len(id) > 8 {
		id = id[len(id)-8:]
	}
	return fmt.Sprintf("%s_%s_%s", a.Time(loc).Format("2006-01-02_150405"), strings.ToLower(a.Type), id)
}

// Label is the post's display label: the definition label, or the type in
// Python str.title() form (CHECK_IN -> Check_In).
func (a *Activity) Label() string {
	if a.Definition != nil && a.Definition.Label != "" {
		return a.Definition.Label
	}
	return pyTitle(a.Type)
}

func pyTitle(s string) string {
	var b strings.Builder
	prevLetter := false
	for _, r := range s {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		switch {
		case isLetter && !prevLetter:
			b.WriteString(strings.ToUpper(string(r)))
		case isLetter:
			b.WriteString(strings.ToLower(string(r)))
		default:
			b.WriteRune(r)
		}
		prevLetter = isLetter
	}
	return b.String()
}

// AttachedFile is one file of a post and the suffix its local name gets.
type AttachedFile struct {
	Key    string
	Suffix string // "" for the main file, "_<last 6 of file id>" for form files
}

// Files lists every file attached to the post.
func (a *Activity) Files() []AttachedFile {
	var out []AttachedFile
	if a.File != nil && a.File.Key != "" {
		out = append(out, AttachedFile{Key: a.File.Key})
	}
	for _, fi := range a.CustomFormInstances {
		for _, ci := range fi.CustomFieldInstances {
			for _, f := range ci.Files {
				id := f.ID
				if len(id) > 6 {
					id = id[len(id)-6:]
				}
				out = append(out, AttachedFile{Key: f.Key, Suffix: "_" + id})
			}
		}
	}
	return out
}

// Ext is the lower-case extension (with dot) of the key's last path part.
func Ext(key string) string {
	name := key[strings.LastIndex(key, "/")+1:]
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return ""
	}
	return "." + strings.ToLower(name[i+1:])
}

// CustomFieldLines renders filled-in form fields as "- Label: value".
func (a *Activity) CustomFieldLines() []string {
	labels := map[string]string{}
	if a.Definition != nil {
		for _, form := range a.Definition.CustomForms {
			stack := append([]CustomField(nil), form.CustomFields...)
			for len(stack) > 0 {
				cf := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				labels[cf.ID] = cf.Label
				stack = append(stack, cf.Children...)
			}
		}
	}
	var lines []string
	for _, fi := range a.CustomFormInstances {
		for _, ci := range fi.CustomFieldInstances {
			v := valueText(ci.Value)
			if v == "" {
				continue
			}
			label, ok := labels[ci.CustomField.ID]
			if !ok {
				label = "Field"
			}
			lines = append(lines, fmt.Sprintf("- %s: %s", label, v))
		}
	}
	return lines
}

// valueText renders a field value; "" means empty (null, "", [] or {}).
func valueText(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", `""`, "[]", "{}":
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var buf bytes.Buffer
	if json.Compact(&buf, raw) == nil {
		return buf.String()
	}
	return s
}
