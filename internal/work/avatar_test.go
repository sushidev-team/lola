package work

import (
	"strings"
	"testing"
)

func TestAvatarValidation(t *testing.T) {
	const valid = `{"layers":[{"fill":"#ffeecc","points":[0,-30,30,30,-30,30]}],"frames":[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}`
	if ParseAvatar(valid) == nil {
		t.Fatal("valid drawing rejected")
	}
	for _, bad := range []string{strings.Replace(valid, `"fill"`, `"part":"invalid","fill"`, 1), strings.Replace(valid, "#ffeecc", "url(external)", 1), strings.Replace(valid, "-30", "-400", 1), strings.Replace(valid, "60,-25", "60", 1), strings.Replace(valid, "65,-30", "65,999", 1), strings.Repeat(" ", 16384) + valid} {
		if ParseAvatar(bad) != nil {
			t.Fatal("accepted invalid scene")
		}
	}
}
