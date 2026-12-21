// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

const (
	defaultLimit = 50
	maxLimit     = 500
	// claimWait is the longest a claim waits for a step.
	claimWait = 20 * time.Second
)

// RegisterRoutes mounts the workflows. product names the product whose
// token a request carries; viewer says whose workflows it may see and run.
func RegisterRoutes(g *echo.Group, svc *Service, product func(echo.Context) string, viewer func(echo.Context) Viewer) {
	h := handlers{svc: svc, product: product, viewer: viewer}
	g.GET("/workflows", h.list)
	g.GET("/workflows/:name", h.get)
	g.POST("/workflows/:name/runs", h.start)
	g.GET("/workflow-runs", h.runs)
	g.GET("/workflow-runs/:id", h.run)
	g.POST("/workflow-runs/:id/cancel", h.cancel)
	g.POST("/workflow-runs/:id/again", h.again)
	g.GET("/workflow-steps", h.steps)
	g.POST("/workflow-steps/:id/decision", h.decide)
	g.GET("/workflow-workers", h.workers)
	g.GET("/workflow-actions", h.actions)

	// What a product's worker asks.
	g.PUT("/workflow-actions/:product", h.declare)
	g.POST("/workflow-steps/claim", h.claim)
	g.POST("/workflow-steps/:id/heartbeat", h.heartbeat)
	g.POST("/workflow-steps/:id/result", h.result)
	g.POST("/workflow-events", h.event)
}

// RegisterWellKnownRoutes mounts what an editor checks a workflow's file
// by; it needs no token.
func RegisterWellKnownRoutes(e *echo.Echo, svc *Service) {
	e.GET("/.well-known/workflow-schema.json", func(c echo.Context) error {
		schema, err := svc.EditorSchema(c.Request().Context())
		return answer(c, http.StatusOK, schema, err)
	})
}

type handlers struct {
	svc     *Service
	product func(echo.Context) string
	viewer  func(echo.Context) Viewer
}

// shownTo is the product a list is narrowed to: the one asked for, and for
// a product always its own.
func (h handlers) shownTo(c echo.Context, asked string) string {
	if v := h.viewer(c); !v.All {
		if v.Product == "" {
			return "!nobody" // no client is called so: matches no workflow
		}
		return v.Product
	}
	return asked
}

func fail(c echo.Context, err error) error {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrUnfit):
		status = http.StatusBadRequest
	case errors.Is(err, ErrBroken):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrStale), errors.Is(err, ErrOver):
		status = http.StatusConflict
	}
	return c.JSON(status, map[string]string{"detail": err.Error()})
}

func answer(c echo.Context, status int, body any, err error) error {
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(status, body)
}

func bind(c echo.Context, in any) error {
	if c.Request().ContentLength == 0 {
		return nil
	}
	if err := (&echo.DefaultBinder{}).BindBody(c, in); err != nil {
		return fmt.Errorf("%w: the body does not read", ErrUnfit)
	}
	return nil
}

func idOf(c echo.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return id, ErrNotFound
	}
	return id, nil
}

func limitOf(c echo.Context) (int, error) {
	raw := c.QueryParam("limit")
	if raw == "" {
		return defaultLimit, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > maxLimit {
		return 0, fmt.Errorf("%w: limit is 1 to %d", ErrUnfit, maxLimit)
	}
	return n, nil
}

func (h handlers) list(c echo.Context) error {
	rows, err := h.svc.List(c.Request().Context(), h.shownTo(c, c.QueryParam("product")))
	items := make([]WorkflowView, 0, len(rows))
	for _, l := range rows {
		items = append(items, workflowView(l, h.svc.now()))
	}
	return answer(c, http.StatusOK, map[string]any{"items": items}, err)
}

func (h handlers) get(c echo.Context) error {
	l, err := h.svc.Get(c.Request().Context(), c.Param("name"), h.viewer(c))
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, WorkflowDetail{WorkflowView: workflowView(*l, h.svc.now()), Definition: l.Definition, Body: l.Body})
}

func (h handlers) start(c echo.Context) error {
	var in startPayload
	if err := bind(c, &in); err != nil {
		return fail(c, err)
	}
	cause := in.Cause
	if cause != "" {
		// One product's occasion is not another's.
		cause = h.product(c) + ":" + cause
	}
	v := h.viewer(c)
	run, started, err := h.svc.Start(c.Request().Context(), Start{
		Workflow: c.Param("name"), Args: in.Args, Trigger: startedBy(in.By), By: in.By, Cause: cause, For: &v,
	})
	if err != nil {
		return fail(c, err)
	}
	status := http.StatusCreated
	if !started {
		status = http.StatusOK
	}
	return c.JSON(status, brief(run))
}

