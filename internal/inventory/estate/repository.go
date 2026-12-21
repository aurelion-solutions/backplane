// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Cursor is where a page of the feed ended: when its last object
// changed and its id — or where a read begins, with no id.
type Cursor struct {
	At time.Time `json:"at"`
	ID string    `json:"id"`
}

// SeenCursor is where a page of the sightings ended: when its last one
// was, of which object and by which source — or where a read begins,
// with neither.
type SeenCursor struct {
	At     time.Time `json:"at"`
	ID     string    `json:"id"`
	Source string    `json:"source"`
}

// Repository is the persistence contract of the slice. Every call runs
// inside db: a step's transaction, or the database itself for a read.
type Repository interface {
	// Objects returns the objects of these ids; an id nobody has is left out.
	Objects(ctx context.Context, db bun.IDB, ids []string) ([]*Object, error)
	// Found are the objects of the kinds that are there: not gone, and
	// not only expected.
	Found(ctx context.Context, db bun.IDB, kinds []string) ([]*Object, error)
	// Expected are the objects some product expects and that are not let go.
	Expected(ctx context.Context, db bun.IDB) ([]*Object, error)
	// SaveObjects writes each object in place of the row it had.
	SaveObjects(ctx context.Context, db bun.IDB, objects []*Object) error
	// Touch stamps these objects as changed now, by the database's clock.
	Touch(ctx context.Context, db bun.IDB, ids []string) error
	// Changed returns up to limit objects after the cursor — from the
	// first with none — in the order they last changed, then by id.
	Changed(ctx context.Context, db bun.IDB, after *Cursor, limit int) ([]*Object, error)
	// RenameSite writes a site's new name wherever the old one stands
	// and stamps the objects it stood on.
	RenameSite(ctx context.Context, db bun.IDB, from, to string) error

	// RelationsOf returns the relations of a kind with an end among ids.
	RelationsOf(ctx context.Context, db bun.IDB, ids []string, kind string) ([]*Relation, error)
	// RelationsFrom returns every relation from these objects, by kind
	// then the other end.
	RelationsFrom(ctx context.Context, db bun.IDB, ids []string) ([]*Relation, error)
	// SaveRelations writes each relation in place of the one with the
	// same ends and kind.
	SaveRelations(ctx context.Context, db bun.IDB, relations []*Relation) error
	// StaleRelations returns the relations source brought before a moment.
	StaleRelations(ctx context.Context, db bun.IDB, source string, before time.Time) ([]*Relation, error)
	DeleteRelations(ctx context.Context, db bun.IDB, relations []*Relation) error

	// Aliases returns the object each of these names is another name
	// of; a name that is none is left out.
	Aliases(ctx context.Context, db bun.IDB, names []string) (map[string]string, error)
	// SaveAliases keeps names of objects; a name given again names the
	// new object.
	SaveAliases(ctx context.Context, db bun.IDB, aliases map[string]string) error

	// SeenEver returns every stretch of these objects, by object, then
	// when it began, then source.
	SeenEver(ctx context.Context, db bun.IDB, ids []string) ([]*Presence, error)
	// SeenLately returns up to limit of the stretches still open after
	// the cursor — from the first with none — in the order each was
	// last seen, then by object and source.
	SeenLately(ctx context.Context, db bun.IDB, after *SeenCursor, limit int) ([]*Presence, error)
	// Seen returns the stretches still open of these objects.
	Seen(ctx context.Context, db bun.IDB, ids []string) ([]*Presence, error)
	// StalePresence returns the open stretches of source last seen
	// before a moment.
	StalePresence(ctx context.Context, db bun.IDB, source string, before time.Time) ([]*Presence, error)
	SavePresence(ctx context.Context, db bun.IDB, stretches []*Presence) error

	// Packages returns what these objects have now, by object, name,
	// version and architecture.
	Packages(ctx context.Context, db bun.IDB, ids []string) ([]*Package, error)
	// SetPackages replaces what an object has.
	SetPackages(ctx context.Context, db bun.IDB, id string, packages []*Package) error
	// ImagePackages returns, for each of these image ids, the packages
	// of the container last seen running it that came with packages; an
	// image nobody read is left out.
	ImagePackages(ctx context.Context, db bun.IDB, images []string) (map[string][]*Package, error)

	// Labels returns the labels of these objects, by object then key; an
	// object with none is left out.
	Labels(ctx context.Context, db bun.IDB, ids []string) (map[string]map[string]string, error)
	// SaveLabels writes each label in place of the one its key had.
	SaveLabels(ctx context.Context, db bun.IDB, labels []*Label) error
	// DeleteLabels takes these off, by object and key.
	DeleteLabels(ctx context.Context, db bun.IDB, labels []*Label) error

	Wait(ctx context.Context, db bun.IDB, relations []*Waiting) error
	// WaitingOn returns the waiting relations with an end among names.
	WaitingOn(ctx context.Context, db bun.IDB, names []string) ([]*Waiting, error)
	Unwait(ctx context.Context, db bun.IDB, relations []*Waiting) error

	// Landings returns the record of each of these tasks that has one.
	Landings(ctx context.Context, db bun.IDB, tasks []uuid.UUID) ([]*Landed, error)
	// Landed reports which of these tasks were taken in already.
	Landed(ctx context.Context, db bun.IDB, tasks []uuid.UUID) (map[uuid.UUID]bool, error)
	MarkLanded(ctx context.Context, db bun.IDB, landed *Landed) error
	// ReadTo is the moment the reading of ended tasks got to; zero
	// before the first.
	ReadTo(ctx context.Context, db bun.IDB) (time.Time, error)
	SetReadTo(ctx context.Context, db bun.IDB, to time.Time) error
}

