package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"brood.dev/go/brood/app"
	"brood.dev/go/brood/build"
	"brood.dev/go/brood/proxmox"
	"brood.dev/go/brood/proxmox/sshboot"
	"brood.dev/go/brood/store"
)

// Образ проекта. Сервер создаёт сборочный контейнер из базового шаблона
// пула, распаковывает в нём снимок рабочей копии, играет
// плейбук Ansible локально, останавливает контейнер и превращает его в
// шаблон PVE. Воркеры проекта в этом пуле — клоны последнего готового
// образа. Сборка — одна последовательная задача со своим сроком; сборку,
// которую оборвала остановка сервера, старт помечает неуспешной.

const (
	imageBuildTimeout = 60 * time.Minute
	imageLogLimit     = 64 << 10
)

type imageJSON struct {
	Rollout   store.ImageRollout `json:"rollout"`
	ID        string             `json:"id"`
	Pool      string             `json:"pool"`
	State     string             `json:"state"`
	Snapshot  string             `json:"snapshot"`
	Playbook  string             `json:"playbook"`
	CTID      int                `json:"ctid"`
	Error     string             `json:"error"`
	Log       string             `json:"log"`
	CreatedAt string             `json:"created_at"`
	UpdatedAt string             `json:"updated_at"`
}

func (s *Server) mountProjectImages() {
	s.mux.HandleFunc("GET /api/projects/{id}/images", s.handleProjectImages)
	s.mux.HandleFunc("POST /api/projects/{id}/images", s.handleProjectImages)
	s.mux.HandleFunc("GET /api/projects/{id}/images/{image}", s.handleProjectImage)
	s.mux.HandleFunc("DELETE /api/projects/{id}/images/{image}", s.handleProjectImage)
}

func (s *Server) imageJSON(ctx context.Context, i store.ProjectImage) imageJSON {
	pool := ""
	if p, err := s.store.GetPool(ctx, i.PoolUID); err == nil {
		pool = p.Name
	}
	return imageJSON{Rollout: i.Rollout, ID: i.ID, Pool: pool, State: i.State, Snapshot: i.Snapshot, Playbook: i.Playbook, CTID: i.CTID, Error: i.Error, Log: i.Log, CreatedAt: i.CreatedAt, UpdatedAt: i.UpdatedAt}
}

// imageProject пропускает участника проекта и администратора; чужой проект
// скрыт как 404.
func (s *Server) imageProject(w http.ResponseWriter, r *http.Request) (store.User, string, bool) {
	user, ok := currentUser(w, r)
	if !ok {
		return user, "", false
	}
	id := r.PathValue("id")
	allowed, err := s.app.Can(r.Context(), user.ID, app.ActionViewProject, app.ProjectRes(id))
	if err != nil {
		apiError(w, r, err)
		return user, "", false
	}
	if !allowed {
		writeDetail(w, http.StatusNotFound, "project not found")
		return user, "", false
	}
	return user, id, true
}

