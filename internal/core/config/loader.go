// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// Load constructs a Settings snapshot by reading JSON secrets from sm.
// Each section owns its own load<Name> function in its own file; this
// file only orchestrates them.
//
// A missing required key is a fatal startup error. A missing optional
// key silently falls back to the section's defaults.
func Load(sm secretmanagers.Manager) (*Settings, error) {
	pg, err := loadPostgres(sm)
	if err != nil {
		return nil, err
	}
	rmq, err := loadRabbitMQ(sm)
	if err != nil {
		return nil, err
	}
	app, err := loadApp(sm)
	if err != nil {
		return nil, err
	}
	httpCfg, err := loadHTTP(sm)
	if err != nil {
		return nil, err
	}
	cart, err := loadCartridges(sm)
	if err != nil {
		return nil, err
	}
	llmCfg, err := loadLLM(sm)
	if err != nil {
		return nil, err
	}
	oauthCfg, err := loadOAuth(sm, httpCfg)
	if err != nil {
		return nil, err
	}
	mfaCfg, err := loadMFA(sm)
	if err != nil {
		return nil, err
	}
	mailCfg, err := loadMail(sm)
	if err != nil {
		return nil, err
	}
	connCfg, err := loadConnectors(sm)
	if err != nil {
		return nil, err
	}
	itsmCfg, err := loadITSM(sm)
	if err != nil {
		return nil, err
	}
	workflowsCfg, err := loadWorkflows(sm)
	if err != nil {
		return nil, err
	}
	workersCfg, err := loadWorkers(sm)
	if err != nil {
		return nil, err
	}
	return &Settings{
		Postgres:   pg,
		RabbitMQ:   rmq,
		App:        app,
		HTTP:       httpCfg,
		Cartridges: cart,
		LLM:        llmCfg,
		OAuth:      oauthCfg,
		MFA:        mfaCfg,
		Mail:       mailCfg,
		Connectors: connCfg,
		ITSM:       itsmCfg,
		Workflows:  workflowsCfg,
		Workers:    workersCfg,
	}, nil
}

// decodeRequired reads sm[key] and JSON-decodes it into out. A missing
// key is a fatal error.
func decodeRequired(sm secretmanagers.Manager, key string, out any) error {
	raw, err := sm.Get(key)
	if err != nil {
		return fmt.Errorf("config: required secret %q: %w", key, err)
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return fmt.Errorf("config: decode secret %q: %w", key, err)
	}
	return nil
}

// decodeOptional reads sm[key] and JSON-decodes it into out. A missing
// key is silently ignored — out keeps the defaults the caller passed in.
func decodeOptional(sm secretmanagers.Manager, key string, out any) error {
	raw, err := sm.Get(key)
	if err != nil {
		if errors.Is(err, secretmanagers.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("config: optional secret %q: %w", key, err)
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return fmt.Errorf("config: decode secret %q: %w", key, err)
	}
	return nil
}
