//go:build jellytool

package product

const (
	DefaultGatewayPort = 3435
	DefaultGatewayAddr = "127.0.0.1:3435"
	Jellytool          = true
	ID                 = "jellytool"
	Name               = "Jellytoken助手"
	Website            = "https://www.jellytoken.com/"
	DataName           = "jellytool-data"
	// LaunchLabel names the Mac launch agents (open at login, and
	// LaunchLabel+".serve" for the service), so two products never share one.
	LaunchLabel = "com.jellytoken.jellytool"
	MarkerName  = ".jellytool-portable"
)
