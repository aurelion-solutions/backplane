// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wiring

import (
	"fmt"
	"os"
)

// InstanceName tells one running process from another of the same program:
// this host — in Kubernetes, the pod — and the process on it.
func InstanceName() (string, error) {
	host, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("the name of this host: %w", err)
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid()), nil
}
