package work

import (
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
