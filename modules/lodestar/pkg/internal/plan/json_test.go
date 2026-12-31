package plan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A host turns off for itself what a module merges into a JSON file: null
// takes the key out, even from a file that has it, and leaves the app's own.
func TestJSONNull(t *testing.T) {
	c, root, m := setup(t, map[string]string{
		"hosts/box/host.yaml": host + "json:\n  - path: ~/.app.json\n    merge: app.json\n",
		"hosts/box/app.json": `{"servers": {"hub": null}, "gone": null,
			"projects": {"/a": {"servers": {"hub": {"url": "x"}}}}}`,
		"modules/base/module.yaml": "json:\n  - path: ~/.app.json\n    merge: app.json\n",
		"modules/base/app.json":    `{"servers": {"hub": {"url": "x"}, "other": {"url": "y"}}}`,
	})
	file := filepath.Join(root, "home/romain/.app.json")
	action := func() *Action {
		for _, a := range compute(t, c, root, m, nil, nil).Actions {
			if a.Op == OpJSON {
				return a
			}
		}
		return nil
	}
	for name, tc := range map[string]struct{ live, want, why string }{
		"with the key": {
			`{"servers": {"hub": {"url": "x"}, "other": {"url": "y"}}, "own": null, "projects": {"/a": {"trusted": true}, "/b": {}}}`,
			`{"servers": {"other": {"url": "y"}}, "own": null, "projects": {"/a": {"trusted": true, "servers": {"hub": {"url": "x"}}}, "/b": {}}}`,
			"projects./a.servers.hub.url, servers.hub (removed)",
		},
		// what a lodestar from before null wrote
		"null in the file": {
			`{"servers": {"hub": null, "other": {"url": "y"}}, "projects": {"/a": {"servers": {"hub": {"url": "x"}}}}}`,
			`{"servers": {"other": {"url": "y"}}, "projects": {"/a": {"servers": {"hub": {"url": "x"}}}}}`,
			"servers.hub (removed)",
		},
		"no file": {
			"",
			`{"servers": {"other": {"url": "y"}}, "projects": {"/a": {"servers": {"hub": {"url": "x"}}}}}`,
			"projects./a.servers.hub.url, servers.other.url",
		},
	} {
		t.Run(name, func(t *testing.T) {
			os.Remove(file)
			if tc.live != "" {
				write(t, root, map[string]string{"home/romain/.app.json": tc.live})
			}
			a := action()
			if a == nil {
				t.Fatal("nothing planned")
			}
			var got, want any
			if err := json.Unmarshal(a.Content, &got); err != nil {
				t.Fatal(err)
			}
			json.Unmarshal([]byte(tc.want), &want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %s", a.Content)
			}
			if a.Why != tc.why {
				t.Errorf("why = %q", a.Why)
			}
			// applied, there is nothing left to do
			write(t, root, map[string]string{"home/romain/.app.json": string(a.Content)})
			if a := action(); a != nil {
				t.Errorf("planned again: %s", a.Why)
			}
		})
	}
}
