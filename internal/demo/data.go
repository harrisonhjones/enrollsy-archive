// Package demo is a made-up Enrollsy school served from inside the app, for
// demos and screenshots. Everything in it is invented: the school, the
// families, the teachers, the posts and the pictures (drawn by image.go).
package demo

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"sort"
	"sync"
	"time"
)

// The demo school. Any school link or name finds it, and any email with any
// password signs in.
const (
	SchoolID   = "cdemoschool00000000000001"
	SchoolName = "Sunny Hill Learning Center"
	SchoolSlug = "sunny-hill-demo"
	TimeZone   = "America/Chicago"
	ParentID   = "cdemoparent00000000000001"
)

type person struct{ First, Last string }

type kid struct {
	EnrollmentID, First, Last, Class string
	Teacher                          person
	Infant                           bool
}

var kids = []kid{
	{"cdemoenroll0000000000olive", "Olive", "Parker", "Bumblebees (Toddlers)", person{"Maria", "Rivera"}, false},
	{"cdemoenroll00000000000theo", "Theo", "Parker", "Owls (Pre-K)", person{"David", "Chen"}, false},
	{"cdemoenroll00000000000june", "June", "Parker", "Ladybugs (Infants)", person{"Priya", "Patel"}, true},
}

type field struct{ Label, Value string }

type post struct {
	ID      string
	At      time.Time
	Type    string // IMAGE, NOTE, CUSTOM, CHECK_IN, CHECK_OUT
	Comment string
	Key     string // file key, for IMAGE
	Label   string // CUSTOM definition label
	Fields  []field
	By      person
	Class   string
}

var captions = []string{
	"Painting with watercolors", "Building the tallest tower yet", "Story time on the rug",
	"Playing in the sandbox", "Planting sunflower seeds", "Music and movement",
	"Sensory bin fun", "Outdoor play", "Puzzle champion!", "Leaf collecting walk",
	"Playdough creations", "Dress-up corner", "Bubbles!", "Reading with friends",
	"Water table splash", "Chalk drawings on the patio", "Block city", "Finger painting",
	"Sink or float? Science time", "", "", "",
}

var notes = []string{
	"Had a great day today! Shared toys with friends during free play.",
	"Reminder: please send an extra set of clothes, including socks.",
	"Loved our nature walk and found three different kinds of leaves.",
	"Practiced counting to ten with the counting bears today.",
	"Picture day is next Friday. Smiles ready!",
	"Was a big helper at clean-up time today.",
	"Tried a new snack (apple slices with cinnamon) and asked for more!",
}

// store holds every child's posts, newest first, and adds new ones when the
// app checks again, so "check for new posts" and notifications can be shown.
type store struct {
	mu     sync.Mutex
	posts  map[string][]post // by enrollment ID
	checks map[string]int    // first-page requests per enrollment
	rng    *rand.Rand
	loc    *time.Location
}

func newStore(now time.Time) *store {
	loc, err := time.LoadLocation(TimeZone)
	if err != nil {
		loc = time.UTC
	}
	s := &store{posts: map[string][]post{}, checks: map[string]int{}, rng: rand.New(rand.NewPCG(7, 11)), loc: loc}
	for _, k := range kids {
		s.posts[k.EnrollmentID] = s.history(k, now.In(loc), 90)
	}
	return s
}

// id is made from the post itself, so the same post keeps its ID on every
// run and on any day the demo is started.
func id(enrollmentID string, p post) string {
	h := fnv.New64a()
	fmt.Fprint(h, enrollmentID, p.At.Unix(), p.Type, p.Label, p.Key, p.Comment)
	return fmt.Sprintf("cdemopost%016x", h.Sum64())
}

// dayRand gives each child's day its own fixed randomness, so a day looks
// the same whenever the demo runs.
func dayRand(k kid, d time.Time) *rand.Rand {
	h := fnv.New64a()
	fmt.Fprint(h, k.EnrollmentID, d.Format("2006-01-02"))
	return rand.New(rand.NewPCG(h.Sum64(), 0x5eed))
}

// at is a time on day d between h1:m1 and h2:m2, in the school's zone.
func (s *store) at(d time.Time, h1, m1, h2, m2 int) time.Time {
	a, b := h1*60+m1, h2*60+m2
	m := a + s.rng.IntN(b-a+1)
	return time.Date(d.Year(), d.Month(), d.Day(), m/60, m%60, s.rng.IntN(60), 0, s.loc)
}

