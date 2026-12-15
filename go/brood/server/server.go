// Сборка сервера: хранилище, аутентификация, прикладной слой, адаптер
// Proxmox, встроенная панель и маршруты. Server владеет
// закрываемыми зависимостями; Handler отдаёт готовый http.Handler.
package server

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"brood.dev/go/brood/actormodel"
	"brood.dev/go/brood/app"
	"brood.dev/go/brood/auth"
	"brood.dev/go/brood/command"
	"brood.dev/go/brood/proxy"
	"brood.dev/go/brood/store"
)

//go:embed static/index.html
var staticFS embed.FS

// Options — явные зависимости сборки; тесты подставляют фейк провижинера
// и logger. Нулевой Options годится: всё замещается умолчаниями.
type Options struct {
	// telegram — ритм поллеров Telegram и часы; нулевые поля берут умолчания.
	telegram telegramOptions
	// Logger — slog запросов и внутренних отказов; nil — умолчание slog.
	Logger *slog.Logger
	// argon2 — стоимость настоящего хэширования в тестах пакета;
	// нулевые параметры сохраняют auth.DefaultArgon2.
	argon2 auth.Argon2Params
}

// Server — собранный сервер: зависимости и маршруты без запуска сети.
type Server struct {
	store    *store.Store
	provider *provider
	app      *app.Service
	auth     *auth.Service
	proxy    *proxy.Proxy
	views    agentViews
	// telegram — поллеры ботов, telegramChannel — канал шины между
	// владельцем роя и его агентами.
	telegram         *telegramBots
	telegramChannel  *telegramChannel
	telegramActivity *telegramActivity
	mux              *http.ServeMux
	cancel           context.CancelFunc

	// artifactsDir — каталог доставки артефактов бутстрапа гостя.
	artifactsDir   string
	artifactOrigin string
	// actorGitDomain — домен Git-идентичности акторов (#249); пусто —
	// идентичность гостю не отдаётся.
	actorGitDomain string
	// actorModels — модели Claude Code акторов (#263); пусто — гостю не
	// отдаются, модель выбирает Claude Code.
	actorModels actormodel.Models

	roleModelCatalog func(context.Context) ([]string, error)
	agentLLM         http.Handler
	imageSnapshots   chan struct{}
}

// New открывает хранилище по cfg.DBPath и собирает сервер целиком.
// Close освобождает базу и каналы.
func New(ctx context.Context, cfg Config, opts Options) (*Server, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}
	srv, err := newFromStore(ctx, cfg, opts, st)
	if err != nil {
		st.Close()
		return nil, err
	}
	return srv, nil
}

// NewFromStore собирает сервер поверх уже открытого хранилища: тестам
// хватает httptest без второй базы.
func NewFromStore(cfg Config, opts Options, st *store.Store) (*Server, error) {
	return newFromStore(context.Background(), cfg, opts, st)
}

