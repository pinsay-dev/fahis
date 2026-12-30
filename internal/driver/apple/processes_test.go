package apple

import "testing"

func TestRunsApp(t *testing.T) {
	const app = "/d/Demo App.app"
	for _, tc := range []struct {
		cmd, path string
		want      bool
	}{
		{app + "/Demo App", app, true},
		{app + "/Demo App -AppleLanguages (en) /x/y", app + "/", true},
		{app + "/PlugIns/W.appex/W", app, false},
		{app + "/", app, false},
		{"/d/Demo App.app2/Demo", app, false},
		{"/d2/Demo App.app/Demo", app, false},
		{"/foo", "", false},
	} {
		if got := RunsApp(tc.cmd, tc.path); got != tc.want {
			t.Errorf("RunsApp(%q, %q) = %v", tc.cmd, tc.path, got)
		}
	}
}
