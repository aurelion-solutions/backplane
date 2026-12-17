// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_apply

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/accounts"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
)

// source is what an account the backplane made is kept as coming from.
const source = "access_apply"

// lateFailures is how many times an item that waited for its day may fail
// before it is left to a person: a day of every quarter of an hour.
const lateFailures = 96

// ErrNoConnectors says this process cannot sign tasks for connectors.
var ErrNoConnectors = errors.New("the connector signing key is not in this worker's settings (connectors.signing_key_b64)")

// Accounts keeps what was done to an account.
type Accounts interface {
	Provisioned(ctx context.Context, db bun.IDB, a *accounts.Account) error
}

// Initiatives reads what gives a principal its accounts.
type Initiatives interface {
	List(ctx context.Context, db bun.IDB, f initiatives.ListFilter) ([]*initiatives.Initiative, int, error)
}

// Principals reads a principal.
type Principals interface {
	GetByID(ctx context.Context, id uuid.UUID) (*principals.Principal, error)
}

// Lock keeps two goes at one principal apart. It returns once nobody else
// is at it; free lets the next one in.
type Lock func(ctx context.Context, principalID uuid.UUID) (free func(), err error)

// Deps wires the engine.
type Deps struct {
	InTx        access_plans.InTx
	Lock        Lock
	Plans       *access_plans.Service
	Initiatives Initiatives
	Principals  Principals
	Accounts    Accounts
	// Tasks is nil when the process has no key to sign them with.
	Tasks Tasks
	Now   func() time.Time
	// AskEvery is how often a sent task is asked about.
	AskEvery time.Duration
}

// Engine carries plans out.
type Engine struct{ d Deps }

// New constructs the engine.
func New(d Deps) *Engine {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.AskEvery == 0 {
		d.AskEvery = askEvery
	}
	return &Engine{d: d}
}

// Run carries out the items of the plan whose time has come, those that
// failed before among them. One that fails does not keep the others from
// being done; the plan returned says how each ended.
//
// ErrNotApproved and ErrSuperseded of access_plans refuse the plan whole.
func (e *Engine) Run(ctx context.Context, planID uuid.UUID) (*access_plans.Plan, error) {
	if e.d.Tasks == nil {
		return nil, ErrNoConnectors
	}
	plan, err := e.d.Plans.MayStart(ctx, planID)
	if err != nil {
		return nil, err
	}
	free, err := e.d.Lock(ctx, plan.PrincipalID)
	if err != nil {
		return nil, fmt.Errorf("access_apply: lock principal %s: %w", plan.PrincipalID, err)
	}
	defer free()
	// Read again: whoever held the lock may have done it or replaced it.
	if plan, err = e.d.Plans.MayStart(ctx, planID); err != nil {
		return nil, err
	}
	for _, item := range plan.Items {
		if !item.Due(e.d.Now()) {
			continue
		}
		if err := e.item(ctx, plan, item); err != nil {
			if ctx.Err() != nil {
				return nil, err // being stopped is not the item's failure
			}
			if err := e.d.Plans.End(ctx, item, access_plans.ItemFailed, err.Error(), nil); err != nil {
				return nil, err
			}
		}
	}
	return plan, e.d.Plans.Settle(ctx, plan)
}

// RunDue carries out every plan with an item whose day has come.
func (e *Engine) RunDue(ctx context.Context) (plans []*access_plans.Plan, err error) {
	ids, err := e.d.Plans.Due(ctx, lateFailures)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		p, err := e.Run(ctx, id)
		if errors.Is(err, access_plans.ErrSuperseded) {
			continue
		}
		if err != nil {
			return plans, fmt.Errorf("plan %s: %w", id, err)
		}
		plans = append(plans, p)
	}
	return plans, nil
}

