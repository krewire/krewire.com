package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	portalcfg "github.com/krewire/krewire.com/apps/web/app/config"
	"github.com/krewire/krewire.com/apps/web/app/providers"
	kapp "pkg.krewire.com/go/app"
	"pkg.krewire.com/go/core/service"
)

func main() {
	buildOnly := flag.Bool("build", false, "build static site artifacts into .krewire/build and exit")
	root := flag.String("root", ".", "path to krewire.com site root")
	flag.Parse()

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *buildOnly {
		outDir := filepath.Join(absRoot, ".krewire", "build")
		cliApp := kapp.New(kapp.Config{
			Name:              "krewire.com-build",
			Target:            string(kapp.TargetCLI),
			DisableCSRF:       true,
			DisableErrorFiles: true,
			LogLevel:          "error",
		})
		cliApp.UseRunner(kapp.RunnerFor(kapp.TargetCLI, "build-site", func(_ context.Context, _ service.Registry) error {
			written, err := kapp.BuildSite(absRoot, outDir)
			if err != nil {
				return err
			}
			cliApp.Banner(os.Stdout, "Built krewire.com static portal")
			log.Printf("krewire.com: built %d files into %s", len(written), outDir)
			return nil
		}))
		if err := cliApp.Run(ctx); err != nil {
			log.Fatalf("build site: %v", err)
		}
		return
	}

	cfg, err := portalcfg.FromEnv()
	if err != nil {
		log.Fatalf("load krewire.com config: %v", err)
	}
	application, err := providers.NewApp(cfg, absRoot)
	if err != nil {
		log.Fatalf("init krewire.com: %v", err)
	}
	application.Banner(os.Stdout, "Serving krewire.com portal")

	if err := application.Run(ctx); err != nil {
		log.Fatalf("run krewire.com: %v", err)
	}
}
