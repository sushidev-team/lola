package work

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type AvatarLayer struct {
	Shape  string    `json:"shape,omitempty"`
	Part   string    `json:"part,omitempty"`
	Fill   string    `json:"fill"`
	Points []float64 `json:"points"`
}
type AvatarGear struct {
	Head string `json:"head,omitempty"`
	Body string `json:"body,omitempty"`
	Arms string `json:"arms,omitempty"`
	Legs string `json:"legs,omitempty"`
	Back string `json:"back,omitempty"`

	Neck   string `json:"neck,omitempty"`
	Form   string `json:"form,omitempty"`
	Effect string `json:"effect,omitempty"`
	Motion string `json:"motion,omitempty"`
	Hat    string `json:"hat,omitempty"`
	Eyes   string `json:"eyes,omitempty"`
	Outfit string `json:"outfit,omitempty"`
	Prop   string `json:"prop,omitempty"`
	Cloth  string `json:"cloth,omitempty"`
	Trim   string `json:"trim,omitempty"`
}

type AvatarScene struct {
	Gear   *AvatarGear   `json:"gear,omitempty"`
	Layers []AvatarLayer `json:"layers"`
	Frames [][]float64   `json:"frames"`
}

// Only provider replies use compact tuples. Keep the saved and desktop
// representation unchanged and run both formats through the same bounds.
type providerLayer AvatarLayer

func (l *providerLayer) UnmarshalJSON(data []byte) error {
	if data[0] != '[' {
		return json.Unmarshal(data, (*AvatarLayer)(l))
	}
	var fields []json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if len(fields) < 6 || len(fields) > 67 {
		return errors.New("invalid layer length")
	}
	if err := json.Unmarshal(fields[0], &l.Part); err != nil {
		return err
	}
	if err := json.Unmarshal(fields[1], &l.Fill); err != nil {
		return err
	}
	fields = fields[2:]
	if fields[0][0] == '"' {
		if err := json.Unmarshal(fields[0], &l.Shape); err != nil {
			return err
		}
		fields = fields[1:]
	}
	for _, f := range fields {
		if string(f) == "null" {
			return errors.New("missing coordinate")
		}
		var value float64
		if err := json.Unmarshal(f, &value); err != nil {
			return err
		}
		l.Points = append(l.Points, value)
	}
	return nil
}

var avatarFill = regexp.MustCompile("^#[a-fA-F0-9]{6}$")