func clock(t time.Time) string { return t.Format("3:04 PM") }

// history makes `days` days of posts up to now: school days only.
func (s *store) history(k kid, now time.Time, days int) []post {
	var out []post
	add := func(p post) {
		if p.At.After(now) {
			return
		}
		p.ID, p.Class = id(k.EnrollmentID, p), k.Class
		if p.By == (person{}) {
			p.By = k.Teacher
		}
		out = append(out, p)
	}
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, s.loc).AddDate(0, 0, -days)
	for d := start; !d.After(now); d = d.AddDate(0, 0, 1) {
		s.rng = dayRand(k, d)
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday || s.rng.IntN(20) == 0 {
			continue // weekends, and the odd day off
		}
		add(post{At: s.at(d, 7, 40, 8, 35), Type: "CHECK_IN"})
		for range s.rng.IntN(3) + boolInt(s.rng.IntN(3) == 0) {
			add(s.photo(k, s.at(d, 9, 15, 15, 45)))
		}
		lunch := s.at(d, 11, 15, 11, 50)
		add(post{At: lunch, Type: "CUSTOM", Label: "Meal", Fields: []field{
			{"Meal", "Lunch"}, {"Amount", pick(s.rng, "All", "Most", "Most", "Some")}}})
		napStart := s.at(d, 12, 20, 13, 5)
		napEnd := napStart.Add(time.Duration(60+s.rng.IntN(70)) * time.Minute)
		add(post{At: napEnd, Type: "CUSTOM", Label: "Nap", Fields: []field{
			{"Start", clock(napStart)}, {"End", clock(napEnd)}}})
		if k.Infant {
			for _, h := range []int{9, 13, 15} {
				t := s.at(d, h, 0, h, 50)
				add(post{At: t, Type: "CUSTOM", Label: "Diaper", Fields: []field{
					{"Type", pick(s.rng, "Wet", "Wet", "BM", "Dry")}}})
			}
			add(post{At: s.at(d, 10, 0, 10, 30), Type: "CUSTOM", Label: "Bottle", Fields: []field{
				{"Ounces", pick(s.rng, "4", "5", "6")}}})
		}
		if s.rng.IntN(6) == 0 {
			add(post{At: s.at(d, 14, 0, 16, 0), Type: "NOTE", Comment: notes[s.rng.IntN(len(notes))]})
		}
		add(post{At: s.at(d, 16, 20, 17, 40), Type: "CHECK_OUT"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func (s *store) photo(k kid, at time.Time) post {
	p := post{At: at, Type: "IMAGE", Comment: captions[s.rng.IntN(len(captions))]}
	p.Key = fmt.Sprintf("demo/%s/%d_%04x.jpg", k.First, at.Unix(), s.rng.IntN(0xffff))
	return p
}

// page returns up to n posts after the cursor. Every check after the first
// finds one or two new photos, as if the teacher just posted them.
func (s *store) page(enrollmentID, after string, n int, now time.Time) ([]post, bool, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var k *kid
	for i := range kids {
		if kids[i].EnrollmentID == enrollmentID {
			k = &kids[i]
		}
	}
	if k == nil {
		return nil, false, ""
	}
	if after == "" {
		s.checks[enrollmentID]++
		if s.checks[enrollmentID] > 1 {
			var fresh []post
			for i := range 1 + s.rng.IntN(2) {
				p := s.photo(*k, now.Add(-time.Duration(i+1)*time.Minute).In(s.loc))
				p.Class, p.By = k.Class, k.Teacher
				p.ID = id(k.EnrollmentID, p)
				fresh = append(fresh, p)
			}
			s.posts[enrollmentID] = append(fresh, s.posts[enrollmentID]...)
		}
	}
	all := s.posts[enrollmentID]
	start := 0
	fmt.Sscan(after, &start)
	if start > len(all) {
		start = len(all)
	}
	end := min(start+n, len(all))
	return all[start:end], end < len(all), fmt.Sprint(end)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func pick(r *rand.Rand, opts ...string) string { return opts[r.IntN(len(opts))] }
