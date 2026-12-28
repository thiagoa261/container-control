package web

import (
	"embed"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/thiagoa261/container-control/internal/auth"
	"github.com/thiagoa261/container-control/internal/containers"
	"github.com/thiagoa261/container-control/internal/mcp"
	"github.com/thiagoa261/container-control/internal/schedule"
	"github.com/thiagoa261/container-control/internal/store"
)

//go:embed static
var staticFiles embed.FS

const maxFormBytes = 64 << 10

type Deps struct {
	Store        *store.Store
	Sessions     *auth.Sessions
	ServerName   string
	CookieSecure bool
	TrustProxy   bool
	Location     *time.Location
	Containers   *containers.Service

	// EncryptionKey protege a chave do dois fatores guardada no banco.
	EncryptionKey [32]byte
}

type server struct {
	Deps
	loginLimiter *auth.Limiter
	codeLimiter  *auth.Limiter
	twoFactor    *auth.TwoFactor
	challenges   *auth.Challenges
	tokens       *auth.Tokens
	book         *schedule.Book

	// Cada verificação de senha usa 64 MiB; a vaga limita quantas rodam ao mesmo tempo.
	passwordSlot chan struct{}
	dummyHash    func() string
}

func NewServer(deps Deps) http.Handler {
	s := &server{
		Deps:         deps,
		loginLimiter: auth.NewLimiter(5, time.Minute),
		codeLimiter:  auth.NewLimiter(10, 10*time.Minute),
		twoFactor:    auth.NewTwoFactor(deps.Store, deps.EncryptionKey),
		challenges:   auth.NewChallenges(),
		tokens:       auth.NewTokens(deps.Store),
		book:         schedule.NewBook(deps.Store, deps.Containers, deps.Location),
		passwordSlot: make(chan struct{}, 2),
		dummyHash: sync.OnceValue(func() string {
			hash, _ := auth.HashPassword("senha que ninguém usa")
			return hash
		}),
	}

	private := http.NewServeMux()
	private.HandleFunc("GET /{$}", s.containersPage)
	private.HandleFunc("GET /partials/containers", s.containersPartial)
	private.HandleFunc("GET /events", s.events)
	private.HandleFunc("GET /containers/{name}", s.containerPage)
	private.HandleFunc("GET /containers/{name}/logs", s.containerLogs)
	private.HandleFunc("GET /containers/{name}/confirm/{action}", s.confirmAction)
	private.HandleFunc("POST /containers/{name}/{action}", s.runAction)
	private.HandleFunc("GET /schedules", s.schedulesPage)
	private.HandleFunc("POST /schedules", s.createSchedule)
	private.HandleFunc("GET /schedules/new", s.newSchedule)
	private.HandleFunc("GET /schedules/preview", s.previewSchedule)
	private.HandleFunc("PUT /schedules/{id}", s.updateSchedule)
	private.HandleFunc("DELETE /schedules/{id}", s.deleteSchedule)
	private.HandleFunc("GET /schedules/{id}/edit", s.editSchedule)
	private.HandleFunc("GET /schedules/{id}/delete", s.confirmDeleteSchedule)
	private.HandleFunc("POST /schedules/{id}/toggle", s.toggleSchedule)
	private.HandleFunc("GET /history", s.history)
	private.HandleFunc("GET /account", s.accountPage)
	private.HandleFunc("GET /account/two-factor/new", s.newTwoFactor)
	private.HandleFunc("POST /account/two-factor", s.enableTwoFactor)
	private.HandleFunc("GET /account/two-factor/disable", s.confirmDisableTwoFactor)
	private.HandleFunc("POST /account/two-factor/disable", s.disableTwoFactor)
	private.HandleFunc("GET /account/tokens/new", s.newToken)
	private.HandleFunc("POST /account/tokens", s.createToken)
	private.HandleFunc("GET /account/tokens/{id}/revoke", s.confirmRevokeToken)
	private.HandleFunc("DELETE /account/tokens/{id}", s.revokeToken)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ok")
	})

	mux.Handle("GET /static/", http.FileServerFS(staticFiles))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("GET /login/code", s.loginCodePage)
	mux.HandleFunc("POST /login/code", s.loginCode)
	mux.HandleFunc("POST /logout", s.logout)
	mux.Handle("/mcp", mcp.NewHandler(mcp.Deps{
		Store:      deps.Store,
		Tokens:     s.tokens,
		Containers: deps.Containers,
		Book:       s.book,
		Location:   deps.Location,
	}))
	// Programas de MCP procuram aqui um login por OAuth; sem isto, receberiam a tela de login.
	mux.Handle("/.well-known/", http.NotFoundHandler())
	mux.Handle("/", s.requireUser(private))

	return securityHeaders(http.NewCrossOriginProtection().Handler(limitBody(mux)))
}
