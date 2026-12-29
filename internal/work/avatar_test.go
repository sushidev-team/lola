package work

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAvatarValidation(t *testing.T) {
	const valid = `{"layers":[{"fill":"#ffeecc","points":[0,-30,30,30,-30,30]}],"frames":[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}`
	compact := strings.Replace(valid, `{"fill":"#ffeecc","points":[0,-30,30,30,-30,30]}`, `["hat","#ffeecc",0,-30,30,30,-30,30]`, 1)
	if s := ParseAvatar(compact); s == nil || s.Layers[0].Part != "hat" || len(s.Layers[0].Points) != 6 {
		t.Fatal("compact scene rejected")
	}
	if ParseAvatar(strings.Replace(compact, "-30", "-42", 1)) != nil {
		t.Fatal("unbounded compact layer")
	}
	if ParseAvatar(valid) == nil {
		t.Fatal("valid drawing rejected")
	}
	for _, bad := range []string{strings.Replace(valid, `"fill"`, `"part":"invalid","fill"`, 1), strings.Replace(valid, "#ffeecc", "url(external)", 1), strings.Replace(valid, "-30", "-400", 1), strings.Replace(valid, "60,-25", "60", 1), strings.Replace(valid, "65,-30", "65,999", 1), strings.Repeat(" ", 16384) + valid} {
		if ParseAvatar(bad) != nil {
			t.Fatal("accepted invalid scene")
		}
	}
}

func TestAvatarGear(t *testing.T) {
	scene := ParseAvatar(`{"gear":{"hat":"beret","eyes":"unknown","prop":"book","cloth":"url(external)","trim":"#f2cd88"},"layers":[],"frames":[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}`)
	if scene == nil || scene.Gear == nil || scene.Gear.Hat != "beret" || scene.Gear.Eyes != "" || scene.Gear.Cloth != "#45547c" || scene.Gear.Trim != "#f2cd88" {
		t.Fatalf("invalid gear: %+v", scene)
	}
}

func TestAvatarCompactForm(t *testing.T) {
	for _, motion := range []string{"scan", "conjure", "present", "wave", "toss"} {
		raw := `{"gear":{"form":"spirit","effect":"wisps","motion":"` + motion + `","cloth":"#bbccee","trim":"#ffeded"}}`
		s := ParseAvatar(raw)
		if s == nil || s.Gear.Form != "spirit" || s.Gear.Effect != "wisps" || len(s.Frames) < 4 {
			t.Fatalf("missing compact design for %s", motion)
		}
	}
}

func TestAvatarProfessionalGear(t *testing.T) {
	s := ParseAvatar(`{"gear":{"neck":"stethoscope","outfit":"coat","prop":"clipboard"}}`)
	if s == nil || s.Gear.Neck != "stethoscope" || s.Gear.Outfit != "coat" || s.Gear.Prop != "clipboard" || s.Gear.Hat != "" || s.Gear.Effect != "" {
		t.Fatalf("unexpected gear %+v", s)
	}
}