// BunRepository is the Postgres-backed Repository.
type BunRepository struct{}

// NewBunRepository builds a Repository.
func NewBunRepository() *BunRepository { return &BunRepository{} }

// Objects implements Repository.
func (BunRepository) Objects(ctx context.Context, db bun.IDB, ids []string) ([]*Object, error) {
	out := []*Object{}
	if len(ids) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).Where("id IN (?)", bun.List(ids)).Scan(ctx)
	return out, err
}

// Found implements Repository.
func (BunRepository) Found(ctx context.Context, db bun.IDB, kinds []string) ([]*Object, error) {
	out := []*Object{}
	err := db.NewSelect().Model(&out).Where("kind IN (?)", bun.List(kinds)).Where("NOT gone").Where("expected_by = ''").Scan(ctx)
	return out, err
}

// Expected implements Repository.
func (BunRepository) Expected(ctx context.Context, db bun.IDB) ([]*Object, error) {
	out := []*Object{}
	err := db.NewSelect().Model(&out).Where("expected_by <> ''").Where("NOT gone").Scan(ctx)
	return out, err
}

// SaveObjects implements Repository.
func (BunRepository) SaveObjects(ctx context.Context, db bun.IDB, objects []*Object) error {
	if len(objects) == 0 {
		return nil
	}
	for _, o := range objects {
		if o.ExpectedNames == nil {
			o.ExpectedNames = []string{}
		}
	}
	// changed_at is the database's to write: its default on a new row, Touch after.
	_, err := db.NewInsert().Model(&objects).ExcludeColumn("changed_at").
		On("CONFLICT (id) DO UPDATE").
		Set("kind = EXCLUDED.kind").
		Set("name = EXCLUDED.name").
		Set("site = EXCLUDED.site").
		Set("attrs = EXCLUDED.attrs").
		Set("given_site = EXCLUDED.given_site").
		Set("given_by = EXCLUDED.given_by").
		Set("given_at = EXCLUDED.given_at").
		Set("expected_by = EXCLUDED.expected_by").
		Set("expected_names = EXCLUDED.expected_names").
		Set("gone = EXCLUDED.gone").
		Set("last_seen_at = EXCLUDED.last_seen_at").
		Exec(ctx)
	return err
}

// Touch implements Repository.
func (BunRepository) Touch(ctx context.Context, db bun.IDB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := db.NewUpdate().Model((*Object)(nil)).
		Set("changed_at = clock_timestamp()").
		Where("id IN (?)", bun.List(ids)).
		Exec(ctx)
	return err
}

