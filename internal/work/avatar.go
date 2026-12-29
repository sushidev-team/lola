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

	Neck       string `json:"neck,omitempty"`
	Form       string `json:"form,omitempty"`
	Effect     string `json:"effect,omitempty"`
	Motion     string `json:"motion,omitempty"`
	Hat        string `json:"hat,omitempty"`
	HatColor   string `json:"hatColor,omitempty"`
	Eyes       string `json:"eyes,omitempty"`
	Beard      string `json:"beard,omitempty"`
	BeardColor string `json:"beardColor,omitempty"`
	Outfit     string `json:"outfit,omitempty"`
	Prop       string `json:"prop,omitempty"`
	Cloth      string `json:"cloth,omitempty"`
	Trim       string `json:"trim,omitempty"`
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

// ParseAvatar checks a complete scene, rejecting malformed layers and poses.
func ParseAvatar(raw string) *AvatarScene {
	scene, _ := parseAvatar(raw, false)
	return scene
}

// ParseAvatarReply recovers independent pieces of a provider's drawing. Errors
// go directly to the editor, so never include the reply or any draft text.
func ParseAvatarReply(raw string) (*AvatarScene, error) {
	return parseAvatar(raw, true)
}

func parseAvatar(raw string, allowPartial bool) (*AvatarScene, error) {
	if len(raw) > 16384 {
		return nil, errors.New("The provider returned an oversized avatar.")
	}
	raw = strings.TrimSpace(raw)
	if allowPartial {
		// Some providers wrap their single JSON object in prose or Markdown.
		if start, end := strings.IndexByte(raw, '{'), strings.LastIndexByte(raw, '}'); start >= 0 && end > start {
			raw = raw[start : end+1]
		}
	} else {
		raw = strings.TrimPrefix(raw, "\x60\x60\x60json")
		raw = strings.Trim(raw, "\x60 \r\n\t")
	}
	var reply struct {
		Gear, Layers, Frames json.RawMessage
	}
	if json.Unmarshal([]byte(raw), &reply) != nil {
		return nil, errors.New("The provider returned unreadable avatar data.")
	}

	var scene AvatarScene
	if reply.Gear != nil {
		// A wrong type in an optional field can still leave other fields
		// populated. Only whitelisted values from those fields are used.
		err := json.Unmarshal(reply.Gear, &scene.Gear)
		if err != nil && !allowPartial {
			return nil, err
		}
	}
	var motion string
	if scene.Gear != nil {
		scene.Gear.sanitize()
		motion = scene.Gear.Motion
	}

	var layers []json.RawMessage
	if reply.Layers != nil {
		if err := json.Unmarshal(reply.Layers, &layers); err != nil && !allowPartial {
			return nil, err
		}
	}
	if len(layers) > 24 {
		return nil, errors.New("The provider returned too many avatar layers.")
	}
	for _, data := range layers {
		var layer providerLayer
		if json.Unmarshal(data, &layer) != nil || !validLayer(layer) || (allowPartial && layer.Part == "face") {
			if allowPartial {
				continue
			}
			return nil, errors.New("invalid avatar layer")
		}
		scene.Layers = append(scene.Layers, AvatarLayer(layer))
	}
	if len(scene.Layers) == 0 && (scene.Gear == nil || (allowPartial && !scene.Gear.hasArtwork())) {
		return nil, errors.New("The provider returned no usable artwork.")
	}

	if reply.Frames != nil && json.Unmarshal(reply.Frames, &scene.Frames) != nil {
		if !allowPartial {
			return nil, errors.New("invalid avatar motion")
		}
		scene.Frames = nil
	}
	if !validFrames(scene.Frames) {
		if !allowPartial && (scene.Gear == nil || len(scene.Frames) > 0) {
			return nil, errors.New("invalid avatar motion")
		}
		scene.Frames = gesture(motion)
	}
	return &scene, nil
}

// Palette and motion alone don't add visible artwork.
func (g AvatarGear) hasArtwork() bool {
	g.Cloth, g.Trim, g.Motion, g.BeardColor, g.HatColor = "", "", "", "", ""
	return g != (AvatarGear{})
}

func (g *AvatarGear) sanitize() {
	g.Head = choice(g.Head, "screen", "hood", "bubble", "fins", "optic")
	g.Body = choice(g.Body, "panel", "plates", "tunic", "wisp", "tail")
	g.Arms = choice(g.Arms, "jointed", "plated", "mittens")
	g.Legs = choice(g.Legs, "jointed", "plated")
	g.Back = choice(g.Back, "wings")
	g.Form = choice(g.Form, "android", "spirit", "fae", "merfolk", "astronaut")
	g.Effect = choice(g.Effect, "fire", "stars", "bubbles", "signal", "leaves", "wisps")
	g.Motion = choice(g.Motion, "scan", "conjure", "present", "toss", "wave")
	g.Hat = choice(g.Hat, "cap", "beret", "tricorn", "crown", "mitre", "toque", "wig", "brim", "beanie", "helmet", "pointed")
	if g.Hat == "" || !avatarFill.MatchString(g.HatColor) {
		g.HatColor = ""
	}
	g.Eyes = choice(g.Eyes, "glasses", "patch")
	g.Beard = choice(g.Beard, "short", "long", "moustache")
	if g.Beard == "" || !avatarFill.MatchString(g.BeardColor) {
		g.BeardColor = ""
	}
	g.Neck = choice(g.Neck, "stethoscope")
	g.Outfit = choice(g.Outfit, "coat", "suit", "robe", "cloak", "apron", "vest", "scarf", "uniform")
	g.Prop = choice(g.Prop, "clipboard", "book", "staff", "walkingStaff", "scales", "scroll", "lens", "wand", "sword")
	if !avatarFill.MatchString(g.Cloth) {
		g.Cloth = "#45547c"
	}
	if !avatarFill.MatchString(g.Trim) {
		g.Trim = "#ffd170"
	}
}

func validLayer(l providerLayer) bool {
	switch l.Part {
	case "", "back", "shoulder", "cuff", "badge", "prop", "hat", "face", "torso", "leftShin", "rightShin":
	default:
		return false
	}
	if !avatarFill.MatchString(l.Fill) || !validShape(l.Shape, l.Points) {
		return false
	}
	for _, p := range l.Points {
		if p < -32 || p > 32 {
			return false
		}
	}
	return true
}

func validFrames(frames [][]float64) bool {
	if len(frames) < 3 || len(frames) > 10 {
		return false
	}
	bounds := [][2]float64{{55, 72}, {-48, -15}, {-90, 90}, {0, 48}, {-5, 10}, {-15, 15}}
	for _, f := range frames {
		if len(f) != len(bounds) {
			return false
		}
		for i, v := range f {
			if v < bounds[i][0] || v > bounds[i][1] {
				return false
			}
		}
	}
	return true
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
