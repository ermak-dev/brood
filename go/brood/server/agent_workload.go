package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/gitorigin"
	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/store"
)

type workloadOperation struct {
	server       *Server
	context      context.Context
	swarm        app.Swarm
	pool         store.Pool
	name, action string
	actor        store.Agent
	saved        store.Agent
	userID       string
	rolloutImage string
	role         string
	model        string
	parent       *store.Agent
	origin       string
	noSecrets    bool
	// intent сохраняется до commit и запуска PVE отдельно от saved: запись
	// задачи может вернуть пустой actor, но не отменяет принятое намерение.
	intent store.Agent
}

// agentReservations перечисляет доли всех существующих агентов живых роёв,
// включая остановленные: по ним считается занятое лимитов проекта.
func (s *Server) agentReservations(ctx context.Context, swarms []app.Swarm) ([]app.ActorReservation, error) {
	out := []app.ActorReservation{}
	for _, sw := range swarms {
		if sw.State == app.StateDeleted {
			continue
		}
		rows, err := s.store.ListAgents(ctx, sw.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range rows {
			if a.Phase == "deleted" {
				continue
			}
			out = append(out, app.ActorReservation{SwarmID: sw.ID, Name: a.Name, CPUMillicores: a.Resources.CPUMillicores, MemoryBytes: a.Resources.MemoryBytes})
		}
	}
	return out, nil
}

func (o *workloadOperation) authorize() error {
	// Namespace — сетевое чтение: полномочия могли отозвать, пока оно шло.
	userID := o.userID
	if userID == "" {
		user, ok := auth.UserFromContext(o.context)
		if !ok {
			return app.ErrNotAllowed
		}
		userID = user.ID
	}
	if o.parent != nil {
		if err := o.authorizeParent(o.context); err != nil {
			return err
		}
	}
	allowed, err := o.server.app.Can(o.context, userID, app.ActionManageSwarm, app.SwarmRes(o.swarm.ID))
	if err != nil {
		return err
	}
	if !allowed {
		return app.ErrNotAllowed
	}
	if !commandSessionValid(o.context) {
		return app.ErrNotAllowed
	}
	return o.context.Err()
}

func (o *workloadOperation) authorizeParent(ctx context.Context) error {
	if o.parent == nil {
		return nil
	}
	current, _, err := o.server.provider.authorizeCommandActorDurable(ctx, *o.parent)
	if err != nil {
		return err
	}
	permission := o.action
	switch permission {
	case "create":
		permission = "add"
	case "delete":
		permission = "rm"
	}
	return o.server.provider.authorizeGuestPermission(ctx, current, permission)
}

// authorizeIntent проверяет права по тому же snapshot, в котором сохраняется намерение.
func (o *workloadOperation) authorizeIntent(ctx context.Context) error {
	userID := o.userID
	if userID == "" {
		user, ok := auth.UserFromContext(ctx)
		if !ok {
			return app.ErrNotAllowed
		}
		userID = user.ID
	}
	if err := o.authorizeParent(ctx); err != nil {
		return err
	}
	if o.rolloutImage != "" {
		allowed, err := o.server.app.Can(ctx, userID, app.ActionViewProject, app.ProjectRes(o.swarm.ProjectID))
		if err != nil {
			return err
		}
		if !allowed {
			return app.ErrNotAllowed
		}
	}
	return o.server.authorizeSwarmManagerIntent(ctx, userID, o.swarm.ID)
}

// authorizeSwarmManagerIntent reads management authority in the caller's transaction.
func (s *Server) authorizeSwarmManagerIntent(ctx context.Context, userID, swarmID string) error {
	user, err := s.store.GetUser(ctx, userID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && user.Disabled) {
		return app.ErrNotAllowed
	}
	if err != nil {
		return err
	}
	swarm, err := s.store.GetSwarm(ctx, swarmID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && swarm.State != string(app.StateActive)) {
		return app.ErrNotAllowed
	}
	if err != nil {
		return err
	}
	if !user.IsAdmin && swarm.OwnerID != userID {
		return app.ErrNotAllowed
	}
	if !commandSessionValid(ctx) {
		return app.ErrNotAllowed
	}
	return ctx.Err()
}

// authorizeSwarmOwnerIntent — то же правило: управляет роем его владелец
// или администратор.
func (s *Server) authorizeSwarmOwnerIntent(ctx context.Context, userID, swarmID string) error {
	return s.authorizeSwarmManagerIntent(ctx, userID, swarmID)
}

func (o *workloadOperation) beginLifecycle(ctx context.Context, a store.Agent) (store.Agent, error) {
	if o.rolloutImage != "" {
		return o.server.store.BeginImageRollout(ctx, a, o.rolloutImage)
	}
	userID := o.userID
	if userID == "" {
		if user, ok := auth.UserFromContext(ctx); ok {
			userID = user.ID
		}
	}
	if o.parent != nil {
		// Мастер управляет своим дочерним воркером в общем порядке шины.
		return o.server.store.BeginAgentOperation(ctx, a.UID, a.Revision, store.NewID(), o.action)
	}
	return o.server.store.BeginOwnerAgentOperation(ctx, a, store.NewID(), o.action, func(ctx context.Context) error {
		return o.server.authorizeSwarmOwnerIntent(ctx, userID, o.swarm.ID)
	})
}

func (o *workloadOperation) Prepare(swarms []app.Swarm) (app.WorkloadAdmission, error) {
	plan := app.WorkloadAdmission{Name: o.name}
	if err := o.authorize(); err != nil {
		return plan, err
	}
	if o.action == "stop" || o.action == "delete" || o.action == "reset" {
		plan.NoAllocation = true
		return plan, nil
	}
	if !o.server.provider.poolAvailable(o.pool) {
		return plan, fmt.Errorf("%w: the Proxmox connection of this pool is not configured or changed; an administrator should check the Pools page", app.ErrConflict)
	}
	if o.pool.State != "enabled" {
		return plan, fmt.Errorf("%w: the pool is being drained and takes no new agents; choose another pool or ask an administrator to enable it", app.ErrConflict)
	}
	resources := o.actor.Resources
	if o.action == "create" {
		var err error
		resources, err = agentResources(o.pool)
		if err != nil {
			return plan, err
		}
	}
	plan.CPUMillicores = resources.CPUMillicores
	plan.MemoryBytes = resources.MemoryBytes
	plan.Replace = o.action != "create"
	var err error
	plan.Reservations, err = o.server.agentReservations(o.context, swarms)
	return plan, err
}

func (o *workloadOperation) Apply() error {
	if err := o.authorize(); err != nil {
		return err
	}
	m := o.server.provider
	cluster := ""
	if o.action == "create" || o.action == "reset" {
		cluster = o.pool.Source.ClusterIdentity
	}
	leave, err := m.enterLifecycle(o.context, o.pool.UID, cluster)
	if err != nil {
		return err
	}
	defer leave()
	client, err := m.client(o.pool)
	if err != nil {
		return err
	}
	var a store.Agent
	if o.action == "create" {
		if m.hub == nil {
			return fmt.Errorf("%w: the server cannot accept agent connections: BROOD_PUBLIC_ORIGIN and BROOD_PROXMOX_RELAY_SECRET must be set", app.ErrConflict)
		}
		id, err := client.NextID(o.context)
		if err != nil {
			return err
		}
		resources, err := agentResources(o.pool)
		if err != nil {
			return err
		}
		template, err := m.imageTemplate(o.context, o.swarm.ProjectID, o.pool)
		if err != nil {
			return err
		}
		if err := m.awaitClones(o.context, client, template.URI); err != nil {
			return err
		}
		if err := o.authorize(); err != nil {
			return err
		}
		// Делегатор — пользователь, чьими правами агент действует: создавший
		// его человек или тот же человек у ребёнка мастера. Для create он
		// всегда задан: authorize() выше требует пользователя в контексте.
		delegator, parentUID := o.userID, ""
		if o.parent != nil {
			parentUID = o.parent.UID
		}
		a, err = o.server.store.ReserveAgent(o.context, store.Agent{
			Template: template, Role: o.role, DelegatorID: delegator, ParentUID: parentUID,
			UID: store.NewID(), Name: o.name, SwarmID: o.swarm.ID, PoolUID: o.pool.UID,
			Resources: resources, CTID: id, OwnerNonce: store.NewID(), OperationID: store.NewID(),
			Model: o.model, Origin: o.origin, NoSecrets: o.noSecrets,
		})
		if err != nil {
			return err
		}
	} else {
		a, err = o.server.store.GetAgent(o.context, o.actor.UID)
		if err != nil {
			return err
		}
		if a.Revision != o.actor.Revision {
			return store.ErrRevisionConflict
		}
		if o.rolloutImage != "" && (a.Stage != "done" || a.Phase != "running" || a.Desired != "running") {
			return &imageRefusal{"the agent is not running with a settled operation; its workspace cannot be verified"}
		}
		if o.action == "start" && a.Stage == "done" && a.Phase == "running" && a.Desired == "running" {
			o.saved = a
			return nil
		}
		if ((o.action == "stop" && a.Desired == "stopped") || (o.action == "delete" && a.Desired == "deleted")) && !(a.Stage == "done" && a.Phase == "error") {
			o.saved = a
			return nil
		}
		// Start, ещё не запрошенный (#133, #275), задачи не держит: CT
		// остановлена, и stop, delete и reset его отменяют. Start
		// ничего бы не добавил к уже записанному start: отказ называет
		// ожидание, а не неизвестный исход. Незапрошенные stop и delete
		// (#277) тоже задачи не держат, но их изменение уже идёт, и любое
		// другое ждёт саму остановку или удаление.
		pending := unsubmittedStage(a)
		waiting := pending == submitStart
		cancels := o.action == "stop" || o.action == "delete" || o.action == "reset"
		if pending != noSubmission && !(waiting && cancels) {
			return newWaitingRefusal(o.action, a)
		}
		// Stop/start/reset require a reconciled task slot, not merely a terminal
		// diagnostic phase. Delete may settle a known prior task before cleanup.
		// Свободный VMID не исключает принятую задачу Clone. Стадия create
		// удерживает образ и после перезапуска, пока исход неизвестен.
		if unconfirmedClone(a) {
			return fmt.Errorf("%w: Proxmox did not confirm the clone of agent %s. Nothing changed. Ask an administrator to verify the clone task in Proxmox.", app.ErrConflict, a.Name)
		}
		// Только для обычного создания проверяем отсутствие перед удалением.
		canDelete := o.action == "delete" && canSettleForDelete(a) && (a.UPID != "" || client.ConfirmAbsent(o.context, a.CTID) == nil)
		if a.Stage != "done" && !waiting && !canDelete {
			return &app.APIError{Status: http.StatusConflict, Detail: "The previous operation on this agent has no confirmed result in Proxmox, so a new one is not started. If the container does not exist in Proxmox, delete the agent; otherwise wait for Proxmox to finish and retry."}
		}
		if a.Stage != "done" && a.UPID != "" {
			if taskErr := client.WaitTask(o.context, a.UPID); taskErr != nil {
				if !errors.Is(taskErr, proxmox.ErrTaskFailed) {
					return taskErr
				}
				a, err = m.resolveTaskFailure(o.context, client, a)
				if err != nil {
					return err
				}
			}
		}
		// Не начинаем разрушительный reset с уже заблокированным образом.
		// До смены инкарнации reconcile проверит сохранённую цель повторно.
		if o.action == "reset" {
			uri := a.Template.URI
			if o.rolloutImage != "" {
				uri = store.ProjectImageURI(o.rolloutImage)
			}
			if err := m.awaitClones(o.context, client, uri); err != nil {
				return err
			}
		}
		observed, err := observedState(o.context, client, a)
		if err != nil {
			return err
		}
		if o.action != "delete" && observed == "absent" {
			return fmt.Errorf("%w: the container of this agent no longer exists in Proxmox; delete the agent and create it again", app.ErrConflict)
		}
		// Пока провайдер отвечает, доступ человека или делегацию могут отозвать.
		// Повторная проверка нужна перед записью намерения, не только до чтения.
		if err := o.authorize(); err != nil {
			return err
		}
		// Avoid publishing a transient running phase for a task-only start that
		// is immediately being deleted. Both local transitions commit together,
		// before submitting the new provider write.
		release, err := m.effects.acquire(o.context, a.UID)
		if err != nil {
			return err
		}
		if o.rolloutImage != "" {
			if observed != "running" {
				release()
				return &imageRefusal{"the container is not running; its workspace cannot be verified"}
			}
			if err := m.checkRolloutWork(o.context, a); err != nil {
				release()
				return err
			}
		}
		err = o.server.store.WithTx(o.context, func(ctx context.Context) error {
			// Права, сессия и намерение — один snapshot: отзыв до транзакции
			// запрещает запись даже после успешной внешней проверки.
			if err := o.authorizeIntent(ctx); err != nil {
				return err
			}
			var err error
			// Известная задача уже дождана выше; у незапрошенного start
			// задачи нет вовсе. Слот закрывает наблюдение CT.
			if a.Stage != "done" {
				a, err = o.server.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, a.Stage, observed)
				if err != nil {
					return err
				}
			}
			// Завершённый start может ждать ttyd. Явное recovery диагностирует
			// это состояние, а не объявляет гостя работающим без проверки.
			if a.Stage == "done" && a.Phase == "provisioning" {
				a, err = m.saveObservation(ctx, a, "error", readinessDiagnostic())
				if err != nil {
					return err
				}
			}
			switch {
			case o.action == "start" && observed == "running":
				// CT уже работает (#275): ни bootstrap env, который пишется
				// только остановленной CT, ни второй Start ей не нужны.
				// Намерение start сразу согласовано наблюдением, а running
				// опубликует только проверка готовности гостя.
				a, err = o.beginLifecycle(ctx, a)
				if err == nil {
					a, err = m.confirmStartRunning(ctx, a)
				}
			case o.action == "start":
				a, err = o.beginLifecycle(ctx, a)
				if err == nil {
					a, err = m.saveObservation(ctx, a, "stopped", store.AgentDiagnostic{})
				}
			default:
				a, err = o.beginLifecycle(ctx, a)
				if err == nil && a.Stage == "stop" && observed == "stopped" {
					// Эта stop-стадия создана в текущей транзакции и ещё не
					// отправлена провайдеру. Владение и stopped уже
					// проверены: остановка подтверждена без vzstop, на
					// который PVE ответил бы «CT not running» (#275). Stop
					// согласуется сразу, delete и reset переходят к delete.
					// Для старой неизвестной отправки наблюдение stopped не
					// доказывает исход.
					a, err = o.server.store.ConfirmAgentStage(ctx, a.UID, a.Revision, a.OperationID, a.Stage, observed)
				}
			}
			if err == nil {
				o.intent = a
			}
			return err
		})
		release()
		if err != nil {
			if errors.Is(err, store.ErrPoolUnavailable) || errors.Is(err, store.ErrRevisionConflict) || errors.Is(err, app.ErrNotAllowed) {
				return err
			}
			// Отказ брони называет идущую операцию над workspace: общий
			// текст отправил бы сверять задачу провайдера.
			var held *store.OperationConflictError
			if errors.As(err, &held) {
				return fmt.Errorf("%w: nothing changed: %w; check the agent and retry", app.ErrConflict, held)
			}
			return &app.APIError{Status: http.StatusConflict, Detail: "The agent changed while the request was processed. Reload the list and retry."}
		}
		if o.action == "stop" || o.action == "delete" || o.action == "reset" {
			if m.hub != nil {
				m.hub.Disconnect(a.UID, a.Incarnation)
			}
			m.verified.Delete(a.UID)
			o.server.proxy.RecheckNow()
		}
		if o.action == "delete" && observed == "absent" {
			// No stop/delete was submitted: prior task is terminal and the exact
			// VMID was positively proven free. There is no task to await here.
			// The stage closes with the release in one transaction (#277).
			a, err = m.cleanupAbsent(o.context, client, a)
			o.saved = a
			return err
		}
		// Stop остановленной CT и start работающей согласованы без задачи.
		if a.Stage == "done" {
			o.saved = a
			return nil
		}
	}
	a, err = m.launch(o.context, client, a)
	o.saved = a
	return err
}

