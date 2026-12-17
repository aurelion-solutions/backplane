// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

const (
	maxTitle       = 200
	maxDescription = 10_000
	maxKey         = 200
	maxNote        = 2000
	// maxObjects is the most objects one incident touches.
	maxObjects = 100
)

// OpenPayload is the body of POST /incidents. Team and Assignee are ids:
// the platform's, or the outside system's when it keeps the incidents.
type OpenPayload struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Team        string   `json:"team"`
	Assignee    string   `json:"assignee"`
	Objects     []Object `json:"objects"`
	Key         string   `json:"key"`
	By          string   `json:"by"`
}

// Given is a field of a patch: Set when it was sent, its Value empty for
// null.
type Given struct {
	Set   bool
	Value string
}

// UnmarshalJSON is called only for a field that was sent.
func (g *Given) UnmarshalJSON(raw []byte) error {
	g.Set = true
	return json.Unmarshal(raw, &g.Value)
}

// PatchPayload is the body of PATCH /incidents/{number}; what is absent
// stays, and a null team or assignee takes them off.
type PatchPayload struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	// DescriptionWas is the text the person changed: the change is refused
	// when an outside system has another by now.
	DescriptionWas *string `json:"description_was"`
	Team           Given   `json:"team"`
	Assignee       Given   `json:"assignee"`
	By             string  `json:"by"`
}

// MovePayload is the body of POST /incidents/{number}/moves: one of the
// ways GET /incidents/{number}/ways gave, and what it asks, by key.
type MovePayload struct {
	Way  string            `json:"way"`
	Told map[string]string `json:"told"`
	By   string            `json:"by"`
}

// ObjectsPayload is the body of POST /incidents/{number}/objects: objects
// added — or, when it touches one already, its note said anew — and ids
// taken off.
type ObjectsPayload struct {
	Add    []Object `json:"add"`
	Remove []string `json:"remove"`
	By     string   `json:"by"`
}

// GraphPayload is the body of POST /incident-stages.
type GraphPayload struct {
	Start  string  `json:"start"`
	Stages []Stage `json:"stages"`
	By     string  `json:"by"`
}

// Filter narrows List, the newest first. The zero value is everything.
type Filter struct {
	Product string
	// Key keeps those of one key, Under those whose key starts with it and
	// a colon.
	Key   string
	Under string
	// After starts the page after the incident of this number.
	After string
	Limit int
}

// View is an incident as the API tells it.
type View struct {
	Number      string       `json:"number"`
	URL         string       `json:"url,omitempty"`
	Product     string       `json:"product"`
	Key         string       `json:"key,omitempty"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Stage       string       `json:"stage"`
	Closed      bool         `json:"closed"`
	Graph       int          `json:"graph,omitempty"`
	Team        *itsm.Group  `json:"team"`
	Assignee    *itsm.Person `json:"assignee"`
	Objects     []Object     `json:"objects"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

func view(i *Incident) View {
	v := View{
		Number: i.Number, URL: i.URL, Product: i.Product, Key: i.Key,
		Title: i.Title, Description: i.Description, Stage: i.Stage, Closed: i.Closed, Graph: i.Graph,
		Team: i.team(), Assignee: i.assignee(), Objects: i.Objects,
		CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt,
	}
	if v.Objects == nil {
		v.Objects = []Object{}
	}
	return v
}

// ListResponse is the GET /incidents envelope. Next is the number the next
// page starts after, empty on the last one.
type ListResponse struct {
	Items []View `json:"items"`
	Total int    `json:"total"`
	Next  string `json:"next,omitempty"`
}

// Tally is how many incidents are open, and how many of those nobody has.
type Tally struct {
	Open       int `json:"open"`
	Unassigned int `json:"unassigned"`
}

// History is everything that befell an incident, the first first.
type History struct {
	Moves []Move `json:"moves"`
	Edits []Edit `json:"edits"`
}

// Keeper is who keeps the incidents: the outside system by name, empty for
// the backplane itself, and whether an incident there is put to a team.
type Keeper struct {
	System     string `json:"system,omitempty"`
	TakesTeams bool   `json:"takes_teams"`
}

func cleanTitle(title *string) error {
	*title = strings.TrimSpace(*title)
	if *title == "" || utf8.RuneCountInString(*title) > maxTitle {
		return fault(ErrInvalid, "a title is 1 to %d characters", maxTitle)
	}
	return nil
}

func cleanDescription(text *string) error {
	*text = strings.TrimSpace(*text)
	if utf8.RuneCountInString(*text) > maxDescription {
		return fault(ErrInvalid, "a description is at most %d characters", maxDescription)
	}
	return nil
}

func cleanKey(key *string) error {
	*key = strings.TrimSpace(*key)
	if utf8.RuneCountInString(*key) > maxKey {
		return fault(ErrInvalid, "a key is at most %d characters", maxKey)
	}
	return nil
}

// withObjects is had with these added, or their notes said anew, and those
// taken off, by id.
func withObjects(had, add []Object, remove []string) ([]Object, error) {
	now := make([]Object, 0, len(had)+len(add))
	for _, o := range had {
		if !slices.Contains(remove, o.ID) {
			now = append(now, Object{ID: o.ID, Note: o.Note})
		}
	}
	for _, o := range add {
		if o.ID == "" || utf8.RuneCountInString(o.Note) > maxNote {
			return nil, fault(ErrInvalid, "an object has an id, and a note of at most %d characters", maxNote)
		}
		if n := slices.IndexFunc(now, func(h Object) bool { return h.ID == o.ID }); n >= 0 {
			now[n].Note = o.Note
		} else {
			now = append(now, Object{ID: o.ID, Note: o.Note})
		}
	}
	if len(now) > maxObjects {
		return nil, fault(ErrInvalid, "an incident touches %d objects at most", maxObjects)
	}
	slices.SortFunc(now, func(a, b Object) int { return strings.Compare(a.ID, b.ID) })
	return now, nil
}
