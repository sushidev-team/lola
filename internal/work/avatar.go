package work

import (
	"encoding/json"
	"regexp"
	"strings"
)

type AvatarLayer struct {
	Part   string    `json:"part,omitempty"`
	Fill   string    `json:"fill"`
	Points []float64 `json:"points"`
}
type AvatarScene struct {
	Layers []AvatarLayer `json:"layers"`
	Frames [][]float64   `json:"frames"`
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
	var s AvatarScene
	if json.Unmarshal([]byte(raw), &s) != nil || len(s.Layers) < 1 || len(s.Layers) > 24 || len(s.Frames) < 3 || len(s.Frames) > 10 {
		return nil
	}
	for _, l := range s.Layers {
		switch l.Part {
		case "", "prop", "hat", "face", "torso", "leftShin", "rightShin":
		default:
			return nil
		}
		if !avatarFill.MatchString(l.Fill) || len(l.Points) < 6 || len(l.Points) > 64 || len(l.Points)%2 != 0 {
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
	return &s
}
