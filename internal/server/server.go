package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/models"
)

type CollectProgress struct {
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Text  string `json:"text"`
}

type LastRun struct {
	State    string `json:"state"`
	Finished string `json:"finished"`
	Message  string `json:"message"`
	Seen     int    `json:"seen"`
	NewCount int    `json:"newCount"`
}

type Attention struct {
	Count int    `json:"count"`
	Text  string `json:"text"`
}

type StatusExtra struct {
	Collecting *CollectProgress `json:"collecting"`
	LastRun    *LastRun         `json:"lastRun"`
	NextRun    *string          `json:"nextRun"`
	Catalogue  int64            `json:"catalogue"`
	Attention  *Attention       `json:"attention"`
}

type RecoveredFile struct {
	File string `json:"file"`
	Text string `json:"text"`
}

type StatusResp struct {
	Version    string               `json:"version"`
	Offline    bool                 `json:"offline"`
	Debug      bool                 `json:"debug"`
	Collecting *CollectProgress     `json:"collecting"`
	LastRun    *LastRun             `json:"lastRun"`
	NextRun    *string              `json:"nextRun"`
	Catalogue  int64                `json:"catalogue"`
	Attention  *Attention           `json:"attention"`
	Models     *models.ModelsStatus `json:"models,omitempty"`
	Recovered  []RecoveredFile      `json:"recovered"`

	ExtensionID string `json:"extension_id"`
}

const (
	maxBodyBytes       = 1 << 20
	maxUploadBodyBytes = 2 << 20
	slowThreshold      = 500 * time.Millisecond
)

var counter atomic.Uint64

func init() {
	counter.Store(uint64(time.Now().Unix()))
}

type Options struct {
	Version           string
	Port              int
	Offline           bool
	Debug             bool
	Logger            *slog.Logger
	Static            fs.FS
	Status            func(context.Context) StatusExtra
	ModelsStatus      func() *models.ModelsStatus
	BinaryUploadPaths []string
	UploadLimits      map[string]int64
	BodyLimits        map[string]int64
	Recovered         []RecoveredFile
	ExtensionOrigin   string
	Site              string
	Session           func(*http.Request) (Who, error)
}

type Who struct {
	Account   int64
	Admin     bool
	Temporary bool
}

type whoKey struct{}

func who(ctx context.Context) Who {
	w, _ := ctx.Value(whoKey{}).(Who)
	return w
}

func Account(ctx context.Context) int64 { return who(ctx).Account }

func Admin(ctx context.Context) bool { return who(ctx).Admin }

func WithAccount(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, whoKey{}, Who{Account: id})
}

func New(opts Options, routes func(*http.ServeMux)) http.Handler {
	mux := http.NewServeMux()

	Handle(mux, "GET /api/status", opts.Logger, func(r *http.Request, _ struct{}) (StatusResp, error) {
		resp := StatusResp{Version: opts.Version, Offline: opts.Offline, Debug: opts.Debug, Recovered: opts.Recovered, ExtensionID: strings.TrimPrefix(opts.ExtensionOrigin, "chrome-extension://")}
		if opts.Status != nil {
			extra := opts.Status(r.Context())
			resp.Collecting = extra.Collecting
			resp.LastRun = extra.LastRun
			resp.NextRun = extra.NextRun
			resp.Catalogue = extra.Catalogue
			resp.Attention = extra.Attention
		}
		if opts.ModelsStatus != nil {
			resp.Models = opts.ModelsStatus()
		}
		return resp, nil
	})

	if routes != nil {
		routes(mux)
	}

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound,
			"Refresh the page. Sifty was updated and this address is no longer used.")
	})

	mux.Handle("/", staticHandler(opts.Static))

	return chain(mux, opts)
}

var openRoutes = map[string]bool{"GET /api/version": true, "GET /api/flags": true, "GET /api/access/challenge": true, "POST /api/access-requests": true, "POST /api/access-requests/confirm": true, "POST /api/waitlist": true}

var oauthRoute = regexp.MustCompile(`^GET /api/oauth/[a-z]+/(start|callback)$`)