// Changed implements Repository.
func (BunRepository) Changed(ctx context.Context, db bun.IDB, after *Cursor, limit int) ([]*Object, error) {
	out := []*Object{}
	q := db.NewSelect().Model(&out).OrderExpr(`changed_at ASC, id COLLATE "C" ASC`).Limit(limit)
	if after != nil {
		q = q.Where(`(changed_at, id COLLATE "C") > (?, ? COLLATE "C")`, after.At, after.ID)
	}
	err := q.Scan(ctx)
	return out, err
}

// RenameSite implements Repository.
func (BunRepository) RenameSite(ctx context.Context, db bun.IDB, from, to string) error {
	_, err := db.NewUpdate().Model((*Object)(nil)).
		Set("site = CASE WHEN site = ? THEN ? ELSE site END", from, to).
		Set("given_site = CASE WHEN given_site = ? THEN ? ELSE given_site END", from, to).
		Set("changed_at = CASE WHEN site = ? THEN clock_timestamp() ELSE changed_at END", from).
		Where("site = ? OR given_site = ?", from, from).
		Exec(ctx)
	return err
}

// RelationsOf implements Repository.
func (BunRepository) RelationsOf(ctx context.Context, db bun.IDB, ids []string, kind string) ([]*Relation, error) {
	out := []*Relation{}
	if len(ids) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).
		Where("kind = ?", kind).
		Where("(from_id IN (?) OR to_id IN (?))", bun.List(ids), bun.List(ids)).
		Scan(ctx)
	return out, err
}

// RelationsFrom implements Repository.
func (BunRepository) RelationsFrom(ctx context.Context, db bun.IDB, ids []string) ([]*Relation, error) {
	out := []*Relation{}
	if len(ids) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).
		Where("from_id IN (?)", bun.List(ids)).
		OrderExpr(`from_id COLLATE "C", kind COLLATE "C", to_id COLLATE "C"`).
		Scan(ctx)
	return out, err
}

// SaveRelations implements Repository.
func (BunRepository) SaveRelations(ctx context.Context, db bun.IDB, relations []*Relation) error {
	if len(relations) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&relations).
		On("CONFLICT (from_id, to_id, kind) DO UPDATE").
		Set("attrs = EXCLUDED.attrs").
		Set("source = EXCLUDED.source").
		Set("seen_at = EXCLUDED.seen_at").
		Exec(ctx)
	return err
}

// StaleRelations implements Repository.
func (BunRepository) StaleRelations(ctx context.Context, db bun.IDB, source string, before time.Time) ([]*Relation, error) {
	out := []*Relation{}
	err := db.NewSelect().Model(&out).Where("source = ?", source).Where("seen_at < ?", before).Scan(ctx)
	return out, err
}

// DeleteRelations implements Repository.
func (BunRepository) DeleteRelations(ctx context.Context, db bun.IDB, relations []*Relation) error {
	if len(relations) == 0 {
		return nil
	}
	_, err := db.NewDelete().Model(&relations).WherePK().Exec(ctx)
	return err
}

type alias struct {
	bun.BaseModel `bun:"table:estate_aliases,alias:ea"`

	Alias    string `bun:"alias,pk"`
	ObjectID string `bun:"object_id,notnull"`
}

// Aliases implements Repository.
func (BunRepository) Aliases(ctx context.Context, db bun.IDB, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	rows := []*alias{}
	if err := db.NewSelect().Model(&rows).Where("alias IN (?)", bun.List(names)).Scan(ctx); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.Alias] = r.ObjectID
	}
	return out, nil
}

// SaveAliases implements Repository.
func (BunRepository) SaveAliases(ctx context.Context, db bun.IDB, aliases map[string]string) error {
	if len(aliases) == 0 {
		return nil
	}
	rows := make([]*alias, 0, len(aliases))
	for name, id := range aliases {
		rows = append(rows, &alias{Alias: name, ObjectID: id})
	}
	_, err := db.NewInsert().Model(&rows).
		On("CONFLICT (alias) DO UPDATE").Set("object_id = EXCLUDED.object_id").
		Exec(ctx)
	return err
}