// Accept only bounded geometry and motion. Never store model-generated markup.
func ParseAvatar(raw string) *AvatarScene {
	if len(raw) > 16384 {
		return nil
	}
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "\x60\x60\x60json")
	raw = strings.Trim(raw, "\x60 \r\n\t")
	var s struct {
		Gear   *AvatarGear
		Layers []providerLayer
		Frames [][]float64
	}
	if json.Unmarshal([]byte(raw), &s) != nil || len(s.Layers) > 24 {
		return nil
	}
	if g := s.Gear; g != nil {
		// Unknown optional accessories should not discard an otherwise valid design.
		g.Head = choice(g.Head, "screen", "hood", "bubble", "fins", "optic")
		g.Body = choice(g.Body, "panel", "plates", "tunic", "wisp", "tail")
		g.Arms = choice(g.Arms, "jointed", "plated", "mittens")
		g.Legs = choice(g.Legs, "jointed", "plated")
		g.Back = choice(g.Back, "wings")
		g.Form = choice(g.Form, "android", "spirit", "fae", "merfolk", "astronaut")
		g.Effect = choice(g.Effect, "fire", "stars", "bubbles", "signal", "leaves", "wisps")
		g.Motion = choice(g.Motion, "scan", "conjure", "present", "toss", "wave")
		if len(s.Frames) == 0 {
			s.Frames = gesture(g.Motion)
		}
		g.Hat = choice(g.Hat, "cap", "beret", "tricorn", "crown", "mitre", "toque", "wig", "brim", "beanie", "helmet")
		g.Eyes = choice(g.Eyes, "glasses", "patch")
		g.Neck = choice(g.Neck, "stethoscope")
		g.Outfit = choice(g.Outfit, "coat", "suit", "robe", "apron", "vest", "scarf", "uniform")
		g.Prop = choice(g.Prop, "clipboard", "book", "staff", "scales", "scroll", "lens", "wand", "sword")
		if !avatarFill.MatchString(g.Cloth) {
			g.Cloth = "#45547c"
		}
		if !avatarFill.MatchString(g.Trim) {
			g.Trim = "#ffd170"
		}
	}
	if len(s.Frames) < 3 || len(s.Frames) > 10 || (len(s.Layers) == 0 && s.Gear == nil) {
		return nil
	}
	for _, l := range s.Layers {
		switch l.Part {
		case "", "back", "shoulder", "cuff", "badge", "prop", "hat", "face", "torso", "leftShin", "rightShin":
		default:
			return nil
		}
		if !avatarFill.MatchString(l.Fill) || !validShape(l.Shape, l.Points) {
			return nil
		}
		for _, p := range l.Points {
			if p < -32 || p > 32 {
				return nil
			}
		}
	}
	bounds := [][2]float64{{55, 72}, {-48, -15}, {-90, 90}, {0, 48}, {-5, 10}, {-15, 15}}
	for _, f := range s.Frames {
		if len(f) != len(bounds) {
			return nil
		}
		for i, v := range f {
			if v < bounds[i][0] || v > bounds[i][1] {
				return nil
			}
		}
	}
	scene := &AvatarScene{Gear: s.Gear, Frames: s.Frames}
	for _, l := range s.Layers {
		scene.Layers = append(scene.Layers, AvatarLayer(l))
	}
	return scene
}

func validShape(shape string, p []float64) bool {
	switch shape {
	case "", "polygon":
		return len(p) >= 6 && len(p) <= 64 && len(p)%2 == 0
	case "oval", "box":
		return len(p) == 4 && p[2] > 0 && p[3] > 0 && p[0]-p[2] >= -32 && p[0]+p[2] <= 32 && p[1]-p[3] >= -32 && p[1]+p[3] <= 32
	case "stroke":
		return len(p) >= 5 && len(p) <= 33 && len(p)%2 == 1 && p[0] >= 1 && p[0] <= 14
	case "curve":
		return len(p) == 7 && p[0] >= 1 && p[0] <= 14
	}
	return false
}

func choice(value string, options ...string) string {
	for _, option := range options {
		if value == option {
			return value
		}
	}
	return ""
}

// Expand compact directions into wrist targets in the shared pelvis space.
func gesture(motion string) [][]float64 {
	switch motion {
	case "scan":
		return [][]float64{{65, -23, 0, 0, 0, 0}, {71, -44, 8, 0, 5, -8}, {70, -17, 12, 0, 9, 10}, {58, -26, -9, 0, 4, 5}}
	case "conjure":
		return [][]float64{{62, -23, 0, 5, 0, 0}, {70, -37, 12, 16, 5, -6}, {65, -43, -8, 26, -3, -12}, {56, -30, -12, 14, 1, 6}}
	case "toss":
		return [][]float64{{62, -22, 0, 0, 0, 0}, {58, -15, -6, 0, 6, 6}, {71, -45, 15, 12, -2, -6}, {69, -42, 40, 47, -4, -14}, {68, -37, 10, 10, 0, -6}, {65, -20, 0, 0, 5, 3}}
	case "wave":
		return [][]float64{{63, -26, 0, 0, 0, 0}, {69, -47, 16, 0, 2, -7}, {56, -48, -18, 0, -4, 7}, {70, -44, 12, 0, 3, -4}}
	default:
		return [][]float64{{65, -23, 0, 0, 0, 0}, {71, -39, 6, 0, 5, -4}, {68, -35, -5, 0, 2, 6}, {58, -26, -4, 0, 0, 2}}
	}
}
