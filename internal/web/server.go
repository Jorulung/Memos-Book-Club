package web

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"memos-book-club/internal/auth"
	"memos-book-club/internal/books"
	"memos-book-club/internal/config"
	"memos-book-club/internal/store"
)

type Deps struct {
	Cfg    *config.Config
	Store  *store.Store
	Crypto *auth.Crypto
	Logger *slog.Logger
}

type Server struct {
	cfg    *config.Config
	store  *store.Store
	crypto *auth.Crypto
	lookup *books.OpenLibrary
	locks  sync.Map // user id to *sync.Mutex
	// when each user last pulled from Memos on opening the library
	pulled sync.Map
	// incomplete book info from a failed lookup, kept for a while
	infoFailed sync.Map
	// users with a live stream starting or running, and those connected
	watching, live sync.Map
	liveCancel     sync.Map // user id to context.CancelFunc
	debounce       time.Duration
	// pending "Want to Read" memo updates
	timerMu sync.Mutex
	timers  map[int64]*time.Timer
	logger  *slog.Logger
	// One limiter per auth endpoint, so each has its own global backstop.
	passwordLimiter *auth.LoginLimiter
	tokenLimiter    *auth.LoginLimiter
	tmpls           map[string]*templateSet
	csrf            *http.CrossOriginProtection
}

func NewServer(d Deps) (*Server, error) {
	s := &Server{
		cfg:             d.Cfg,
		store:           d.Store,
		crypto:          d.Crypto,
		lookup:          books.NewOpenLibrary(),
		timers:          map[int64]*time.Timer{},
		debounce:        3 * time.Second,
		logger:          d.Logger,
		passwordLimiter: auth.NewLoginLimiter(5, 15*time.Minute, 60),
		tokenLimiter:    auth.NewLoginLimiter(5, 15*time.Minute, 60),
		csrf:            http.NewCrossOriginProtection(),
	}
	s.lookup.GoogleKey = d.Cfg.GoogleBooksKey
	if err := s.loadTemplates(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.routes(mux)

	// Wrapped inside out: the last line runs first. The session must be loaded
	// before the CSRF check, which needs it for the token fallback.
	h := http.Handler(mux)
	h = s.csrfMiddleware(h)
	h = s.sessionMiddleware(h)
	h = s.maxBodyMiddleware(1 << 20)(h) // forms only; raise per route for CSV upload
	h = s.headersMiddleware(h)
	h = s.recoverMiddleware(h)
	h = s.loggingMiddleware(h)
	return h
}
