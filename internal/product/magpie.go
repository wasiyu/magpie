//go:build !jellytool

// Package product fixes the application's identity at build time.
package product

const (
	DefaultGatewayPort = 3425
	DefaultGatewayAddr = "127.0.0.1:3425"
	Jellytool          = false
	ID                 = "magpie"
	Name               = "magpie"
	Website            = "https://usemagpie.ai"
	DataName           = "data"
	// LaunchLabel names the Mac launch agents (open at login, and
	// LaunchLabel+".serve" for the service), so two products never share one.
	LaunchLabel = "com.yetone.magpie"
	MarkerName  = ".portable"
)