// item does one item. An error is why it failed.
func (e *Engine) item(ctx context.Context, plan *access_plans.Plan, item *access_plans.Item) error {
	wanted, err := e.wanted(ctx, plan.PrincipalID, item.ApplicationID)
	if err != nil {
		return err
	}
	if wanted != goal(item.Operation) {
		return e.d.Plans.End(ctx, item, access_plans.ItemDropped, "no longer wanted: since the plan was made, what gives the account has changed", nil)
	}
	sys := system{tasks: e.d.Tasks, every: e.d.AskEvery, app: item.Application, plan: plan.ID.String()}
	begun := item.Asked
	if item.Operation == access_plans.OpCreate && !begun {
		if begun, err = e.d.Plans.Begun(ctx, item, plan.PrincipalID); err != nil {
			return err
		}
	}
	now, err := sys.look(ctx, item.Username)
	if err != nil {
		return err
	}
	switch item.Operation {
	case access_plans.OpCreate:
		if now != nil && !begun {
			return fmt.Errorf("there is an account %s already, and it is not known to be this person's", item.Username)
		}
	case access_plans.OpBlock, access_plans.OpUnblock:
		if now == nil {
			return fmt.Errorf("there is no account %s", item.Username)
		}
	}
	if !reached(item.Operation, now) {
		// Kept before it is sent: after a crash the account is known to be ours.
		if err := e.d.Plans.Begin(ctx, item); err != nil {
			return err
		}
		account := maps.Clone(item.Descriptor)
		if account == nil {
			account = map[string]any{}
		}
		account["username"] = item.Username
		if _, err := sys.do(ctx, operations[item.Operation], account); err != nil {
			return err
		}
		if now, err = sys.look(ctx, item.Username); err != nil {
			return fmt.Errorf("done by the connector's word, and not seen: %w", err)
		}
		if !reached(item.Operation, now) {
			return fmt.Errorf("the connector says it did %s, and the account is as it was", operations[item.Operation])
		}
	}
	return e.d.Plans.End(ctx, item, access_plans.ItemDone, "", func(ctx context.Context, db bun.IDB) error {
		return e.d.Accounts.Provisioned(ctx, db, kept(plan.PrincipalID, item, now, e.d.Now()))
	})
}

// wanted is what the account is to be by the initiatives there are now.
func (e *Engine) wanted(ctx context.Context, principalID, applicationID uuid.UUID) (string, error) {
	p, err := e.d.Principals.GetByID(ctx, principalID)
	if err != nil {
		return "", fmt.Errorf("principal %s: %w", principalID, err)
	}
	var rows []*initiatives.Initiative
	err = e.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		rows, _, err = e.d.Initiatives.List(ctx, db, initiatives.ListFilter{PrincipalID: &principalID, ApplicationID: &applicationID, Standing: true})
		return err
	})
	if err != nil {
		return "", fmt.Errorf("initiatives: %w", err)
	}
	state, _ := initiatives.Wanted(rows, applicationID, e.d.Now(), p.IsLocked)
	return state, nil
}

// goal is the state an operation brings an account to.
func goal(operation string) string {
	switch operation {
	case access_plans.OpBlock:
		return initiatives.StateBlocked
	case access_plans.OpDelete:
		return initiatives.StateNone
	}
	return initiatives.StateActive
}

// reached says whether the account is as the operation leaves it.
func reached(operation string, a *seen) bool {
	switch goal(operation) {
	case initiatives.StateBlocked:
		return a != nil && !a.IsActive
	case initiatives.StateNone:
		return a == nil
	}
	return a != nil && a.IsActive
}

func kept(principalID uuid.UUID, item *access_plans.Item, now *seen, at time.Time) *accounts.Account {
	a := &accounts.Account{
		ID: uuid.New(), ApplicationID: item.ApplicationID, PrincipalID: &principalID,
		Username: item.Username, ExternalID: item.Username, Source: source,
		EffectiveState: accounts.StateNotExist, CreatedAt: at, UpdatedAt: at,
	}
	if now == nil {
		return a
	}
	a.Username, a.EffectiveState = now.Username, accounts.StateBlocked
	if now.ID != "" {
		a.ExternalID = now.ID
	}
	if now.IsActive {
		a.EffectiveState = accounts.StateActive
	}
	if v, ok := item.Descriptor["email"].(string); ok {
		a.Email = &v
	}
	if v, ok := item.Descriptor["display_name"].(string); ok {
		a.DisplayName = &v
	}
	return a
}
