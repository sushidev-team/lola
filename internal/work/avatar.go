package work

import (
	"encoding/json"
	"errors"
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
	if len(fields) < 8 || len(fields) > 66 {
		return errors.New("invalid polygon length")
	}
	if err := json.Unmarshal(fields[0], &l.Part); err != nil {
		return err
	}
	if err := json.Unmarshal(fields[1], &l.Fill); err != nil {
		return err
	}
	for _, f := range fields[2:] {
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
		Layers []providerLayer
		Frames [][]float64
	}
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
	scene := &AvatarScene{Frames: s.Frames}
	for _, l := range s.Layers {
		scene.Layers = append(scene.Layers, AvatarLayer(l))
	}
	return scene
}
