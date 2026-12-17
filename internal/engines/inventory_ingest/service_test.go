// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_ingest_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/engines/inventory_ingest"
	"github.com/aurelion-solutions/backplane/internal/platform/storage"
)

// knowingLake already holds every record as it is.
type knowingLake struct{ written []map[string]any }

func (l *knowingLake) AntiJoin(context.Context, string, []storage.Candidate) (storage.AntiJoinResult, error) {
	return storage.AntiJoinResult{}, nil
}

func (l *knowingLake) WriteBatch(_ context.Context, _ string, records []map[string]any) (string, error) {
	l.written = records
	return "batch", nil
}

type batches struct{}

func (batches) Insert(context.Context, *inventory_ingest.IngestBatch) error { return nil }
func (batches) GetByID(context.Context, uuid.UUID) (*inventory_ingest.IngestBatch, error) {
	return nil, nil
}
func (batches) List(context.Context, int, int) ([]*inventory_ingest.IngestBatch, int, error) {
	return nil, 0, nil
}

func TestRecordsTheLakeAlreadyHolds(t *testing.T) {
	for name, tc := range map[string]struct {
		writeUnchanged bool
		want           int
	}{
		"are left out of a batch":                       {false, 0},
		"are written again when the caller asks for it": {true, 2},
	} {
		t.Run(name, func(t *testing.T) {
			lake := &knowingLake{}
			svc := inventory_ingest.NewService(inventory_ingest.Deps{Repo: batches{}, Lake: lake})
			res, err := svc.Process(context.Background(), inventory_ingest.Request{
				Source: "file", DatasetType: "person", SkipEvent: true, WriteUnchanged: tc.writeUnchanged,
				Records: []map[string]any{{"external_id": "a"}, {"external_id": "b"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(lake.written) != tc.want || res.Written != tc.want || (res.LakeRef != nil) != (tc.want > 0) {
				t.Fatalf("wrote %d records, answered %d, want %d", len(lake.written), res.Written, tc.want)
			}
		})
	}
}
