// Package fixture implements a read-only verifier for published security-drill
// receipts. A receipt may disclose only action labels: workstation, role and
// event identity are hidden, droppable synthetic records may be compressed, and
// two events may be re-stated in either order only when no fixed ordering and no
// anchor barrier separates them.
package fixture

import (
	"encoding/json"
	"fmt"
)

// Event is one record of the complete (non-public) handling history.
type Event struct {
	// ID is optional and defaults to e0, e1, ... It never appears in a receipt.
	ID string `json:"id,omitempty"`
	// Action is the only thing a published receipt is allowed to disclose.
	Action string `json:"action"`
	// Role and Station identify who/where acted. They must never leak into a
	// receipt and are kept here so that same-label/different-role events stay
	// distinguishable inside the verifier.
	Role    string `json:"role,omitempty"`
	Station string `json:"station,omitempty"`
	// Batch groups the synthetic records produced by one handling pass.
	Batch string `json:"batch,omitempty"`
	// Synthetic records are the "多条合成记录": consecutive kept synthetic
	// records with the same action inside one batch compress to one token.
	Synthetic bool `json:"synthetic,omitempty"`
	// Anchor marks a protected state-change point explicitly. When false an
	// event is still an anchor if its action equals Policy.AnchorLabel.
	Anchor bool `json:"anchor,omitempty"`
}

// IsAnchor reports whether the event points at a protected state change.
func (e Event) IsAnchor(anchorLabel string) bool {
	return e.Anchor || e.Action == anchorLabel
}

// LocalRule is a batch-scoped retention override. Required=true flips an
// otherwise droppable action to mandatory inside exactly that batch.
type LocalRule struct {
	Batch    string `json:"batch"`
	Action   string `json:"action"`
	Required bool   `json:"required"`
}

// Policy declares what may be hidden and what the drill planned.
type Policy struct {
	// AnchorLabel is the action label that denotes an anchor. Defaults to
	// "anchor" when empty.
	AnchorLabel string `json:"anchorLabel,omitempty"`
	// Droppable lists action labels whose records may be omitted from the
	// receipt (subject to LocalRules). Anchor labels are never droppable.
	Droppable []string `json:"droppable,omitempty"`
	// BatchPlan maps a batch id to the exact number of events the drill
	// planned for it. A zero entry is a planned empty batch: any event in
	// that batch makes the history illegal.
	BatchPlan map[string]int `json:"batchPlan,omitempty"`
	// LocalRules are batch-scoped retention overrides applied after Droppable.
	LocalRules []LocalRule `json:"localRules,omitempty"`
}

// AnchorName returns the effective anchor label.
func (p Policy) AnchorName() string {
	if p.AnchorLabel == "" {
		return "anchor"
	}
	return p.AnchorLabel
}

// DroppableAction reports whether a record of action in batch may be omitted.
func (p Policy) DroppableAction(batch, action string) bool {
	if action == p.AnchorName() {
		return false
	}
	for _, r := range p.LocalRules {
		if r.Batch == batch && r.Action == action && r.Required {
			return false
		}
	}
	for _, a := range p.Droppable {
		if a == action {
			return true
		}
	}
	return false
}

// Case is one verification question: is Public a legal receipt of Events?
type Case struct {
	ID     string  `json:"id,omitempty"`
	Events []Event `json:"events"`
	// Fixed gives mandatory predecessor pairs as event indices [before, after].
	Fixed [][2]int `json:"fixed,omitempty"`
	// Policy carries the retention and planning rules of the drill.
	Policy Policy `json:"policy,omitempty"`
	// Public is the published token sequence (action labels only).
	Public []string `json:"public"`
}

type rawPolicy struct {
	AnchorLabel string         `json:"anchorLabel"`
	Droppable   []string       `json:"droppable"`
	BatchPlan   map[string]int `json:"batchPlan"`
	LocalRules  []LocalRule    `json:"localRules"`
}

type rawCase struct {
	ID         string            `json:"id"`
	Actions    []string          `json:"actions"`
	Projection []string          `json:"projection"`
	Fixed      [][2]int          `json:"fixed"`
	Events     []json.RawMessage `json:"events"`
	Public     []string          `json:"public"`
	Policy     *rawPolicy        `json:"policy"`
}