func (s *Server) handleCreateAgent(w http.ResponseWriter, r *http.Request, userID string, sw app.Swarm, input agentInput, pool store.Pool) {
	a, err := s.createAgent(r.Context(), userID, sw, pool, input, nil)
	if err != nil {
		providerAPIError(w, r, err)
		return
	}
	s.writeAgent(w, r, 201, sw, a, pool)
}

// createAgent is shared by human creation and agent creation through add. The
// role is an ID, a name or empty for the default one. A name retry returns its
// original reservation without provider writes; a retry naming a different
// origin, model or secret delivery policy conflicts. Origin resolution precedes admission.
func (s *Server) createAgent(ctx context.Context, userID string, sw app.Swarm, pool store.Pool, input agentInput, parent *store.Agent) (store.Agent, error) {
	name, role, origin := input.Name, input.RoleID, input.Origin
	if name == telegramOperator {
		// Имя operator на шине занято владельцем роя.
		return store.Agent{}, &app.APIError{Status: 400, Detail: "The name operator is reserved for the human owner of the swarm. Choose another name."}
	}
	op := &workloadOperation{server: s, context: ctx, userID: userID, swarm: sw, pool: pool, name: name, action: "create", role: role, model: input.Model, parent: parent, noSecrets: input.NoSecrets}
	s.provider.admission.RLock()
	defer s.provider.admission.RUnlock()
	assigned, err := s.store.ResolveAgentRole(ctx, role)
	if errors.Is(err, store.ErrNotFound) {
		// Незнакомое имя роли называет себя: агент выбирает роль по имени из
		// списка агентов и должен увидеть, какое имя не нашлось.
		return store.Agent{}, &app.APIError{Status: 400, Detail: "There is no role " + strconv.Quote(role) + "; select a role from the list. No agent was created"}
	}
	if err != nil {
		return store.Agent{}, err
	}
	op.role = assigned.ID
	if err := op.authorize(); err != nil {
		return store.Agent{}, err
	}
	if parent != nil {
		op.noSecrets = op.noSecrets || parent.NoSecrets
		a, err := s.store.LookupAgent(ctx, sw.ID, op.name)
		if err == nil {
			if a.ParentUID != parent.UID || a.PoolUID != pool.UID || a.NoSecrets != op.noSecrets || a.Model != op.model {
				return store.Agent{}, app.ErrExists
			}
			if origin != "" {
				canonical, err := gitorigin.FromRemote(origin)
				if err != nil {
					return store.Agent{}, &originRefusal{detail: err.Error()}
				}
				if canonical != a.Origin {
					return store.Agent{}, app.ErrExists
				}
			}
			return a, nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return store.Agent{}, err
		}
	}
	if op.model != "" {
		if err := s.validateAgentModel(ctx, op.model); err != nil {
			return store.Agent{}, err
		}
	}
	resolved, err := s.resolveActorOrigin(ctx, sw.ProjectID, origin, parent)
	if err != nil {
		return store.Agent{}, err
	}
	op.origin = resolved
	err = s.app.AdmitWorkload(ctx, userID, sw.ID, op)
	return op.saved, err
}

func (s *Server) handleAgentAction(w http.ResponseWriter, r *http.Request, userID string, sw app.Swarm, a store.Agent) {
	p, err := s.store.GetPool(r.Context(), a.PoolUID)
	if err != nil {
		providerAPIError(w, r, err)
		return
	}
	if r.Method == http.MethodGet {
		s.writeAgent(w, r, 200, sw, a, p)
		return
	}
	action := "delete"
	if r.Method == http.MethodPost {
		var ok bool
		action, ok = readAction(w, r, "start", "stop", "reset")
		if !ok {
			return
		}
	}
	op := &workloadOperation{server: s, context: r.Context(), swarm: sw, pool: p, name: a.Name, action: action, actor: a}
	if err := s.admitWorkload(r.Context(), userID, sw.ID, op); err != nil {
		providerAPIError(w, r, err)
		return
	}
	if r.Method == http.MethodDelete {
		w.WriteHeader(202)
		return
	}
	s.writeAgent(w, r, 200, sw, op.saved, p)
}