func TestAvatarIndependentPartsAndShapes(t *testing.T) {
	const base = `{"gear":{"head":"screen","body":"tail","arms":"plated","back":"wings","motion":"scan"},"layers":[`
	const drawing = `["prop","#ffcc00","oval",0,0,20,20],["back","#ffcc00","box",0,0,12,16],["prop","#123456","curve",5,-30,10,4,23,30,-12],["cuff","#ffeecc","stroke",4,-10,5,10,5]`
	s := ParseAvatar(base + drawing + "]}")
	if s == nil || s.Gear.Body != "tail" || s.Gear.Head != "screen" || s.Gear.Back != "wings" || s.Gear.Arms != "plated" || s.Layers[2].Shape != "curve" || len(s.Frames) != 4 {
		t.Fatalf("invalid design: %+v", s)
	}
	for _, bad := range []string{`"oval",20,0,22,10`, `"box",0,0,-1,10`, `"stroke",20,0,0,1,1`, `"curve",2,3,4,5,6`, `"script",1,2,3,4`, `"oval",null,0,4,4`} {
		if ParseAvatar(base+`["prop","#ffcc00",`+bad+"]]}") != nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestAvatarReplyKeepsValidArtwork(t *testing.T) {
	const raw = `{"gear":{"hat":"tricorn","eyes":"patch","outfit":false,"motion":"wave","prop":"sword"},
		"layers":[["badge","#ffaa33","box",26,0,15,12],
			["prop","#ff0000","stroke",7,null,5,0,1],
			["leftShin","#784133",-10,-32,10,-32,6,32,-6,32],
			["hat","url(external)",0,-30,30,30,-30,30],
			["leftShin","#ffdd99","box",0,-26,11,4]],
		"frames":[[60,-25,0,0,0,0],[65,999,10,5,2,4],[70,-32,0,0,0,0]]}`
	if ParseAvatar(raw) != nil {
		t.Fatal("strict parser accepted damaged scene")
	}
	s, err := ParseAvatarReply("Here is the artwork:\n\x60\x60\x60json\n" + raw + "\n\x60\x60\x60")
	if err != nil {
		t.Fatal(err)
	}
	if g := s.Gear; g == nil || g.Hat != "tricorn" || g.Eyes != "patch" || g.Outfit != "" || g.Prop != "sword" {
		t.Fatalf("lost valid gear: %+v", g)
	}
	if len(s.Layers) != 2 || s.Layers[0].Part != "leftShin" || s.Layers[1].Shape != "box" {
		t.Fatalf("unexpected layers: %+v", s.Layers)
	}
	if !reflect.DeepEqual(s.Frames, gesture("wave")) {
		t.Fatalf("bad fallback motion: %v", s.Frames)
	}
	encoded, err := json.Marshal(s)
	if err != nil || !reflect.DeepEqual(ParseAvatar(string(encoded)), s) {
		t.Fatalf("recovered scene must round-trip: %s (%v)", encoded, err)
	}
}

func TestAvatarReplyIndependentSections(t *testing.T) {
	for _, raw := range []string{
		`{"gear":{"body":"plates"},"layers":"none","frames":false}`,
		`{"gear":{"hat":"beret"},"layers":[["bad"]],"frames":[[1]]}`,
		`{"gear":"none","layers":[["prop","#fca899","oval",0,0,20,20]]}`,
		`{"layers":[{"fill":"#ffeecc","points":[0,-30,30,30,-30,30]}]}`,
	} {
		s, err := ParseAvatarReply(raw)
		if err != nil || !validFrames(s.Frames) || (len(s.Layers) == 0 && (s.Gear == nil || !s.Gear.hasArtwork())) {
			t.Errorf("expected usable drawing for %s, got %+v (%v)", raw, s, err)
		}
	}
}

func TestAvatarReplyFailsClosed(t *testing.T) {
	for _, raw := range []string{
		"private provider response",
		`{"gear":{"eyes":"patch"},"layers":[`,
		`{"gear":{}}`,
		`{"gear":{"prop":"unknown","motion":"scan","trim":"#ffddaa"},"layers":[["prop","#123456",0,0,-33,1,1,1]]}`,
		`{"layers":[["face","#ffeecc","oval",0,0,20,20]]}`,
		`{"gear":{"eyes":"patch"},"layers":[` + strings.Repeat("null,", 24) + "null]}",
		strings.Repeat(" ", 16384) + `{"gear":{"eyes":"patch"}}`,
	} {
		if s, err := ParseAvatarReply(raw); s != nil || err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("expected a safe error, got %+v (%v)", s, err)
		}
	}
}

func TestAvatarLayeredCostumes(t *testing.T) {
	s, err := ParseAvatarReply(`{"gear":{"hat":"pointed","hatColor":"#878E9E","beard":"long","beardColor":"#FEFEFC","outfit":"cloak","cloth":"#D7D8D6","prop":"walkingStaff","motion":"present"}}`)
	if err != nil {
		t.Fatal(err)
	}
	g := s.Gear
	if g.Hat != "pointed" || g.HatColor != "#878E9E" || g.Beard != "long" || g.BeardColor != "#FEFEFC" ||
		g.Outfit != "cloak" || g.Cloth != "#D7D8D6" || g.Prop != "walkingStaff" {
		t.Fatalf("lost costume details: %+v", g)
	}
	for _, beard := range []string{"short", "moustache"} {
		s, err := ParseAvatarReply(`{"gear":{"beard":"` + beard + `","beardColor":"url(external)","hat":"cap","hatColor":"red"}}`)
		if err != nil || s.Gear.Beard != beard || s.Gear.BeardColor != "" || s.Gear.HatColor != "" {
			t.Fatalf("failed to filter unsafe colors: %+v (%v)", s, err)
		}
	}
	if _, err := ParseAvatarReply(`{"gear":{"beard":"unknown","beardColor":"#887766","hatColor":"#445566"}}`); err == nil {
		t.Fatal("orphaned palette overrides are not artwork")
	}
}