// UnmarshalJSON accepts both the minimal fixture.json shape (actions /
// projection / fixed) and the extended shape (typed events, policy, public).
func (c *Case) UnmarshalJSON(data []byte) error {
	var raw rawCase
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*c = Case{ID: raw.ID, Fixed: raw.Fixed}
	if raw.Policy != nil {
		c.Policy = Policy{
			AnchorLabel: raw.Policy.AnchorLabel,
			Droppable:   raw.Policy.Droppable,
			BatchPlan:   raw.Policy.BatchPlan,
			LocalRules:  raw.Policy.LocalRules,
		}
	}
	anchorName := c.Policy.AnchorName()

	switch {
	case len(raw.Actions) > 0:
		if len(raw.Events) > 0 {
			return fmt.Errorf("case %q: use either actions or events, not both", raw.ID)
		}
		for i, a := range raw.Actions {
			c.Events = append(c.Events, Event{
				ID:     fmt.Sprintf("e%d", i),
				Action: a,
				Anchor: a == anchorName,
			})
		}
		c.Public = append(c.Public, raw.Projection...)
	case len(raw.Events) > 0:
		for i, msg := range raw.Events {
			var asString string
			if err := json.Unmarshal(msg, &asString); err == nil {
				c.Events = append(c.Events, Event{
					ID:     fmt.Sprintf("e%d", i),
					Action: asString,
					Anchor: asString == anchorName,
				})
				continue
			}
			var e Event
			if err := json.Unmarshal(msg, &e); err != nil {
				return fmt.Errorf("case %q event %d: %w", raw.ID, i, err)
			}
			if e.ID == "" {
				e.ID = fmt.Sprintf("e%d", i)
			}
			c.Events = append(c.Events, e)
		}
		c.Public = append(c.Public, raw.Public...)
	default:
		return fmt.Errorf("case %q: no actions or events", raw.ID)
	}
	for _, pair := range c.Fixed {
		if pair[0] < 0 || pair[0] >= len(c.Events) || pair[1] < 0 || pair[1] >= len(c.Events) {
			return fmt.Errorf("case %q: fixed pair %v references an unknown event", raw.ID, pair)
		}
	}
	return nil
}

// stripBOM removes a leading UTF-8 BOM, common in files saved by Windows
// editors; the verifier treats BOM-prefixed JSON as valid.
func stripBOM(data []byte) []byte {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:]
	}
	return data
}

// LoadFixture parses a file containing {"cases": [...]}. A case may either be
// a case document directly or wrap one under "input", matching the shipped
// fixture.json layout.
func LoadFixture(data []byte) ([]Case, error) {
	data = stripBOM(data)
	var envelope struct {
		Title    string            `json:"title"`
		Cases    []json.RawMessage `json:"cases"`
		Exercise string            `json:"exercise"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	if len(envelope.Cases) == 0 {
		return nil, fmt.Errorf("fixture contains no cases")
	}
	cases := make([]Case, 0, len(envelope.Cases))
	for _, msg := range envelope.Cases {
		var wrapper struct {
			ID    string          `json:"id"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(msg, &wrapper); err != nil {
			return nil, err
		}
		body := msg
		if len(wrapper.Input) > 0 && string(wrapper.Input) != "null" {
			body = wrapper.Input
		}
		var c Case
		if err := json.Unmarshal(body, &c); err != nil {
			return nil, err
		}
		if c.ID == "" {
			c.ID = wrapper.ID
		}
		cases = append(cases, c)
	}
	return cases, nil
}

// LoadCase parses a single standalone case document.
func LoadCase(data []byte) (*Case, error) {
	var c Case
	if err := json.Unmarshal(stripBOM(data), &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// LoadCases accepts either a fixture document or a single case document.
func LoadCases(data []byte) ([]Case, error) {
	data = stripBOM(data)
	var probe struct {
		Cases json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, err
	}
	if len(probe.Cases) > 0 && string(probe.Cases) != "null" {
		return LoadFixture(data)
	}
	c, err := LoadCase(data)
	if err != nil {
		return nil, err
	}
	return []Case{*c}, nil
}
