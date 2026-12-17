// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"fmt"

	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// ITSMLocal is the backend that is none: the backplane keeps the incidents
// itself.
const ITSMLocal = "local"

// ITSM names who keeps the incidents: the backplane itself, or an outside
// system (internal/platform/itsm), whose incidents it keeps copies of.
// Read from the secret "itsm"; without one the backplane keeps them.
type ITSM struct {
	// Provider is the entry of Profiles in use.
	Provider string                 `json:"provider"`
	Profiles map[string]ITSMProfile `json:"profiles"`
}

// ITSMProfile is one named backend, with the settings it reads.
type ITSMProfile struct {
	// Backend is ITSMLocal, "jira", "servicenow" or "bmc".
	Backend    string                `json:"backend"`
	Jira       itsm.JiraConfig       `json:"jira"`
	ServiceNow itsm.ServiceNowConfig `json:"servicenow"`
	BMC        itsm.BMCConfig        `json:"bmc"`
}

// DefaultITSM has the backplane keep the incidents.
func DefaultITSM() ITSM {
	return ITSM{Provider: ITSMLocal, Profiles: map[string]ITSMProfile{ITSMLocal: {Backend: ITSMLocal}}}
}

// Active returns the entry in use.
func (i ITSM) Active() (ITSMProfile, error) {
	p, ok := i.Profiles[i.Provider]
	if !ok {
		return ITSMProfile{}, fmt.Errorf("config: itsm provider %q not found in profiles", i.Provider)
	}
	return p, nil
}

func loadITSM(sm secretmanagers.Manager) (ITSM, error) {
	i := DefaultITSM()
	err := decodeOptional(sm, "itsm", &i)
	return i, err
}
