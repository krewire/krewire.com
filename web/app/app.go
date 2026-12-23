package app

import (
	"os"

	"pkg.krewire.com/go/app"
	"pkg.krewire.com/go/app.com/web/routes"
	"pkg.krewire.com/go/web/router"
)

// New constructs the krewire.com web application powered 100% by pkg.krewire.com/go/app.
func New(siteRoot string) (*krewire.Application, error) {
	if siteRoot == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		siteRoot = wd
	}

	env := os.Getenv("KREWIRE_ENV")
	if env == "" {
		env = "production"
	}
	addr := os.Getenv("KREWIRE_ADDR")
	if addr == "" {
		addr = ":8090"
	}

	application := krewire.New(krewire.Config{
		Name:        "krewire.com",
		Environment: env,
		Addr:        addr,
		HealthPath:  "/healthz",
	})

	application.Use(krewire.AppProvider{
		ProviderName: "web-routes",
		Routes:       []func(r *router.Router){routes.RegisterAPI},
	})

	if _, err := application.MountSite(siteRoot); err != nil {
		return nil, err
	}

	return application, nil
}
