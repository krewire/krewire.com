package app_test

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/krewire/krewire.com/web/app"
	"github.com/krewire/krewire/testkit"
	krewtest "pkg.krewire.com/go/devtools/krewtest"
)

func TestKrewireComApp(t *testing.T) {
	testkit.Describe(t, "krewire.com on Krewire Framework", func(s *krewtest.Suite) {
		s.It("serves the .kiw portal, healthz, and framework metadata", func(t *testing.T) {
			siteRoot := filepath.Clean(filepath.Join("..", ".."))
			application, err := app.New(siteRoot)
			if err != nil {
				t.Fatalf("app.New(%q): %v", siteRoot, err)
			}

			client := testkit.New(t, application)

			health := client.Get("/healthz")
			client.AssertStatus(health, http.StatusOK)
			client.AssertContains(health, `"app":"krewire.com"`)

			meta := client.Get("/api/framework")
			client.AssertStatus(meta, http.StatusOK)
			client.AssertContains(meta, `"lockIn":false`)

			home := client.Get("/")
			client.AssertStatus(home, http.StatusOK)
			client.AssertContains(home, "Krewire Framework")
		})
	})
}