// Seen implements Repository.
func (BunRepository) Seen(ctx context.Context, db bun.IDB, ids []string) ([]*Presence, error) {
	out := []*Presence{}
	if len(ids) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).Where("object_id IN (?)", bun.List(ids)).Where("until IS NULL").Scan(ctx)
	return out, err
}

// SeenEver implements Repository.
func (BunRepository) SeenEver(ctx context.Context, db bun.IDB, ids []string) ([]*Presence, error) {
	out := []*Presence{}
	if len(ids) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).Where("object_id IN (?)", bun.List(ids)).
		OrderExpr(`object_id COLLATE "C", since, source COLLATE "C"`).Scan(ctx)
	return out, err
}

// SeenLately implements Repository.
func (BunRepository) SeenLately(ctx context.Context, db bun.IDB, after *SeenCursor, limit int) ([]*Presence, error) {
	out := []*Presence{}
	q := db.NewSelect().Model(&out).Where("until IS NULL").
		OrderExpr(`seen_at ASC, object_id COLLATE "C" ASC, source COLLATE "C" ASC`).Limit(limit)
	if after != nil {
		q = q.Where(`(seen_at, object_id COLLATE "C", source COLLATE "C") > (?, ? COLLATE "C", ? COLLATE "C")`,
			after.At, after.ID, after.Source)
	}
	err := q.Scan(ctx)
	return out, err
}

// StalePresence implements Repository.
func (BunRepository) StalePresence(ctx context.Context, db bun.IDB, source string, before time.Time) ([]*Presence, error) {
	out := []*Presence{}
	err := db.NewSelect().Model(&out).
		Where("source = ?", source).Where("until IS NULL").Where("seen_at < ?", before).
		Scan(ctx)
	return out, err
}

// SavePresence implements Repository.
func (BunRepository) SavePresence(ctx context.Context, db bun.IDB, stretches []*Presence) error {
	if len(stretches) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&stretches).
		On("CONFLICT (object_id, source, since) DO UPDATE").
		Set("until = EXCLUDED.until").
		Set("seen_at = EXCLUDED.seen_at").
		Exec(ctx)
	return err
}

const packageOrder = `object_id COLLATE "C", name COLLATE "C", version COLLATE "C", arch COLLATE "C"`

// Packages implements Repository.
func (BunRepository) Packages(ctx context.Context, db bun.IDB, ids []string) ([]*Package, error) {
	out := []*Package{}
	if len(ids) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).Where("object_id IN (?)", bun.List(ids)).OrderExpr(packageOrder).Scan(ctx)
	return out, err
}

// SetPackages implements Repository.
func (BunRepository) SetPackages(ctx context.Context, db bun.IDB, id string, packages []*Package) error {
	if _, err := db.NewDelete().Model((*Package)(nil)).Where("object_id = ?", id).Exec(ctx); err != nil {
		return err
	}
	if len(packages) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&packages).Exec(ctx)
	return err
}

// ImagePackages implements Repository.
func (r BunRepository) ImagePackages(ctx context.Context, db bun.IDB, images []string) (map[string][]*Package, error) {
	out := map[string][]*Package{}
	if len(images) == 0 {
		return out, nil
	}
	var last []struct {
		Image string `bun:"image"`
		ID    string `bun:"id"`
	}
	err := db.NewSelect().Model((*Object)(nil)).
		ColumnExpr("DISTINCT ON (attrs->>'imageId') attrs->>'imageId' AS image, id").
		Where("kind = 'container'").
		Where("attrs->>'imageId' IN (?)", bun.List(images)).
		Where("attrs->'packages' IS NOT NULL").
		OrderExpr("attrs->>'imageId', last_seen_at DESC").
		Scan(ctx, &last)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(last))
	imageOf := map[string]string{}
	for _, l := range last {
		ids = append(ids, l.ID)
		imageOf[l.ID] = l.Image
		out[l.Image] = []*Package{}
	}
	held, err := r.Packages(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range held {
		out[imageOf[p.ObjectID]] = append(out[imageOf[p.ObjectID]], p)
	}
	return out, nil
}

