package releaseid

import (
	"strings"
	"testing"
)

func TestReleaseFromExecutable(t *testing.T) {
	id := strings.Repeat("09af", 16)
	exe := "/opt/brood/releases/" + id + "/brood-guest"
	for path, want := range map[string]string{exe: id, exe + " (deleted)": "", strings.Replace(exe, id, strings.ToUpper(id), 1): "", strings.Replace(exe, id, id[:63], 1): "", strings.Replace(exe, id, ".stage-"+id, 1): "", strings.Replace(exe, id, "sub/"+id, 1): "", strings.Replace(exe, "brood-guest", "bro", 1): "", "/opt/brood/bin/brood-guest": "", "/usr/local/bin/brood-guest": "", "": ""} {
		if got := fromExecutable(path); got != want {
			t.Errorf("fromExecutable(%q) = %q, want %q", path, got, want)
		}
	}
}
