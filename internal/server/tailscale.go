package server

import (
	"os"
	"strconv"

	"github.com/fgjcarlos/nrcc/internal/service"
)

// newTailscaleService wires the sidecar client (#1080). Ports are the
// in-container listeners the tailnet reaches through the shared namespace.
func newTailscaleService(dataDir, encKey string) *service.TailscaleService {
	return service.NewTailscaleService(dataDir, encKey,
		service.WithTailscaleSocket(os.Getenv("NRCC_TAILSCALE_SOCKET")),
		service.WithTailscalePorts(envPort("PORT", 3001), envPort("NODE_RED_PORT", 1880)),
	)
}

func envPort(name string, fallback int) int {
	if p, err := strconv.Atoi(os.Getenv(name)); err == nil && p > 0 && p < 65536 {
		return p
	}
	return fallback
}