func (s *Server) handleProjectImages(w http.ResponseWriter, r *http.Request) {
	user, projectID, ok := s.imageProject(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		rows, err := s.store.ListProjectImages(r.Context(), projectID)
		if err != nil {
			apiError(w, r, err)
			return
		}
		items := make([]imageJSON, 0, len(rows))
		for _, row := range rows {
			items = append(items, s.imageJSON(r.Context(), row))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	keep, optionErr := keepImageAgents(query)
	if err != nil || optionErr != nil {
		writeDetail(w, http.StatusBadRequest, "keep_agents must be true or false; no build started")
		return
	}
	if r.Header.Get("Content-Type") != "application/x-tar" {
		writeDetail(w, http.StatusUnsupportedMediaType, "send the working-copy snapshot as application/x-tar")
		return
	}
	select {
	case s.imageSnapshots <- struct{}{}:
	default:
		writeDetail(w, http.StatusServiceUnavailable, "all build snapshot slots are busy; retry after a build finishes")
		return
	}
	owned := false
	defer func() {
		if !owned {
			<-s.imageSnapshots
		}
	}()
	snapshot, digest, err := readImageSnapshot(w, r)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			writeDetail(w, http.StatusRequestEntityTooLarge, "the build snapshot exceeds 64 MiB")
		} else {
			writeDetail(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	defer func() {
		if !owned {
			snapshot.Close()
		}
	}()
	if _, _, ok := s.imageProject(w, r); !ok {
		return
	}
	image, err := s.provider.startImageBuild(r.Context(), projectID, query.Get("pool"), digest, snapshot, user.ID, keep)
	if err != nil {
		var refusal *imageRefusal
		switch {
		case errors.As(err, &refusal):
			writeDetail(w, http.StatusConflict, refusal.detail)
		case errors.Is(err, store.ErrProjectImageBusy):
			writeDetail(w, http.StatusConflict, err.Error())
		default:
			providerAPIError(w, r, err)
		}
		return
	}
	owned = true
	writeJSON(w, http.StatusAccepted, s.imageJSON(r.Context(), image))
}

func (s *Server) handleProjectImage(w http.ResponseWriter, r *http.Request) {
	_, projectID, ok := s.imageProject(w, r)
	if !ok {
		return
	}
	image, err := s.store.GetProjectImage(r.Context(), projectID, r.PathValue("image"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.imageJSON(r.Context(), image))
		return
	}
	if err := s.provider.deleteImage(r.Context(), image); err != nil {
		var refusal *imageRefusal
		if errors.As(err, &refusal) {
			writeDetail(w, http.StatusConflict, refusal.detail)
			return
		}
		providerAPIError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// imageRefusal — отказ с причиной для вызывающего (409).
type imageRefusal struct{ detail string }

func (e *imageRefusal) Error() string { return e.detail }

func imageOwned(i store.ProjectImage) proxmox.OwnedCT {
	return proxmox.OwnedCT{VMID: i.CTID, Owner: proxmox.Ownership{PoolUID: i.PoolUID, ActorUID: i.ID, Incarnation: 1, Nonce: i.OwnerNonce}}
}

// imagePool выбирает пул сборки: названный или единственный включённый.
func (m *provider) imagePool(ctx context.Context, name string) (store.Pool, error) {
	if name != "" {
		p, err := m.poolByName(ctx, name)
		if err != nil {
			return p, &imageRefusal{detail: "pool " + name + " is not an enabled Proxmox pool"}
		}
		return p, nil
	}
	pools, err := m.pools(ctx)
	if err != nil {
		return store.Pool{}, err
	}
	var enabled []store.Pool
	for _, p := range pools {
		if p.State == "enabled" && m.poolAvailable(p) {
			enabled = append(enabled, p)
		}
	}
	if len(enabled) != 1 {
		return store.Pool{}, &imageRefusal{detail: fmt.Sprintf("name the pool: %d enabled pools", len(enabled))}
	}
	return enabled[0], nil
}

// startImageBuild проверяет вход, резервирует контейнер и запускает сборку
// в фоне. Запись сборки фиксируется до первой записи в PVE.
func (m *provider) startImageBuild(ctx context.Context, projectID, poolName, digest string, snapshot *os.File, userID string, keepAgents bool) (store.ProjectImage, error) {
	if m.identity == nil || m.buildContext == nil {
		return store.ProjectImage{}, &imageRefusal{detail: "image builds are unavailable: the installation SSH identity is missing"}
	}
	binary, err := os.ReadFile(filepath.Join(m.server.artifactsDir, "brood-guest"))
	if err != nil || m.server.artifactsDir == "" {
		return store.ProjectImage{}, &imageRefusal{detail: "image builds are unavailable: the agent binary is not published"}
	}
	pool, err := m.imagePool(ctx, poolName)
	if err != nil {
		return store.ProjectImage{}, err
	}
	if pool.State != "enabled" || !m.poolAvailable(pool) {
		return store.ProjectImage{}, &imageRefusal{detail: "the pool is not enabled"}
	}
	resources, err := agentResources(pool)
	if err != nil {
		return store.ProjectImage{}, err
	}
	leave, err := m.enterLifecycle(ctx, pool.UID, pool.Source.ClusterIdentity)
	if err != nil {
		return store.ProjectImage{}, err
	}
	defer leave()
	client, err := m.client(pool)
	if err != nil {
		return store.ProjectImage{}, err
	}
	id, err := client.NextID(ctx)
	if err != nil {
		return store.ProjectImage{}, err
	}
	image, err := m.server.store.CreateProjectImage(ctx, store.ProjectImage{ID: store.NewID(), ProjectID: projectID, PoolUID: pool.UID, CTID: id, OwnerNonce: store.NewID(), Snapshot: digest, Playbook: build.Filename})
	if err != nil {
		return store.ProjectImage{}, err
	}
	spec := proxmox.CTSpec{VMID: image.CTID, Hostname: "brood-image-" + image.ID, Template: pool.Template.URI, Owner: imageOwned(image).Owner, Cores: int(resources.CPUMillicores / 1000), MemoryMiB: int(resources.MemoryBytes / mib), DiskGiB: int(resources.DiskBytes / gib), Nesting: true, SSHPublicKeys: m.identity.AuthorizedKey()}
	upid, err := client.Create(ctx, spec)
	if err != nil {
		detail := "Proxmox did not confirm creation of the image build container. The container may exist. brood will not repeat the request. Check the task and container ownership in Proxmox before deleting the image or rebuilding."
		if unsent(upid, err) {
			detail = "The build container was not created. Check the Proxmox connection and pool settings before retrying."
			if errors.Is(err, proxmox.ErrPermission) {
				detail = "The build container was not created because the brood API token lacks a permission. Ask an administrator to check its roles in Proxmox."
			}
		}
		durable, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if finishErr := m.server.store.FinishProjectImage(durable, image.ID, "failed", detail); finishErr != nil {
			detail += " brood could not confirm saving the build result. The image may still be marked as building. Ask an administrator to check the database and image status before retrying."
		}
		return store.ProjectImage{}, &imageRefusal{detail: detail}
	}
	build := &imageBuild{
		store: m.server.store, identity: m.identity, client: client,
		image: image, snapshot: snapshot, binary: binary,
		onReady: m.server.rolloutAfterBuild(userID, image, keepAgents),
	}
	m.workers.Add(1)
	go func() {
		defer m.workers.Done()
		defer func() { <-m.server.imageSnapshots }()
		defer snapshot.Close()
		build.run(m.buildContext, upid)
	}()
	return image, nil
}

// deleteImage уничтожает контейнер образа и снимает запись. Идущую сборку
// и образ с живыми клонами удалить нельзя.
func (m *provider) deleteImage(ctx context.Context, image store.ProjectImage) error {
	leave, err := m.enterLifecycle(ctx, image.PoolUID, "")
	if err != nil {
		return err
	}
	defer leave()
	if image.State == "building" {
		return &imageRefusal{detail: "the image is still building"}
	}
	used, err := m.server.store.ProjectImageInUse(ctx, image.ID)
	if err != nil {
		return err
	}
	if used {
		return &imageRefusal{detail: "workers cloned from this image still exist; delete them first"}
	}
	pool, err := m.server.store.GetPool(ctx, image.PoolUID)
	if err != nil {
		return err
	}
	client, err := m.client(pool)
	if err != nil {
		return err
	}
	if err := destroyImageContainer(ctx, client, image); err != nil {
		return &imageRefusal{detail: "the image container was not removed: " + providerError(err)}
	}
	return m.server.store.DeleteProjectImage(ctx, image.ID)
}

// destroyImageContainer останавливает и удаляет контейнер образа; уже
// отсутствующий контейнер — успех.
func destroyImageContainer(ctx context.Context, client proxmoxAPI, image store.ProjectImage) error {
	owned := imageOwned(image)
	if client.ConfirmAbsent(ctx, image.CTID) == nil {
		return nil
	}
	if _, err := client.InspectOwned(ctx, owned); err != nil {
		return err
	}
	if status, err := client.Status(ctx, image.CTID); err == nil && status.Status == "running" {
		upid, err := client.Stop(ctx, owned)
		if err != nil {
			return err
		}
		if err := client.WaitTask(ctx, upid); err != nil {
			return err
		}
	}
	upid, err := client.Delete(ctx, owned)
	if err != nil {
		return err
	}
	return client.WaitTask(ctx, upid)
}

type imageBuild struct {
	store    *store.Store
	identity *sshboot.Identity
	client   proxmoxAPI
	image    store.ProjectImage
	snapshot *os.File
	binary   []byte
	onReady  func(context.Context, *imageLog)
	log      imageLog
}

// run ведёт сборку до ready или failed. Неуспешная сборка убирает свой
// контейнер; запись с журналом остаётся.
func (b *imageBuild) run(parent context.Context, createTask string) {
	ctx, cancel := context.WithTimeout(parent, imageBuildTimeout)
	defer cancel()
	flushed := make(chan struct{})
	stop := make(chan struct{})
	go func() {
		defer close(flushed)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if text, changed := b.log.take(); changed {
					b.saveLog(ctx, text)
				}
			}
		}
	}()
	err := b.build(ctx, createTask)
	close(stop)
	<-flushed
	if err != nil {
		reason := err.Error()
		if parent.Err() != nil {
			reason = "the server stopped during the build"
		} else if ctx.Err() != nil {
			reason = "the build exceeded its time limit"
		}
		b.log.printf("== build failed: %s\n", reason)
		cleanup, done := context.WithTimeout(context.WithoutCancel(parent), 2*time.Minute)
		if err := destroyImageContainer(cleanup, b.client, b.image); err != nil {
			detail := "cleanup failed"
			switch {
			case errors.Is(err, context.DeadlineExceeded) || cleanup.Err() != nil:
				detail = "cleanup timed out"
			case errors.Is(err, proxmox.ErrOwnership):
				detail = "cleanup failed: container ownership could not be verified"
			case errors.Is(err, proxmox.ErrPermission):
				detail = "cleanup failed: Proxmox denied permission"
			case errors.Is(err, proxmox.ErrUncertain):
				detail = "cleanup failed: the operation outcome is unknown"
			}
			b.log.printf("== build container %s; check the task log and whether the container still exists in Proxmox\n", detail)
			requestLogger(parent).Error("image build cleanup failed", "image", b.image.ID, "detail", detail)
		}
		done()
		b.finish(parent, "failed", reason)
		return
	}
	b.publishReady(parent)
}

func (b *imageBuild) saveLog(ctx context.Context, text string) {
	durable, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer done()
	if err := b.store.SetProjectImageLog(durable, b.image.ID, text); err != nil {
		requestLogger(ctx).Error("could not save image build log", "image", b.image.ID, "err", err)
	}
}

// Готовность, начало обхода и журнал должны стать видимы одновременно.
func (b *imageBuild) finish(ctx context.Context, state, reason string) bool {
	const ready = "== image ready\n"
	text := b.log.text()
	if state == "ready" {
		final := imageLog{buf: []byte(text)}
		final.printf(ready)
		text = final.text()
	}
	st := b.store
	durable, done := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	err := st.WithTx(durable, func(tx context.Context) error {
		if err := st.SetProjectImageLog(tx, b.image.ID, text); err != nil {
			return err
		}
		if err := st.FinishProjectImage(tx, b.image.ID, state, reason); err != nil || state != "ready" {
			return err
		}
		rollout := store.ImageRollout{State: "disabled"}
		if b.onReady != nil {
			rollout.State = "running"
		}
		return st.SaveImageRollout(tx, b.image.ID, rollout, text)
	})
	done()
	if err != nil {
		requestLogger(ctx).Error("could not save image build result", "image", b.image.ID, "state", state, "err", err)
		b.log.printf("== could not save the build result (%s); check the image state and server log\n", state)
		b.saveLog(ctx, b.log.text())
		return false
	}
	if state == "ready" {
		b.log.printf(ready)
	}
	return true
}

func (b *imageBuild) publishReady(ctx context.Context) {
	if b.finish(ctx, "ready", "") && b.onReady != nil {
		b.onReady(ctx, &b.log)
	}
}

func (b *imageBuild) build(ctx context.Context, createTask string) error {
	owned := imageOwned(b.image)
	b.log.printf("== creating build container %d\n", b.image.CTID)
	if err := b.wait(ctx, createTask); err != nil {
		return fmt.Errorf("container creation failed: %s", providerError(err))
	}
	upid, err := b.client.Start(ctx, owned)
	if err == nil {
		err = b.wait(ctx, upid)
	}
	if err != nil {
		return fmt.Errorf("container start failed: %s", providerError(err))
	}
	session, err := b.connect(ctx)
	if err != nil {
		return err
	}
	defer session.Close()
	if err := session.WriteFile(ctx, agentBinaryPath, 0o755, b.binary); err != nil {
		return errors.New("agent binary transfer failed")
	}
	b.log.printf("== transferring the working-copy snapshot\n")
	if err := session.Run(ctx, "umask 077; mkdir -p /opt/brood-build/src && tar --extract --file=- --directory=/opt/brood-build/src --no-same-owner --no-same-permissions", b.snapshot, &b.log); err != nil {
		return errors.New("working-copy snapshot transfer or extraction failed")
	}
	b.snapshot.Close()
	if err := session.Run(ctx, "bash -s", strings.NewReader(imageBuildScript), &b.log); err != nil {
		var exit *sshboot.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("the build script exited with status %d; see the log", exit.Status)
		}
		return errors.New("the build session was interrupted")
	}
	session.Close()
	b.log.printf("== stopping the container\n")
	upid, err = b.client.Shutdown(ctx, owned)
	if err == nil {
		err = b.wait(ctx, upid)
	}
	if err != nil {
		return fmt.Errorf("container shutdown failed: %s", providerError(err))
	}
	if err := b.client.ConvertToTemplate(ctx, owned); err != nil {
		return fmt.Errorf("conversion to a template failed: %s", providerError(err))
	}
	return nil
}

// wait ждёт задачу PVE дольше срока одного вызова клиента.
func (b *imageBuild) wait(ctx context.Context, upid string) error {
	for {
		step, cancel := context.WithTimeout(ctx, defaultPassTimeout)
		err := b.client.WaitTask(step, upid)
		cancel()
		if err == nil || ctx.Err() != nil || !taskPending(step, err) {
			return err
		}
	}
}

// connect ждёт адрес контейнера и sshd.
func (b *imageBuild) connect(ctx context.Context) (*sshboot.Session, error) {
	b.log.printf("== waiting for the container network\n")
	deadline := time.Now().Add(3 * time.Minute)
	for {
		addresses, err := b.client.Addresses(ctx, b.image.CTID)
		if err == nil && len(addresses) > 0 {
			step, cancel := context.WithTimeout(ctx, 40*time.Second)
			session, err := sshboot.Dial(step, b.identity, sshboot.Target{Addr: netip.AddrPortFrom(addresses[0], 22)})
			cancel()
			if err == nil {
				return session, nil
			}
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return nil, errors.New("the build container did not become reachable over SSH")
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
}

// imageBuildScript играет плейбук проекта и запечатывает образ. Учётная
// запись actor и каталоги workspace создаются до плейбука, чтобы он мог
// класть файлы актору. machine-id очищается: у каждого клона он свой.
const imageBuildScript = `set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
echo "== installing ansible"
apt-get update -qq
apt-get install -y -qq --no-install-recommends ansible ca-certificates >/dev/null
getent group actor >/dev/null || groupadd --gid 1000 actor
getent passwd actor >/dev/null || useradd --uid 1000 --gid 1000 --home-dir /workspace/home --no-create-home --shell /bin/bash actor
install -d -m 0755 /workspace
install -d -o 1000 -g 1000 -m 0700 /workspace/home /workspace/project
cd /opt/brood-build/src
echo "== running brood.yaml"
ANSIBLE_NOCOLOR=1 ANSIBLE_FORCE_COLOR=0 PYTHONUNBUFFERED=1 ansible-playbook -i localhost, -c local brood.yaml
echo "== sealing the image"
cd /
rm -rf /opt/brood-build
apt-get clean
truncate -s 0 /etc/machine-id
rm -f /var/lib/dbus/machine-id
`

// imageLog держит хвост вывода сборки в пределах imageLogLimit.
type imageLog struct {
	mu      sync.Mutex
	buf     []byte
	changed bool
}

func (l *imageLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, bytes.ToValidUTF8(p, []byte("?"))...)
	if len(l.buf) > imageLogLimit {
		l.buf = append([]byte(nil), l.buf[len(l.buf)-imageLogLimit:]...)
		if i := bytes.IndexByte(l.buf, '\n'); i >= 0 {
			l.buf = l.buf[i+1:]
		}
	}
	l.changed = true
	return len(p), nil
}

func (l *imageLog) printf(format string, args ...any) { fmt.Fprintf(l, format, args...) }

func (l *imageLog) text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.buf)
}

func (l *imageLog) take() (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := l.changed
	l.changed = false
	return string(l.buf), changed
}

// imageTemplate — шаблон нового воркера проекта в пуле: клон готового
// образа проекта, если он есть, иначе пусто (базовый шаблон пула).
func (m *provider) imageTemplate(ctx context.Context, projectID string, pool store.Pool) (store.TemplateSnapshot, error) {
	image, err := m.server.store.CurrentProjectImage(ctx, projectID, pool.UID)
	if errors.Is(err, store.ErrNotFound) {
		return store.TemplateSnapshot{}, nil
	}
	if err != nil {
		return store.TemplateSnapshot{}, err
	}
	return store.TemplateSnapshot{Profile: pool.Template.Profile, URI: store.ProjectImageURI(image.ID), Digest: pool.Template.Digest}, nil
}

// workerImage — образ, клоном которого создаётся воркер a; false — воркер
// из базового шаблона.
func (m *provider) workerImage(ctx context.Context, a store.Agent) (store.ProjectImage, bool, error) {
	id, ok := store.ProjectImageFromURI(a.Template.URI)
	if !ok {
		return store.ProjectImage{}, false, nil
	}
	image, err := m.server.store.ProjectImageByID(ctx, id)
	if err != nil {
		return image, true, fmt.Errorf("%w: the project image of this worker is gone", app.ErrConflict)
	}
	return image, true, nil
}
