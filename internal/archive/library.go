package archive

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Post categories shown in the app.
const (
	CatPhoto    = "photo"
	CatVideo    = "video"
	CatNote     = "note"
	CatActivity = "activity" // daily reports, check-ins and the rest
)

var videoExts = map[string]bool{".mp4": true, ".mov": true, ".m4v": true, ".webm": true, ".avi": true, ".3gp": true}

// Media is one file of a post, as a slash path relative to the archive root.
type Media struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"` // image, video or file
}

// PostSummary is what the app shows for a post.
type PostSummary struct {
	ID       string   `json:"id"`
	Time     string   `json:"time"` // RFC 3339 in the archive's time zone
	Type     string   `json:"type"`
	Category string   `json:"category"`
	Label    string   `json:"label"`
	Comment  string   `json:"comment,omitempty"`
	By       string   `json:"by,omitempty"`
	Class    string   `json:"class,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	Media    []Media  `json:"media,omitempty"`
}

// Stats counts a child's archived posts.
type Stats struct {
	Total      int    `json:"total"`
	Photos     int    `json:"photos"` // photo files
	Videos     int    `json:"videos"` // video files
	Notes      int    `json:"notes"`
	Activities int    `json:"activities"`
	Newest     string `json:"newest,omitempty"` // RFC 3339
	Oldest     string `json:"oldest,omitempty"`
}

// IsPhotoOrVideo reports whether an extension (with dot) is a photo or video.
func IsPhotoOrVideo(ext string) bool { return imageExts[ext] || videoExts[ext] }

// IsVideo reports whether an extension (with dot) is a video.
func IsVideo(ext string) bool { return videoExts[ext] }

// Category maps a post type to an app category.
func Category(typ string) string {
	switch typ {
	case "IMAGE":
		return CatPhoto
	case "VIDEO":
		return CatVideo
	case "NOTE":
		return CatNote
	}
	return CatActivity
}

// Summaries lists a child's archived posts, newest first. Attachments whose
// file isn't on disk (the server had none) are left out.
func (ar *Archive) Summaries(child string) ([]PostSummary, error) {
	posts, err := ar.Posts(child)
	if err != nil {
		return nil, err
	}
	out := make([]PostSummary, 0, len(posts))
	for _, e := range posts {
		a := e.a
		s := PostSummary{
			ID:       a.ID,
			Time:     a.Time(ar.Loc).Format(time.RFC3339),
			Type:     a.Type,
			Category: Category(a.Type),
			Label:    a.Label(),
			Comment:  strings.TrimSpace(a.PublicComment),
			Fields:   a.CustomFieldLines(),
		}
		if who := a.Author(); who != nil {
			s.By = strings.Join(nonEmpty(who.FirstName, who.LastName), " ")
		}
		if a.Class != nil {
			s.Class = a.Class.Name
		}
		month := filepath.Base(filepath.Dir(e.path))
		dir := filepath.Join(ar.ChildDir(child), month)
		stem := strings.TrimSuffix(filepath.Base(e.path), ".json")
		for _, f := range a.Files() {
			name := stem + f.Suffix + Ext(f.Key)
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				continue
			}
			kind := "file"
			switch {
			case imageExts[Ext(f.Key)]:
				kind = "image"
			case videoExts[Ext(f.Key)]:
				kind = "video"
			}
			s.Media = append(s.Media, Media{Path: path.Join(child, month, name), Name: name, Kind: kind})
		}
		out = append(out, s)
	}
	return out, nil
}

// StatsOf counts summaries.
func StatsOf(posts []PostSummary) Stats {
	st := Stats{Total: len(posts)}
	for _, p := range posts {
		for _, m := range p.Media {
			switch m.Kind {
			case "image":
				st.Photos++
			case "video":
				st.Videos++
			}
		}
		switch p.Category {
		case CatNote:
			st.Notes++
		case CatActivity:
			st.Activities++
		}
	}
	if len(posts) > 0 {
		st.Newest = posts[0].Time
		st.Oldest = posts[len(posts)-1].Time
	}
	return st
}