func chain(h http.Handler, opts Options) http.Handler {
	uploadSet := make(map[string]bool, len(opts.BinaryUploadPaths))
	for _, p := range opts.BinaryUploadPaths {
		uploadSet[p] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		local := allowedHost(r.Host, opts.Port)
		site := opts.Site != "" && strings.EqualFold(r.Host, opts.Site)
		origin := r.Header.Get("Origin")
		if !local && !site {
			writeError(w, http.StatusForbidden,
				"This address may only be opened from this computer.")
			return
		}

		if origin != "" && !extensionRequest(origin, r.URL.Path, opts.ExtensionOrigin) && !(local && allowedOrigin(origin, opts.Port)) && !(site && origin == "https://"+opts.Site) {
			writeError(w, http.StatusForbidden,
				"This address may only be opened from this computer.")
			return
		}

		if p := path.Clean(r.URL.Path); strings.HasPrefix(p, "/api/") && p != "/api/session" && !openRoutes[r.Method+" "+p] && !oauthRoute.MatchString(r.Method+" "+p) {
			var session Who
			var err error
			if opts.Session != nil {
				session, err = opts.Session(r)
			}
			if MapError(w, err, opts.Logger) {
				return
			}
			if session.Account == 0 {
				writeError(w, http.StatusUnauthorized, "Sign in to Sifty.")
				return
			}
			if session.Temporary && r.Method+" "+p != "PUT /api/session/password" {
				writeError(w, http.StatusForbidden, "Change your temporary password first.")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), whoKey{}, session))
		}

		uploadLimit, uploadPolicy := opts.UploadLimits[r.Method+" "+r.URL.Path]
		isBinaryUpload := isMutating(r.Method) && (uploadSet[r.URL.Path] || uploadPolicy)
		isJSON := IsJSON(r)

		if isMutating(r.Method) && !isBinaryUpload && !isJSON {
			writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json.")
			return
		}

		bodyLimit := int64(maxBodyBytes)
		if isBinaryUpload {
			bodyLimit = maxUploadBodyBytes
			if uploadPolicy && !isJSON {
				bodyLimit = uploadLimit
			}
		}
		for prefix, limit := range opts.BodyLimits {
			if strings.HasPrefix(r.Method+" "+r.URL.Path, prefix) {
				bodyLimit = max(bodyLimit, limit)
			}
		}
		if r.ContentLength > bodyLimit {
			writeError(w, http.StatusRequestEntityTooLarge, "Request body too large.")
			return
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
		}

		rw := &responseWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				id := counter.Add(1)
				opts.Logger.Error("panic in handler",
					"id", id,
					"method", r.Method,
					"path", r.URL.Path,
					"panic", fmt.Sprintf("%v", rec),
				)
				writeError(rw, http.StatusInternalServerError,
					fmt.Sprintf("Internal error, see log #%d", id))
			}
		}()

		h.ServeHTTP(rw, r)

		elapsed := time.Since(start)
		if elapsed >= slowThreshold {
			opts.Logger.Warn("slow request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rw.written(),
				"duration", elapsed,
			)
		}
	})
}

func IsJSON(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
}

func allowedHost(host string, port int) bool {
	portStr := fmt.Sprintf("%d", port)
	return host == "127.0.0.1:"+portStr || host == "localhost:"+portStr
}

func allowedOrigin(origin string, port int) bool {
	portStr := fmt.Sprintf("%d", port)
	return origin == "http://127.0.0.1:"+portStr || origin == "http://localhost:"+portStr
}

func extensionRequest(origin, urlPath, extensionOrigin string) bool {
	return extensionOrigin != "" && origin == extensionOrigin && strings.HasPrefix(path.Clean(urlPath), "/api/extension/")
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func staticHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fsys == nil {
			http.Error(w, "The frontend was not built. Run make build.", http.StatusOK)
			return
		}

		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		f, err := fsys.Open(path)
		if err == nil {
			f.Close()
			if strings.HasPrefix(path, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			http.FileServerFS(fsys).ServeHTTP(w, r)
			return
		}

		if strings.HasPrefix(path, "assets/") {
			http.NotFound(w, r)
			return
		}
		idx, err := fsys.Open("index.html")
		if err != nil {
			http.Error(w, "The frontend was not built. Run make build.", http.StatusOK)
			return
		}
		defer idx.Close()
		content, _ := io.ReadAll(idx)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		w.Write(content)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func MapError(w http.ResponseWriter, err error, logger *slog.Logger) bool {
	if err == nil {
		return false
	}
	switch e := err.(type) {
	case apperr.Invalid:
		writeError(w, http.StatusUnprocessableEntity, e.Message)
	case apperr.NotFound:
		writeError(w, http.StatusNotFound, e.Message)
	case apperr.Gone:
		writeError(w, http.StatusGone, e.Message)
	case apperr.Conflict:
		writeError(w, http.StatusConflict, e.Message)
	case apperr.Forbidden:
		writeError(w, http.StatusForbidden, e.Message)
	case apperr.Busy:
		writeError(w, http.StatusLocked, e.Message)
	case apperr.Unauthorized:
		body := map[string]any{"error": e.Message}
		if e.NoAccount {
			body["noAccount"] = true
		}
		writeJSON(w, http.StatusUnauthorized, body)
	case apperr.TooManyRequests:
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": e.Message, "retryAfter": e.RetryAfter})
	case apperr.ServiceUnavailable:
		writeError(w, http.StatusServiceUnavailable, e.Message)
	case apperr.BadGateway:
		if e.Err != nil {
			logger.Warn("upstream error", "err", e.Err)
		}
		writeError(w, http.StatusBadGateway, e.Message)
	default:
		id := counter.Add(1)
		logger.Error("internal error", "id", id, "error", err)
		writeError(w, http.StatusInternalServerError,
			fmt.Sprintf("Internal error, see log #%d", id))
	}
	return true
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (rw *responseWriter) WriteHeader(status int) {
	rw.status = status
	rw.ResponseWriter.WriteHeader(status)
}

func (rw *responseWriter) written() int {
	if rw.status == 0 {
		return http.StatusOK
	}
	return rw.status
}
