// Package caddy_layers is the plugin entry point. Its init mirrors the sister
// plugins: it makes the registration calls that wire the layer plugin into
// Caddy. xcaddy blank-imports this package so init() runs in the build.
package caddy_layers

import (
	"github.com/frinknet/caddy-layers/pkg/layers"
)

func init() {
	layers.Register()
}