func newFromStore(ctx context.Context, cfg Config, opts Options, st *store.Store) (*Server, error) {
	if err := cfg.validateAdapters(); err != nil {
		return nil, err
	}
	if err := st.FailBuildingProjectImages(ctx); err != nil {
		return nil, errors.New("project image recovery failed")
	}
	if err := st.RecoverActorOperations(ctx); err != nil {
		return nil, errors.New("workspace operation recovery failed")
	}
	srv := &Server{store: st, app: app.NewService(st), imageSnapshots: make(chan struct{}, 4), artifactsDir: cfg.artifactsDir, artifactOrigin: cfg.artifactOrigin, actorGitDomain: cfg.ActorGitDomain, actorModels: cfg.ActorModels}
	srv.telegram = newTelegramBots(st, cfg, opts.telegram)
	srv.telegramChannel = newTelegramChannel(srv, srv.telegram)
	srv.telegramActivity = newTelegramActivity(srv)
	srv.telegram.channel = srv.telegramChannel
	srv.provider = &provider{server: srv, registry: cfg.proxmox}
	if err := srv.provider.initialize(cfg); err != nil {
		return nil, err
	}

	authCfg := auth.Config{Secure: cfg.SecureCookies, Secret: cfg.SessionSecret, Argon2: opts.argon2}
	srv.auth = auth.NewService(st, authCfg, time.Now)

	// The agent terminal shares session/CSRF protection. A lifecycle-bound
	// ticker rechecks authorization and the original session, including
	// ordinary requests still waiting for the agent's headers or bodies.
	srv.proxy = proxy.New(proxy.Config{
		Swarms:    proxySwarms{srv.app},
		Authorize: proxyAuthorizer(srv.app),
		// Две проверки по 5 секунд должны уложиться в минутный отзыв.
		RecheckInterval:  45 * time.Second,
		CurrentUser:      srv.agentViewUser,
		RequestHook:      srv.agentViewRequest,
		ResponseHook:     srv.agentViewResponse,
		BeginUpgrade:     srv.beginAgentTerminal,
		Resolve:          srv.provider.resolveTerminal,
		Dial:             srv.provider.dialTerminal,
		TargetValid:      srv.provider.validTerminal,
		Host:             guestTerminalHost,
		Revalidate:       srv.validProxySession,
		RevalidateStream: srv.validProxyStream,
	})
	srv.mux = http.NewServeMux()
	srv.mount()
	srv.mountProxmoxPools(cfg.proxmox)
	srv.mountProxmoxConnections()
	srv.mountProjectSecrets()
	srv.mountAgentRoles()
	srv.mountGitRepositories()
	srv.mountProjectOwnership()
	srv.mountProjectImages()
	srv.mountLists()
	srv.mountTelegramProfile()
	srv.mountLLM(cfg)
	srv.agentLLM = srv.agentLLMHandler(cfg)
	srv.roleModelCatalog = newRoleModelCatalog(cfg)
	proxyCtx, cancel := context.WithCancel(ctx)
	srv.cancel = cancel
	srv.proxy.Start(proxyCtx)
	srv.provider.start(proxyCtx)
	srv.telegram.start(proxyCtx)
	srv.telegramActivity.start(proxyCtx)
	return srv, nil
}

// proxySwarms и proxyAuthorizer отдают прокси рой и проверку прав. Его
// интерфейсы контекста запроса не несут, поэтому чтение идёт с фоновым.
type proxySwarms struct{ app *app.Service }

func (p proxySwarms) SwarmByID(id string) (app.Swarm, bool, error) {
	return p.app.SwarmByID(context.Background(), id)
}

func proxyAuthorizer(service *app.Service) proxy.Authorizer {
	return func(userID string, action app.Action, res app.Resource) (bool, error) {
		return service.Can(context.Background(), userID, action, res)
	}
}

func (s *Server) validProxyStream(r *http.Request) bool {
	if v, ok := r.Context().Value(agentViewKey{}).(agentView); ok {
		return s.validAgentViewAccess(v)
	}
	return s.validProxySession(r)
}

func (s *Server) validProxySession(r *http.Request) bool {
	if v, ok := r.Context().Value(agentViewKey{}).(agentView); ok {
		return s.validAgentView(v)
	}
	cookie, err := r.Cookie(auth.CookieSession)
	if err != nil {
		return false
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id, _, err := auth.NewSessions(s.store, 0).Load(ctx, cookie.Value, time.Now())
	return err == nil && id == user.ID
}

// Close освобождает все зависимости сервера.
func (s *Server) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	// Поллеры и отправитель Telegram пишут в базу: остановлены до её
	// закрытия.
	if s.telegramActivity != nil {
		s.telegramActivity.wait()
	}
	s.telegram.close()
	s.proxy.Close()
	s.provider.close()
	return s.store.Close()
}

