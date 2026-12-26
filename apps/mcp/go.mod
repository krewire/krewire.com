module github.com/krewire/krewire.com/apps/mcp

go 1.27.3

require (
	pkg.krewire.com/go/mcp v0.1.0
	pkg.krewire.com/go/security v0.1.0
	github.com/krewire/ui/css v0.1.0
	github.com/krewire/ui/kiw v0.1.0
	github.com/krewire/ui/ts v0.1.0
	github.com/krewire/ui/web v0.1.0
)

require (
	pkg.krewire.com/go/core v0.1.0 // indirect
	pkg.krewire.com/go/data v0.1.0 // indirect
)

replace (
	pkg.krewire.com/go/app => ../../../go/app
	pkg.krewire.com/go/async => ../../../go/async
	pkg.krewire.com/go/cache => ../../../go/cache
	pkg.krewire.com/go/config => ../../../go/config
	pkg.krewire.com/go/core => ../../../go/core
	pkg.krewire.com/go/data => ../../../go/data
	pkg.krewire.com/go/infra => ../../../go/infra
	pkg.krewire.com/go/mcp => ../../../go/mcp
	pkg.krewire.com/go/messaging => ../../../go/messaging
	pkg.krewire.com/go/observability => ../../../go/observability
	pkg.krewire.com/go/runtime => ../../../go/runtime
	pkg.krewire.com/go/security => ../../../go/security
	pkg.krewire.com/go/testing => ../../../go/testing
	github.com/krewire/ui/tui => ../../../ui/tui
	github.com/krewire/ui/css => ../../../ui/css
	github.com/krewire/ui/kiw => ../../../ui/kiw
	github.com/krewire/ui/ts => ../../../ui/ts
	github.com/krewire/ui/web => ../../../ui/web
	pkg.krewire.com/go/web => ../../../go/web
)
