// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package send ships the pipeline action connectors.send: one task for
// each application named, or for every application in service that
// carries the tags named. Each task goes to the connector the
// application's own tags choose, with its whole input.
//
// It is how a walk comes round on a schedule: a pipeline with a
// schedule trigger and this one step.
//
//	pipeline:
//	  name: estate.collect
//	  version: 1
//	  schema_version: 1
//	  triggers:
//	    - type: schedule
//	      every: 24h
//	  steps:
//	    - name: walk
//	      engine: connectors
//	      action: send
//	      args:
//	        operation: collect
//	        tags: [linux, msk]    # or  applications: [web01, web02]
//
// The step is over as soon as the tasks are out; what the connectors
// answer is kept by the tasks slice under the pipeline run's id as the
// correlation id. An application no task went out for is named in the
// step's result and does not stop the others.
//
// The step runs in the worker, which signs tasks with the backplane's
// key: a worker without connectors.signing_key_b64 in its settings
// fails the step and says so.
package send