// Handler возвращает собранный обработчик: middleware сессий и CSRF
// поверх всех маршрутов, /healthz и статика — без аутентификации.
func (s *Server) Handler() http.Handler {
	browser := s.agentViewHandler(s.browserProtection())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, command.AttachmentPrefix) {
			s.telegramChannel.serveAttachment(w, r)
			return
		}
		if publicGuestSessionEventPath(r.URL.Path) {
			s.serveGuestSessionEvent(w, r)
			return
		}
		if publicGuestRolePromptPath(r.URL.Path) {
			s.serveGuestRolePrompt(w, r)
			return
		}
		if publicProjectSecretPath(r.URL.Path) {
			s.serveGuestProjectSecrets(w, r)
			return
		}
		if publicWorkspacePath(r.URL.Path) {
			s.serveGuestWorkspace(w, r)
			return
		}
		if publicArtifactsPath(r.URL.Path) {
			s.serveGuestArtifacts(w, r)
			return
		}
		if publicAgentLLMPath(r.URL.Path) {
			s.agentLLM.ServeHTTP(w, r)
			return
		}
		if publicGuestPath(r.URL.Path) {
			s.guestRoute(w, r)
			return
		}
		if publicLLMPath(r.URL.Path) {
			// Native clients authenticate with their own backend bearer key,
			// not browser sessions or CSRF. Never parse their session cookies.
			s.mux.ServeHTTP(w, r)
			return
		}
		browser.ServeHTTP(w, r)
	})
}

// mount регистрирует маршруты сервера.
func (s *Server) mount() {
	s.mux.HandleFunc("GET /api/inbox", s.handleInbox)
	s.mux.HandleFunc("GET /api/inbox/{id}", s.handleInbox)
	s.mux.HandleFunc("POST /api/inbox/{id}/read", s.handleInbox)
	s.mux.HandleFunc("POST /api/inbox/{id}/reply", s.handleInbox)
	s.mux.HandleFunc("POST /api/commands/{tool}", s.handleCommand)
	// Проба готовности и панель — до аутентификации (mount в mux до
	// middleware, но healthz обрабатывается здесь же, анонимно).
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /artifacts/{swarm}/{version}", s.handleArtifactView)
	s.auth.Mount(s.mux)
	s.mux.HandleFunc("GET /api/admin/users", s.handleAdminUsers)
	s.mux.HandleFunc("GET /api/projects", s.handleProjects)
	s.mux.HandleFunc("POST /api/projects", s.handleProjects)
	s.mux.HandleFunc("GET /api/projects/{id}", s.handleProjectDetail)
	s.mux.HandleFunc("GET /api/projects/{id}/budget", s.handleProjectBudget)
	s.mux.HandleFunc("PUT /api/projects/{id}/budget", s.handleProjectBudget)
	s.mux.HandleFunc("PUT /api/projects/{id}/capacity", s.handleProjectLimits)
	s.mux.HandleFunc("DELETE /api/projects/{id}", s.handleProjectDelete)
	s.mux.HandleFunc("GET /api/projects/{id}/members", s.handleMemberList)
	s.mux.HandleFunc("POST /api/projects/{id}/members", s.handleMembers)
	s.mux.HandleFunc("DELETE /api/projects/{id}/members/{user}", s.handleMemberDelete)
	s.mux.HandleFunc("GET /api/projects/{id}/swarms", s.handleProjectSwarms)
	s.mux.HandleFunc("POST /api/projects/{id}/swarms", s.handleProjectSwarms)
	s.mux.HandleFunc("GET /api/swarms/{id}", s.handleSwarm)
	s.mux.HandleFunc("DELETE /api/swarms/{id}", s.handleSwarm)
	s.mux.HandleFunc("POST /api/swarms/{id}/transfer", s.handleSwarmTransfer)
	// Агенты роя, профили для их создания и терминал агента под
	// /api/swarms/{id}/proxy/agents/.
	s.mountAgentAPI()
	s.mountStatic()
}

// handleHealthz — проба готовности без аутентификации: сервер отвечает
// и достаёт до своей базы; отказ базы — 503 с причиной.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Дешёвый aggregate-запрос: ошибиться может только база.
	if _, err := s.store.CountActiveAdmins(ctx); err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("database unavailable: " + err.Error() + "\n"))
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// mountStatic раздаёт встроенную панель: единый самодостаточный index.html
// с входом через веб-API.
func (s *Server) mountStatic() {
	index, err := fs.ReadFile(staticFS, "static/index.html")
	if err != nil {
		panic("server: embedded index.html: " + err.Error())
	}
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Корень — панель; всё неперехваченное — 404.
		if r.URL.Path != "/" || r.Method != http.MethodGet {
			writeDetail(w, http.StatusNotFound, "not found")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(index)
	})
}
