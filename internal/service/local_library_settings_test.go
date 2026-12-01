package service

import (
	"strings"
	"testing"

	"github.com/dop251/goja/parser"
)

func TestLocalLibrarySettingsOwnsAliasesAndRejectsCollisions(t *testing.T) {
	settings := `module.exports = {
  functionGlobalContext: {
    os: require('os'),
  },
}`
	got, err := updateLocalLibrarySettings(settings, "sample", "/data/lib/sample/g1/index.js", nil)
	if err != nil {
		t.Fatalf("add library: %v", err)
	}
	if _, err := parser.ParseFile(nil, "settings.js", got, 0); err != nil {
		t.Fatalf("rendered settings invalid: %v\n%s", err, got)
	}
	if !strings.Contains(got, `require("/data/lib/sample/g1/index.js")`) || !strings.Contains(got, "os: require('os')") {
		t.Fatalf("settings lost operator alias or missed library entry:\n%s", got)
	}
	if _, err := updateLocalLibrarySettings(got, "os", "/data/lib/os/g1/index.js", map[string]string{"sample": "/data/lib/sample/g1/index.js"}); err == nil {
		t.Fatal("operator-authored alias collision accepted")
	}
	npmAlias := `module.exports = {
  functionGlobalContext: {
    lodash: require("lodash"),
  },
}`
	if _, err := updateLocalLibrarySettings(npmAlias, "lodash", "/data/lib/lodash/g1/index.js", nil); err == nil {
		t.Fatal("npm alias collision accepted")
	}
	if _, err := updateLocalLibrarySettings(settings, "toString", "/data/lib/toString/g1/index.js", nil); err == nil {
		t.Fatal("JavaScript prototype alias accepted")
	}
}

func TestLocalLibrarySettingsReplacesAndRemovesOnlyOwnedAlias(t *testing.T) {
	settings, err := updateLocalLibrarySettings(`module.exports = {
  functionGlobalContext: {
    os: require('os'),
  },
}`, "sample", "/data/lib/sample/g1/index.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	owned := map[string]string{"sample": "/data/lib/sample/g1/index.js"}
	replaced, err := updateLocalLibrarySettings(settings, "sample", "/data/lib/sample/g2/index.js", owned)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(replaced, "g1/index.js") || !strings.Contains(replaced, "g2/index.js") {
		t.Fatalf("replacement left stale require: %s", replaced)
	}
	removed, err := updateLocalLibrarySettings(replaced, "sample", "", map[string]string{"sample": "/data/lib/sample/g2/index.js"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(removed, "nrcc:local-library") || strings.Contains(removed, "g2/index.js") || !strings.Contains(removed, "os: require('os')") {
		t.Fatalf("remove left orphan or removed operator code: %s", removed)
	}
}

func TestLocalLibrarySettingsSupportsCompactGlobalContext(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings string
		preserve string
	}{
		{name: "empty compact object", settings: `module.exports = { functionGlobalContext: {} };`},
		{name: "unowned last property", settings: `module.exports = { functionGlobalContext: { operator: require("operator") } };`, preserve: `operator: require("operator")`},
		{name: "inline last-property comment", settings: `module.exports = { functionGlobalContext: { operator: require("operator") /* operator note */ } };`, preserve: `/* operator note */`},
		{name: "line comment", settings: "module.exports = { functionGlobalContext: { operator: true // operator note\n} };", preserve: "// operator note"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := updateLocalLibrarySettings(tc.settings, "sample", "/data/lib/sample/g1/index.js", nil)
			if err != nil {
				t.Fatalf("add alias: %v", err)
			}
			if _, err := parser.ParseFile(nil, "settings.js", got, 0); err != nil {
				t.Fatalf("rendered source is invalid: %v\n%s", err, got)
			}
			if !strings.Contains(got, `"sample": require("/data/lib/sample/g1/index.js")`) || !strings.Contains(got, tc.preserve) {
				t.Fatalf("alias or operator text missing:\n%s", got)
			}
			removed, err := updateLocalLibrarySettings(got, "sample", "", map[string]string{"sample": "/data/lib/sample/g1/index.js"})
			if err != nil {
				t.Fatalf("remove alias: %v", err)
			}
			if _, err := parser.ParseFile(nil, "settings.js", removed, 0); err != nil {
				t.Fatalf("removed source is invalid: %v\n%s", err, removed)
			}
			if strings.Contains(removed, "nrcc:local-library") || (tc.preserve != "" && !strings.Contains(removed, tc.preserve)) {
				t.Fatalf("removal lost operator text or left ownership marker:\n%s", removed)
			}
		})
	}
}

func TestLocalLibrarySettingsRejectsDynamicGlobalContext(t *testing.T) {
	for _, settings := range []string{
		`module.exports = {
  functionGlobalContext: buildGlobals(),
};`,
		`module.exports = {
  functionGlobalContext: { ...defaults },
};`,
		`module.exports = {
  functionGlobalContext: { [name]: require('x') },
};`,
	} {
		if _, err := updateLocalLibrarySettings(settings, "sample", "/data/lib/sample/g1/index.js", nil); err == nil {
			t.Errorf("dynamic functionGlobalContext accepted: %s", settings)
		}
	}
}
