package app

import (
	"context"
	"os"

	"github.com/krewire/krewire.com/web/routes"
	kapp "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/web/router"
)

// New constructs the krewire.com portal application on pkg.krewire.com/go/app
// using TargetService, AppProvider, Container bindings, and DefaultHTTPRunner
// so the read-only portal serves without requiring session APP_KEY secrets.
func New(siteRoot string) (*kapp.Application, error) {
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

	application := kapp.New(kapp.Config{
		Name:              "krewire.com",
		Target:            string(kapp.TargetService),
		Environment:       env,
		Addr:              addr,
		HealthPath:        "/healthz",
		DisableCSRF:       true,
		DisableErrorFiles: true,
	})

	application.Use(kapp.AppProvider{
		ProviderName: "web-portal",
		OnRegister: func(ap *kapp.Application) error {
			ap.Bind("portal_name", "krewire.com")
			ap.Bind("site_root", siteRoot)
			return nil
		},
		Hooks: []kapp.Hook{
			{
				OnStart: func(_ context.Context) error {
					application.Logger().Info("starting krewire.com portal", "addr", addr, "env", env, "site_root", siteRoot)
					return nil
				},
				OnStop: func(_ context.Context) error {
					application.Logger().Info("stopping krewire.com portal")
					return nil
				},
			},
		},
		Routes: []func(r *router.Router){routes.RegisterAPI},
	})

	if _, err := application.MountSite(siteRoot); err != nil {
		return nil, err
	}

	application.UseRunner(application.DefaultHTTPRunner())
	return application, nil
}