// Labels implements Repository.
func (BunRepository) Labels(ctx context.Context, db bun.IDB, ids []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows := []*Label{}
	if err := db.NewSelect().Model(&rows).Where("object_id IN (?)", bun.List(ids)).Scan(ctx); err != nil {
		return nil, err
	}
	for _, l := range rows {
		if out[l.ObjectID] == nil {
			out[l.ObjectID] = map[string]string{}
		}
		out[l.ObjectID][l.Key] = l.Value
	}
	return out, nil
}

// SaveLabels implements Repository.
func (BunRepository) SaveLabels(ctx context.Context, db bun.IDB, labels []*Label) error {
	if len(labels) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&labels).
		On("CONFLICT (object_id, key) DO UPDATE").Set("value = EXCLUDED.value").
		Exec(ctx)
	return err
}

// DeleteLabels implements Repository.
func (BunRepository) DeleteLabels(ctx context.Context, db bun.IDB, labels []*Label) error {
	if len(labels) == 0 {
		return nil
	}
	_, err := db.NewDelete().Model(&labels).WherePK().Exec(ctx)
	return err
}

// Wait implements Repository.
func (BunRepository) Wait(ctx context.Context, db bun.IDB, relations []*Waiting) error {
	if len(relations) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&relations).
		On("CONFLICT (from_id, to_id, kind) DO UPDATE").
		Set("attrs = EXCLUDED.attrs").
		Set("source = EXCLUDED.source").
		Set("at = EXCLUDED.at").
		Exec(ctx)
	return err
}

// WaitingOn implements Repository.
func (BunRepository) WaitingOn(ctx context.Context, db bun.IDB, names []string) ([]*Waiting, error) {
	out := []*Waiting{}
	if len(names) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).
		Where("(from_id IN (?) OR to_id IN (?))", bun.List(names), bun.List(names)).
		Scan(ctx)
	return out, err
}

// Unwait implements Repository.
func (BunRepository) Unwait(ctx context.Context, db bun.IDB, relations []*Waiting) error {
	if len(relations) == 0 {
		return nil
	}
	_, err := db.NewDelete().Model(&relations).WherePK().Exec(ctx)
	return err
}

// Landed implements Repository.
func (BunRepository) Landed(ctx context.Context, db bun.IDB, tasks []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(tasks) == 0 {
		return out, nil
	}
	var ids []uuid.UUID
	err := db.NewSelect().Model((*Landed)(nil)).Column("task_id").Where("task_id IN (?)", bun.List(tasks)).Scan(ctx, &ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Landings implements Repository.
func (BunRepository) Landings(ctx context.Context, db bun.IDB, tasks []uuid.UUID) ([]*Landed, error) {
	out := []*Landed{}
	if len(tasks) == 0 {
		return out, nil
	}
	err := db.NewSelect().Model(&out).Where("task_id IN (?)", bun.List(tasks)).Order("landed_at", "task_id").Scan(ctx)
	return out, err
}

// MarkLanded implements Repository.
func (BunRepository) MarkLanded(ctx context.Context, db bun.IDB, landed *Landed) error {
	_, err := db.NewInsert().Model(landed).On("CONFLICT (task_id) DO NOTHING").Exec(ctx)
	return err
}

type reading struct {
	bun.BaseModel `bun:"table:estate_reading,alias:erd"`

	One     bool      `bun:"one,pk"`
	EndedTo time.Time `bun:"ended_to,notnull"`
}

// ReadTo implements Repository.
func (BunRepository) ReadTo(ctx context.Context, db bun.IDB) (time.Time, error) {
	row := &reading{}
	err := db.NewSelect().Model(row).Where("one").Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	return row.EndedTo, err
}

// SetReadTo implements Repository.
func (BunRepository) SetReadTo(ctx context.Context, db bun.IDB, to time.Time) error {
	_, err := db.NewInsert().Model(&reading{One: true, EndedTo: to}).
		On("CONFLICT (one) DO UPDATE").Set("ended_to = EXCLUDED.ended_to").
		Exec(ctx)
	return err
}
