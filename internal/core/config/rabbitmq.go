// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"fmt"
	"net/url"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// RabbitMQ holds AMQP connection parameters and exchange names.
//
// The connector queues are the backplane's own. Anything else that
// reads the same exchanges on the same broker needs queues of its own:
// two readers of one queue each get only part of the messages.
type RabbitMQ struct {
	Host                        string `json:"host"`
	Port                        int    `json:"port"`
	Username                    string `json:"username"`
	Password                    string `json:"password"`
	EventsExchange              string `json:"events_exchange"`
	LogsExchange                string `json:"logs_exchange"`
	ConnectorTasksExchange      string `json:"connector_tasks_exchange"`
	ConnectorResultsExchange    string `json:"connector_results_exchange"`
	ConnectorResultsQueue       string `json:"connector_results_queue"`
	ConnectorHeartbeatsExchange string `json:"connector_heartbeats_exchange"`
	ConnectorHeartbeatsQueue    string `json:"connector_heartbeats_queue"`
	ConnectorPackagesExchange   string `json:"connector_packages_exchange"`
	MatcherQueue                string `json:"matcher_queue"`
}

// DefaultRabbitMQ returns local-dev defaults aligned with kernel.
func DefaultRabbitMQ() RabbitMQ {
	return RabbitMQ{
		Host:                        "localhost",
		Port:                        5672,
		Username:                    "guest",
		Password:                    "guest",
		EventsExchange:              "au.events",
		LogsExchange:                "au.logs",
		ConnectorTasksExchange:      "au.connectors.tasks",
		ConnectorResultsExchange:    "au.connectors.results",
		ConnectorResultsQueue:       "au.connectors.backplane.results",
		ConnectorHeartbeatsExchange: "au.connectors.heartbeats",
		ConnectorHeartbeatsQueue:    "au.connectors.backplane.heartbeats",
		ConnectorPackagesExchange:   "au.connectors.packages",
		MatcherQueue:                "au.orchestrator.matcher",
	}
}

// URL renders an AMQP URI suitable for amqp.Dial.
func (r RabbitMQ) URL() string {
	u := &url.URL{
		Scheme: "amqp",
		User:   url.UserPassword(r.Username, r.Password),
		Host:   fmt.Sprintf("%s:%d", r.Host, r.Port),
		Path:   "/",
	}
	return u.String()
}

func loadRabbitMQ(sm secretmanagers.Manager) (RabbitMQ, error) {
	r := DefaultRabbitMQ()
	if err := decodeRequired(sm, "rabbitmq", &r); err != nil {
		return RabbitMQ{}, err
	}
	return r, nil
}
