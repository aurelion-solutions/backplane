// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"fmt"
	"net"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// HTTP is where the platform's servers listen: the API (cmd/backplane),
// pdp (cmd/pdp) and the inference gateway (cmd/inference-gateway), each as host:port, the host left out for every
// interface.
type HTTP struct {
	BackplaneAddr        string `json:"backplane_addr"`
	PDPAddr              string `json:"pdp_addr"`
	InferenceGatewayAddr string `json:"inference_gateway_addr"`
}

// DefaultHTTP is the ports a container listens on, as the manifests
// name them.
func DefaultHTTP() HTTP {
	return HTTP{BackplaneAddr: ":8000", PDPAddr: ":8100", InferenceGatewayAddr: ":8090"}
}

func loadHTTP(sm secretmanagers.Manager) (HTTP, error) {
	h := DefaultHTTP()
	if err := decodeOptional(sm, "http", &h); err != nil {
		return HTTP{}, err
	}
	for name, addr := range map[string]string{
		"backplane_addr":         h.BackplaneAddr,
		"pdp_addr":               h.PDPAddr,
		"inference_gateway_addr": h.InferenceGatewayAddr,
	} {
		if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
			return HTTP{}, fmt.Errorf("config: http.%s %q is not host:port", name, addr)
		}
	}
	return h, nil
}

// pdpOnThisMachine is pdp's address for a process beside it.
func (h HTTP) pdpOnThisMachine() string {
	_, port, _ := net.SplitHostPort(h.PDPAddr)
	return "http://localhost:" + port
}
