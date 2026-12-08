package plan

import (
	"slices"
	"strings"
	"testing"

	"github.com/romain-ncls/dotfiles/lodestar/internal/machine"
	"github.com/romain-ncls/dotfiles/lodestar/internal/state"
)

// A local package built against hyprland (a plugin) is rebuilt by a new
// Hyprland, and only then.
func TestPlanBuiltAgainst(t *testing.T) {
	c, root, m := setup(t, map[string]string{
		"hosts/box/host.yaml":         "modules:\n  - plugin\nuser:\n  name: romain\n",
		"modules/plugin/module.yaml":  "pkg:\n  built-against:\n    - hyprland\n",
		"modules/plugin/pkg/PKGBUILD": "pkgname=myplugin\npkgver=1\n",
	})
	m.Installed["myplugin"] = machine.Package{Name: "myplugin"}
	m.Installed["hyprland"] = machine.Package{Name: "hyprland", Version: "0.57.0-1"}

	builds := func(p *Plan) []*Action {
		var out []*Action
		for _, a := range p.Actions {
			if a.Op == OpBuild {
				out = append(out, a)
			}
		}
		return out
	}

	first := builds(compute(t, c, root, m, nil, nil))
	if len(first) != 1 || !strings.HasSuffix(first[0].Hash, "\nhyprland=0.57.0-1") {
		t.Fatalf("first plan's builds = %+v", first)
	}
	home := state.New()
	home.Packages = map[string]state.Built{"plugin": {Hash: first[0].Hash, Names: []string{"myplugin"}}}

	if again := builds(compute(t, c, root, m, nil, home)); len(again) != 0 {
		t.Errorf("rebuilt for the same Hyprland: %+v", again)
	}

	m.Installed["hyprland"] = machine.Package{Name: "hyprland", Version: "0.58.0-1"}
	p := compute(t, c, root, m, nil, home)
	if !slices.ContainsFunc(summary(p), func(s string) bool {
		return strings.HasSuffix(s, "myplugin built against another hyprland")
	}) {
		t.Errorf("a new Hyprland didn't rebuild it: %v", summary(p))
	}
}

// A plugin and the Hyprland it's built against, installed by the same apply:
// the build records the Hyprland it found, not the plan's "none", and the
// next plan has nothing to build.
func TestPlanBuiltAgainstSameApply(t *testing.T) {
	c, root, m := setup(t, map[string]string{
		"hosts/box/host.yaml":         "modules:\n  - plugin\nuser:\n  name: romain\n",
		"modules/plugin/module.yaml":  "pkg:\n  built-against:\n    - hyprland\n",
		"modules/plugin/pkg/PKGBUILD": "pkgname=myplugin\npkgver=1\n",
	})
	var build *Action
	for _, a := range compute(t, c, root, m, nil, nil).Actions {
		if a.Op == OpBuild {
			build = a
		}
	}
	if build == nil || !strings.HasSuffix(build.Hash, "\nhyprland=none") || !slices.Equal(build.BuiltAgainst, []string{"hyprland"}) {
		t.Fatalf("the build = %+v", build)
	}

	// The apply: hyprland installed, then the plugin built (apply's build).
	m.Installed["hyprland"] = machine.Package{Name: "hyprland", Version: "0.57.0-1"}
	m.Installed["myplugin"] = machine.Package{Name: "myplugin"}
	source, _, _ := strings.Cut(build.Hash, "\n")
	recorded := BuiltAgainstHash(source, build.BuiltAgainst, func(name string) (string, bool) {
		pk, ok := m.Installed[name]
		return pk.Version, ok
	})
	home := state.New()
	home.Packages = map[string]state.Built{"plugin": {Hash: recorded, Names: []string{"myplugin"}}}

	for _, a := range compute(t, c, root, m, nil, home).Actions {
		if a.Op == OpBuild {
			t.Errorf("built again after the apply: %s", a.Why)
		}
	}
}