func (h handlers) runs(c echo.Context) error {
	limit, err := limitOf(c)
	if err != nil {
		return fail(c, err)
	}
	q := c.QueryParams()
	f := RunFilter{
		Workflows: q["workflow"], Statuses: q["status"], Product: h.shownTo(c, c.QueryParam("product")),
		Arg: c.QueryParam("arg"), Values: q["value"], Newest: c.QueryParam("newest") == "true", Limit: limit + 1,
	}
	if f.Newest {
		f.Limit = limit
	}
	if raw := c.QueryParam("before"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return fail(c, fmt.Errorf("%w: before is a run's id", ErrUnfit))
		}
		f.Before = &id
	}
	rows, total, err := h.svc.Runs(c.Request().Context(), f)
	if err != nil {
		return fail(c, err)
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[limit-1].ID.String()
	}
	items := make([]*RunBrief, 0, len(rows))
	for _, r := range rows {
		items = append(items, brief(r))
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items, "total": total, "next": next})
}

func (h handlers) run(c echo.Context) error {
	id, err := idOf(c)
	if err != nil {
		return fail(c, err)
	}
	run, steps, err := h.svc.Run(c.Request().Context(), id, h.viewer(c))
	if err != nil {
		return fail(c, err)
	}
	v := RunView{RunBrief: *brief(run), Cartridge: run.Cartridge, Products: run.Products, Chain: run.Chain, Definition: run.Definition, Steps: []StepView{}}
	for _, s := range steps {
		v.Steps = append(v.Steps, stepView(s))
	}
	return c.JSON(http.StatusOK, v)
}

