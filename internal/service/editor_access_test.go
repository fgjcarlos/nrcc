package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fgjcarlos/nrcc/internal/model"
)

func TestResolveEditorAccess(t *testing.T) {
	const custom = `module.exports = { uiPort: 1890, httpAdminRoot: "/admin", https: { key: "k" } };`
	for name, tc := range map[string]struct {
		source    string
		launch    int
		published string
		url       string
		want      model.EditorAccess
	}{
		"defaults":           {"module.exports = {};", 0, "", "", model.EditorAccess{Port: 1880, ListenPort: 1880, Path: "/"}},
		"settings decide":    {custom, 0, "", "", model.EditorAccess{Port: 1890, ListenPort: 1890, HTTPS: true, Path: "/admin"}},
		"launch port wins":   {custom, 1880, "", "", model.EditorAccess{Port: 1880, ListenPort: 1880, PortManaged: true, HTTPS: true, Path: "/admin"}},
		"published port":     {custom, 1880, "3480", "", model.EditorAccess{Port: 3480, ListenPort: 1880, PortManaged: true, HTTPS: true, Path: "/admin"}},
		"invalid published":  {custom, 1880, "99999", "", model.EditorAccess{Port: 1880, ListenPort: 1880, PortManaged: true, HTTPS: true, Path: "/admin"}},
		"public URL":         {"module.exports = {};", 1880, "", "https://nr.example.com/x/", model.EditorAccess{URL: "https://nr.example.com/x/", Port: 1880, ListenPort: 1880, PortManaged: true, Path: "/"}},
		"invalid public URL": {"module.exports = {};", 1880, "", "javascript:alert(1)", model.EditorAccess{Port: 1880, ListenPort: 1880, PortManaged: true, Path: "/"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("NODE_RED_HOST_PORT", tc.published)
			t.Setenv("NRCC_EDITOR_URL", tc.url)
			path := filepath.Join(t.TempDir(), "settings.js")
			if err := os.WriteFile(path, []byte(tc.source), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := *ResolveEditorAccess(path, tc.launch); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