func (h handlers) cancel(c echo.Context) error {
	var in byPayload
	id, err := idOf(c)
	if err = errors.Join(err, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	run, err := h.svc.Cancel(c.Request().Context(), id, in.By, h.viewer(c))
	return answer(c, http.StatusOK, brief(run), err)
}

func (h handlers) again(c echo.Context) error {
	var in byPayload
	id, err := idOf(c)
	if err = errors.Join(err, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	run, err := h.svc.Again(c.Request().Context(), id, in.By, h.viewer(c))
	return answer(c, http.StatusCreated, brief(run), err)
}

// steps lists those that wait for an event or a person, or those one
// worker took.
func (h handlers) steps(c echo.Context) error {
	limit, err := limitOf(c)
	if err != nil {
		return fail(c, err)
	}
	f := StepFilter{Product: h.shownTo(c, c.QueryParam("product")), Owner: c.QueryParam("owner"), TakenBy: c.QueryParam("taken_by"), Limit: limit}
	f.Waiting = f.TakenBy == ""
	rows, total, err := h.svc.Steps(c.Request().Context(), f)
	items := make([]StepView, 0, len(rows))
	for _, s := range rows {
		items = append(items, stepView(s))
	}
	return answer(c, http.StatusOK, map[string]any{"items": items, "total": total}, err)
}

func (h handlers) decide(c echo.Context) error {
	var in decisionPayload
	id, err := idOf(c)
	if err = errors.Join(err, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	if strings.TrimSpace(in.By) == "" {
		return fail(c, fmt.Errorf("%w: by says who decides", ErrUnfit))
	}
	if err := h.svc.Decide(c.Request().Context(), id, in.By, in.Approved, h.viewer(c)); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h handlers) workers(c echo.Context) error {
	rows, err := h.svc.Workers(c.Request().Context())
	items := []WorkerView{}
	for _, w := range rows {
		if owner := c.QueryParam("owner"); owner == "" || owner == w.Owner {
			items = append(items, WorkerView{Owner: w.Owner, Name: w.Name, Labels: w.Labels, StartedAt: w.StartedAt, SeenAt: w.SeenAt, Online: h.svc.online(w)})
		}
	}
	return answer(c, http.StatusOK, map[string]any{"items": items}, err)
}

func (h handlers) actions(c echo.Context) error {
	rows, err := h.svc.Actions(c.Request().Context())
	items := make([]ActionView, 0, len(rows))
	for _, a := range rows {
		items = append(items, ActionView{Name: a.Name, Owner: a.Owner, About: a.About, ArgsSchema: a.ArgsSchema, ResultSchema: a.ResultSchema, Repeatable: a.Repeatable, Secrets: a.Secrets, Opens: a.Opens})
	}
	return answer(c, http.StatusOK, map[string]any{"items": items}, err)
}

func (h handlers) declare(c echo.Context) error {
	product := h.product(c)
	if product != c.Param("product") {
		return fail(c, ErrForbidden)
	}
	var in declarePayload
	if err := bind(c, &in); err != nil {
		return fail(c, err)
	}
	rows := make([]*Action, 0, len(in.Actions))
	for _, a := range in.Actions {
		rows = append(rows, &Action{Name: a.Name, About: a.About, ArgsSchema: a.ArgsSchema, ResultSchema: a.ResultSchema, Repeatable: a.Repeatable, Opens: a.Opens})
	}
	if err := h.svc.Declare(c.Request().Context(), product, rows); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// ours is the product asking; its worker carries out only its own steps.
func (h handlers) ours(c echo.Context) (string, error) {
	if p := h.product(c); p != "" && p != Own {
		return p, nil
	}
	return "", ErrForbidden
}

// claim hands out a step, waiting for one when there is none: 204 when
// none came.
func (h handlers) claim(c echo.Context) error {
	var in claimPayload
	product, err := h.ours(c)
	if err = errors.Join(err, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	ctx := c.Request().Context()
	if err := h.svc.Here(ctx, Worker{Owner: product, Name: in.Worker, Labels: in.Labels, StartedAt: in.StartedAt}); err != nil {
		return fail(c, err)
	}
	wait := claimWait
	if in.WaitSeconds != nil {
		wait = min(max(time.Duration(*in.WaitSeconds)*time.Second, 0), claimWait)
	}
	until := time.After(wait)
	for {
		step, err := h.svc.Claim(ctx, product, strings.TrimSpace(in.Worker), in.Labels)
		if err != nil {
			return fail(c, err)
		}
		if step != nil {
			return c.JSON(http.StatusOK, Work{
				Step: step.ID, Attempt: step.Attempt, Run: step.RunID, Name: step.Name, Action: step.Action,
				Args: step.Args, Deadline: step.Deadline, HeartbeatSeconds: int(HeardEvery / time.Second),
			})
		}
		select {
		case <-ctx.Done():
			return nil
		case <-until:
			return c.NoContent(http.StatusNoContent)
		case <-time.After(askEvery):
		}
	}
}

// heartbeat answers whether to go on: stop says the step is over, or
// another's.
func (h handlers) heartbeat(c echo.Context) error {
	var in heartbeatPayload
	product, err := h.ours(c)
	id, idErr := idOf(c)
	if err = errors.Join(err, idErr, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	ctx := c.Request().Context()
	if in.Worker != "" {
		if err := h.svc.Here(ctx, Worker{Owner: product, Name: in.Worker, Labels: in.Labels, StartedAt: in.StartedAt}); err != nil {
			return fail(c, err)
		}
	}
	err = h.svc.Heard(ctx, product, id, in.Attempt)
	stop := errors.Is(err, ErrStale)
	if stop {
		err = nil
	}
	return answer(c, http.StatusOK, map[string]bool{"stop": stop}, err)
}

func (h handlers) result(c echo.Context) error {
	var in resultPayload
	product, err := h.ours(c)
	id, idErr := idOf(c)
	if err = errors.Join(err, idErr, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	if err := h.svc.Done(c.Request().Context(), product, id, in.Attempt, Outcome{OK: in.OK, Result: in.Result, Error: in.Error}); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h handlers) event(c echo.Context) error {
	var in eventPayload
	product, err := h.ours(c)
	if err = errors.Join(err, bind(c, &in)); err != nil {
		return fail(c, err)
	}
	if in.ID == uuid.Nil {
		return fail(c, fmt.Errorf("%w: an event has an id: said twice, it is acted on once", ErrUnfit))
	}
	if err := h.svc.Publish(c.Request().Context(), product, in.ID, in.Event, in.Payload); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusAccepted)
}

// startedBy is what started a run a product asks for: the person it names,
// or, when it names none, something that happened there.
func startedBy(person string) string {
	if person == "" {
		return ByEvent
	}
	return ByHand
}
