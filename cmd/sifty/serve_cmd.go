package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/sifty-works/sifty-server/extension"
	"github.com/sifty-works/sifty-server/internal/analysis"
	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/application"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/locate"
	imail "github.com/sifty-works/sifty-server/internal/mail"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
	"github.com/sifty-works/sifty-server/internal/source"
	"github.com/sifty-works/sifty-server/internal/upkeep"
	"github.com/sifty-works/sifty-server/internal/websearch"
	"github.com/sifty-works/sifty-server/web"
)

const (
	lockFileName = "sifty.lock"
	logDir       = "logs"
	dbFileName   = "sifty.db"
)

var serveClock = time.Now

func cmdServe(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags, err := parseServeFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}

	dataDir, err := filepath.Abs(resolveDataDir(flags.dataDir))
	if err != nil {
		return fmt.Errorf("resolving data dir: %w", err)
	}

	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("creating data dir %s: %w", dataDir, err)
	}

	lockPath := filepath.Join(dataDir, lockFileName)
	lockFile, err := acquireLock(lockPath)
	if err != nil {
		fmt.Fprintf(stderr, "Another Sifty is already running on this data folder (%s)\n", dataDir)
		return fmt.Errorf("lock: %w", err)
	}
	defer lockFile.Close()

	settingsPath := filepath.Join(dataDir, settingsFileName)
	store, cfgResult, err := config.Open(settingsPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}
	cfg := store.Get()

	secrets, secretsErr := models.OpenCredentials(os.Getenv("CREDENTIALS_DIRECTORY"))
	var mailAddr imail.Address
	var mailAddrOK bool
	if rawURL := secrets.Get("MAIL_URL"); rawURL != "" {
		if a, parseErr := imail.ParseURL(rawURL); parseErr == nil {
			mailAddr, mailAddrOK = a, true
		}
	}
	mailPassword := func() string {
		if mailAddrOK {
			return mailAddr.Password()
		}
		return ""
	}()
	keys := heldKeys(store, secrets, mailPassword)
	scrubErr := scrubLogs(filepath.Join(dataDir, logDir), keys())

	logger, setLogKeys, logClose, err := openLog(dataDir, serveClock, stderr)
	if err != nil {
		return fmt.Errorf("opening log: %w", err)
	}
	defer logClose()
	setLogKeys(keys)

	if scrubErr != nil {
		logger.Warn("old log lines not scrubbed", "err", scrubErr)
	}
	if secretsErr != nil {
		logger.Warn("credential folder not read", "err", secretsErr)
	}
	old := filepath.Join(dataDir, "secrets.env")
	if _, err := os.Stat(old); err == nil {
		logger.Warn("secrets.env is no longer read: move its keys into the credential folder and delete it", "file", old)
	}
	if cfgResult.SaveErr != nil {
		logger.Warn("restored settings not written", "err", cfgResult.SaveErr)
	}
	recovered := []server.RecoveredFile{}
	if cfgResult.Err != "" {
		recovered = append(recovered, server.RecoveredFile{File: "sifty.yaml", Text: settingsRecoveryText(cfgResult)})
	}
	if len(cfgResult.Unknown) > 0 {
		recovered = append(recovered, server.RecoveredFile{File: "sifty.yaml", Text: config.IgnoredSentence(cfgResult.Unknown)})
	}

	if brokenSite, siteErr := source.LoadSites(filepath.Join(dataDir, "vocab", "sites.yaml")); siteErr != nil {
		var siteRefused source.SitesRefused
		recovered = append(recovered, server.RecoveredFile{File: "sites.yaml", Text: vocabRecoveryText("site descriptions", "sites.yaml", brokenSite, errors.As(siteErr, &siteRefused), siteRefused.Reason)})
	}

	templates, brokenForms, formsErr := formread.LoadTemplates(filepath.Join(dataDir, "vocab", "forms.yaml"))
	if formsErr != nil {
		var formsRefused formread.Refused
		recovered = append(recovered, server.RecoveredFile{File: "forms.yaml", Text: vocabRecoveryText("form templates", "forms.yaml", brokenForms, errors.As(formsErr, &formsRefused), formsRefused.Reason)})
	}

	for _, r := range recovered {
		fmt.Fprintf(stderr, "recovered %s: %s\n", r.File, r.Text)
	}

	if flags.port >= 0 {
		cfg.Port = flags.port
	}
	if flags.debug {
		cfg.Debug = true
	}
	offline := flags.offline

	dbPath := filepath.Join(dataDir, dbFileName)
	database, err := db.OpenCurrent(dbPath, db.Migrations)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}
	defer database.Close()

	gate := models.NewGate(database, store, offline, secrets, logger)
	defer gate.Stop(context.Background())
	broker := newRelayBroker(time.Now)
	gate.SetBroker(broker, accountChoice(database))

	var fetcher fetch.Fetcher
	if flags.replayDir != "" {
		rm, err := fetchtest.Load(flags.replayDir)
		if err != nil {
			return fmt.Errorf("loading replay dir: %w", err)
		}
		rm.OnMiss = func(url string) { logger.Info("replay: not recorded " + url) }
		fetcher = rm
	} else {
		fetcher = fetch.New(fetch.Options{
			Blocks:  fetch.NewDomainBlocks(database),
			Offline: offline,
		})
	}

	search := websearch.New(store, func(env string) string {
		return cmp.Or(os.Getenv(env), gate.Secrets().Get(env))
	}, offline)

	cat := catalog.New(database, time.Now)
	r := runner.New(database, map[string]int{"net": 4, "cpu": 1}, time.Now, logger)
	r.SetPause(gate.IsPaused)

	filesDir := filepath.Join(dataDir, filesDirName)
	rules := registerJobKinds(r, database, store, gate, cat, fetcher, logger, offline, time.Now, formread.NewReader(fetcher, templates), search, filesDir, filepath.Join(dataDir, logDir))
	queueUnsearched(ctx, database, r, logger)
	if n, err := candidate.ResetInterruptedAnalyses(ctx, database); err != nil {
		logger.Warn("interrupted analyses not reset", "err", err)
	} else if n > 0 {
		logger.Info("interrupted analyses set back to ready", "count", n)
	}
	rd := &reading{database: database, store: store, runner: r, ready: gate.Ready}
	recomputeFit := enqueueRecomputeFit(database, r, logger, rd)
	recomputeFit()

	blocked := offline && flags.replayDir == ""
	col := collect.New(store, cat, r, fetcher, database, blocked, nil, logger)
	col.Follow = func(ctx context.Context) error {
		return errors.Join(queueAnalysis(ctx, database, r), rd.queue(ctx))
	}
	col.Register()

	col.OnTick = func(now time.Time) {
		queueDue(now, r, !blocked, false)
		if err := queueShortlistChecks(context.Background(), now, r, database, gate, func(ctx context.Context, accountID int64) bool {
			return auth.HasOwnModel(ctx, database, accountID)
		}); err != nil {
			logger.Warn("shortlist checks not queued", "err", err)
		}
	}
	queueDue(time.Now(), r, !blocked, true)

	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listening on %s: %w", addr, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	collectActive := func() bool {
		return len(r.Active("collect")) > 0
	}

	extensionOrigin, err := extension.Origin()
	if err != nil {
		return err
	}

	var mailSender imail.Sender
	if secrets.Get("MAIL_URL") != "" && !mailAddrOK {
		logger.Warn("MAIL_URL is invalid, sign-up disabled")
	} else if mailAddrOK && !offline && flags.site != "" {
		mailSender = newMailSender(mailAddr)
	}

	accounts := auth.New(database, serveClock)
	accounts.Offer(flags.site, offered(flags.site, secrets))
	handler := server.New(server.Options{
		Version:           version,
		Port:              port,
		Offline:           offline,
		Debug:             cfg.Debug,
		Logger:            logger,
		Static:            web.StaticFS(),
		Status:            col.StatusFunc(),
		ModelsStatus:      gate.Status,
		BinaryUploadPaths: []string{"/api/me/photo", "/api/documents"},
		Recovered:         recovered,
		ExtensionOrigin:   extensionOrigin,
		Site:              flags.site,
		Session:           hasSession(accounts),
	}, func(mux *http.ServeMux) {
		sourceNames := func() map[string]string {
			cfg := store.Get()
			m := make(map[string]string, len(cfg.Sources))
			for _, s := range cfg.Sources {
				if key, err := config.SourceKey(s.URL); err == nil {
					m[key] = s.Name
				}
			}
			return m
		}
		registerAllRoutes(mux, logger, gate, database, time.Now, collectActive, sourceNames, rules, recomputeFit, filesDir, candidate.Readers{PDF: candidate.ProgramText{Program: "pdftotext", Args: []string{"-", "-"}}, Pages: fetcher}, col, r, gate.Ready, filepath.Join(dataDir, logDir), keys, rd, gate, search, accounts, flags.site, mailSender, features.New(database, func() map[string]bool { return store.Get().Features }), func(ctx context.Context, accountID int64) bool {
			return auth.HasOwnModel(ctx, database, accountID)
		}, broker)
	})

	srv := &http.Server{
		Handler:      handler,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	listenMsg := fmt.Sprintf("Listening on http://127.0.0.1:%d", port)
	logger.Info(listenMsg)
	fmt.Fprintln(stdout, listenMsg)

	bgCtx, bgCancel := context.WithCancel(context.Background())
	runnerDone := make(chan struct{})
	defer func() {
		bgCancel()
		select {
		case <-runnerDone:
		case <-time.After(5 * time.Second):
			logger.Warn("runner: jobs still running after 5 s at shutdown")
		}
	}()
	go func() {
		r.Start(bgCtx)
		close(runnerDone)
	}()
	go col.Ticker(bgCtx)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		bgCancel()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		return srv.Shutdown(shutCtx)
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}
}

func acquireLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func settingsRecoveryText(r config.OpenResult) string {
	used := "The default settings are used"
	if r.Backup != "" {
		used = "The settings of the backup backups/" + r.Backup + " are used"
	}
	if r.Broken == "" {
		return "Your settings file could not be used and could not be moved aside, so it was left as it is. " + r.Err + " " + used + " for this run."
	}
	switch {
	case r.SaveErr != nil:
		used += " for this run; they could not be written, so set them again in Settings."
	case r.Backup != "":
		used = "The settings were restored from the backup backups/" + r.Backup + "."
	default:
		used += "."
	}
	return "Your settings file could not be used and was moved to " + r.Broken + ". " + r.Err + " " + used
}

func vocabRecoveryText(what, file, broken string, refused bool, reason string) string {
	prefix, builtIn := "Your "+what+" file vocab/"+file+" ", " The built-in "+what+" are used"
	switch {
	case !refused:
		return prefix + "could not be read." + builtIn + "."
	case broken == "":
		return prefix + "could not be used and could not be moved aside, so it was left as it is. " + reason + builtIn + " for this run."
	}
	return prefix + "could not be used and was moved to " + broken + ". " + reason + builtIn + "."
}

type rotatingLogFile struct {
	mu      sync.Mutex
	dir     string
	now     func() time.Time
	current *os.File
	date    string
}

func openRotatingLogFile(dir string, now func() time.Time) (*rotatingLogFile, error) {
	today := now().Format("2006-01-02")
	path := filepath.Join(dir, "sifty-"+today+".log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	return &rotatingLogFile{dir: dir, now: now, current: f, date: today}, nil
}

func (r *rotatingLogFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	today := r.now().Format("2006-01-02")
	if today != r.date {
		r.current.Close()
		path := filepath.Join(r.dir, "sifty-"+today+".log")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return 0, err
		}
		r.current, r.date = f, today
	}
	return r.current.Write(p)
}

func (r *rotatingLogFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != nil {
		return r.current.Close()
	}
	return nil
}

func openLog(dataDir string, now func() time.Time, stderr io.Writer) (*slog.Logger, func(func() []string), func(), error) {
	logsDir := filepath.Join(dataDir, logDir)
	if err := os.MkdirAll(logsDir, 0700); err != nil {
		return nil, nil, nil, err
	}

	logFile, err := openRotatingLogFile(logsDir, now)
	if err != nil {
		return nil, nil, nil, err
	}

	opts := &slog.HandlerOptions{Level: slog.LevelDebug}
	mask := &keyMask{}
	logger := slog.New(slog.NewMultiHandler(slog.NewTextHandler(maskedWriter{stderr, mask}, opts), slog.NewJSONHandler(maskedWriter{logFile, mask}, opts)))

	return logger, mask.setKeys, func() { logFile.Close() }, nil
}

func runRetention(ctx context.Context, j *runner.Job, cat *catalog.Catalog, database *db.DB, log *slog.Logger, filesDir, logsDir string, now time.Time, maxAgeMonths int) error {
	var oldest time.Time
	if maxAgeMonths > 0 {
		oldest = now.AddDate(0, -maxAgeMonths, 0)
	}
	ids, err := cat.Removable(ctx, now.UTC().Add(-24*time.Hour), oldest)
	if err != nil {
		return fmt.Errorf("retention: load: %w", err)
	}
	j.Progress(0, len(ids), "")

	for done, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := cat.Delete(ctx, id); err != nil {
			return fmt.Errorf("retention: delete %d: %w", id, err)
		}
		j.Progress(done+1, len(ids), "")
	}
	log.Info("retention: removed expired and old undecided vacancies", "count", len(ids))
	if len(ids) > 0 {
		if err := cat.OptimizeIndex(ctx); err != nil {
			log.Warn("retention: optimize index", "error", err)
		}
	}

	if err := auth.Purge(ctx, database, now); err != nil {
		return fmt.Errorf("retention: auth: %w", err)
	}
	if err := auth.PurgeSignups(ctx, database, now); err != nil {
		return fmt.Errorf("retention: signups: %w", err)
	}

	purged, err := auth.PurgeUnused(ctx, database, now, func(id int64) error {
		return candidate.RemoveAccountFiles(filesDir, id)
	})
	if err != nil {
		return fmt.Errorf("retention: purge accounts: %w", err)
	}
	log.Info("retention: removed expired member accounts", "count", len(purged))

	modelCallCutoff := now.UTC().Add(-90 * 24 * time.Hour)
	if _, err := database.ExecContext(ctx, `DELETE FROM model_call WHERE created_at < ?`, modelCallCutoff.Format(time.RFC3339)); err != nil {
		return fmt.Errorf("retention: model_call: %w", err)
	}

	logCutoff := now.Add(-14 * 24 * time.Hour)
	if entries, err := os.ReadDir(logsDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err == nil && info.ModTime().Before(logCutoff) {
				os.Remove(filepath.Join(logsDir, e.Name()))
			}
		}
	}
	return nil
}

func due(now time.Time, r *runner.Runner, kind string, period time.Duration, never bool) bool {
	last, ok := r.Last(kind)
	return !ok && never || ok && now.After(last.Created.Add(period))
}

func queueShortlistChecks(ctx context.Context, now time.Time, r *runner.Runner, database *db.DB, gate modelSource, allow func(context.Context, int64) bool) error {
	last, ok := r.Last("recompute_fit")
	if !ok || len(r.Active("recompute_fit", analysis.Kind, analysis.ReadKind)) > 0 || now.Before(last.Updated.Add(2*time.Minute)) || gate.Ready(models.NamedTask("shortlist_check").Work) != nil {
		return nil
	}
	return inbox.QueueDueChecks(ctx, database, allow, func(kind, subject string) (int64, error) {
		profileID, _, _ := shortlistcheck.ParseSubject(subject)
		var account int64
		database.QueryRowContext(ctx, `SELECT account FROM profile WHERE id=?`, profileID).Scan(&account)
		serialKey := ""
		if account != 0 {
			serialKey = "account:" + strconv.FormatInt(account, 10)
		}
		return r.Enqueue(runner.Spec{Kind: kind, Subject: subject, SerialKey: serialKey})
	})
}

func queueDue(now time.Time, r *runner.Runner, online, start bool) {
	if due(now, r, "retention", 24*time.Hour, true) {
		r.Enqueue(runner.Spec{Kind: "retention"})
	}
	if online && due(now, r, upkeep.RatesKind, 7*24*time.Hour, !start) {
		r.Enqueue(runner.Spec{Kind: upkeep.RatesKind, Priority: -1})
	}
}

type modelSource interface {
	Ready(work string) error
	For(kind, class string, vacancy ...int64) models.Model
	ForAccount(kind, class string, accountID int64, vacancy ...int64) models.Model
	CountSearch(ctx context.Context, class string, vacancy int64) error
}

func accountChoice(database *db.DB) func(ctx context.Context, accountID int64, kind string) (string, string, bool, int, error) {
	return func(ctx context.Context, accountID int64, kind string) (string, string, bool, int, error) {
		c, err := auth.GetChoice(ctx, database, accountID)
		if err != nil {
			return "", "", false, 0, err
		}
		model := c.ModelCheck
		if kind == "preparation" || kind == "rewriting" {
			model = c.ModelAnswers
		}
		return c.Provider, model, c.AllowPaidBulk, c.DailyLimit, nil
	}
}

func fitRules(store *config.Store, kept *upkeep.Rates) func() fit.Rules {
	return func() fit.Rules {
		c := store.Get()
		rates, fetched := map[string]float64{}, kept.Get()
		maps.Copy(rates, c.Rates)
		for _, cur := range config.Currencies {
			if rate, ok := fetched[cur.Code]; ok && c.Rates[cur.Code] == cur.Rate {
				rates[cur.Code] = rate
			}
		}
		return fit.Rules{Weights: c.Weights, Rates: rates, OnlyWhenStated: c.OnlyWhenStated}
	}
}

func registerJobKinds(r *runner.Runner, database *db.DB, store *config.Store, gate modelSource, cat *catalog.Catalog, fetcher fetch.Fetcher, logger *slog.Logger, offline bool, now func() time.Time, forms formread.FormReader, search websearch.WebSearch, filesDir, logsDir string) func() fit.Rules {
	kept := upkeep.NewRates(database)
	if err := kept.Load(context.Background()); err != nil {
		logger.Warn("kept exchange rates not loaded", "err", err)
	}
	rules := fitRules(store, kept)
	r.Register(runner.Kind{
		Name:   upkeep.RatesKind,
		Resume: true,
		After:  []string{"recompute_fit"},
		Then:   []string{"recompute_fit"},
		Run:    func(runCtx context.Context, _ *runner.Job) error { return kept.Refresh(runCtx, fetcher) },
	})

	r.Register(runner.Kind{
		Name:   "recompute_fit",
		Resume: true,
		After:  []string{analysis.Kind},
		Run: func(runCtx context.Context, j *runner.Job) error {
			rel, err := j.Lane(runCtx, "cpu")
			if err != nil {
				return err
			}
			defer rel()
			return fit.Recompute(runCtx, database, rules, j.Progress)
		},
	})

	analysis.HostRoles = analysis.Roles{Of: source.Role, Pairs: source.Roles}
	r.Register(runner.Kind{
		Name:   analysis.Kind,
		Resume: true,
		Serial: true,
		Then:   []string{"recompute_fit"},
		Run:    analysis.Job(database, loadForAnalysis(database)),
	})

	r.Register(runner.Kind{
		Name:    analysis.ReadKind,
		Resume:  true,
		Serial:  true,
		Patient: true,
		Then:    []string{"recompute_fit"},
		Run: analysis.ReadJob(database, loadForAnalysis(database),
			func(class string, vid int64) models.Model {
				return gate.For(models.NamedTask("read_domain").Work, class, vid)
			},
			func() bool { return store.Get().PreciseReadingOn() }),
	})

	r.Register(runner.Kind{
		Name:      shortlistcheck.Kind,
		Resume:    true,
		SerialKey: true,
		Run: func(runCtx context.Context, j *runner.Job) error {
			profileID, _, err := shortlistcheck.ParseSubject(j.Subject)
			if err != nil {
				return runner.Permanent(fmt.Errorf("shortlist_check: bad subject %q: %w", j.Subject, err))
			}
			account, err := candidate.ProfileAccount(runCtx, database, profileID)
			if err != nil {
				return fmt.Errorf("shortlist_check: get account: %w", err)
			}
			return runShortlistCheck(runCtx, j, database,
				func(vid int64) models.Model {
					return gate.ForAccount(models.NamedTask("shortlist_check").Work, "background", account, vid)
				}, now)
		},
	})

	r.Register(runner.Kind{
		Name:   locate.Kind,
		Resume: true,
		Run:    locate.Run(database, locate.Finder{Fetcher: fetcher, Boards: boardLists{fetcher}, Search: search, Model: gate.For, Count: gate.CountSearch}, now, searchLimits[0], searchLimits[1]),
		Follow: func(runCtx context.Context, j *runner.Job, enqueue func(runner.Spec) (int64, error)) error {
			return application.QueuePrepare(runCtx, database, enqueue, j.Subject)
		},
	})

	r.Register(runner.Kind{
		Name:    "analyze_document",
		Resume:  false,
		Patient: true,
		Run: func(runCtx context.Context, j *runner.Job) error {
			id, err := strconv.ParseInt(j.Subject, 10, 64)
			if err != nil {
				return runner.Permanent(fmt.Errorf("analyze_document: bad subject %q: %w", j.Subject, err))
			}
			_, account, exists, err := candidate.DocumentText(runCtx, database, id)
			if err != nil {
				return fmt.Errorf("analyze_document: get account: %w", err)
			}
			if !exists {
				return runner.Permanent(fmt.Errorf("analyze_document: document %d not found", id))
			}
			return runAnalyzeDocument(runCtx, j, database, gate.ForAccount(models.NamedTask("document_proposals").Work, "background", account))
		},
	})

	answerer := func(vacancy int64) answer.Answerer {
		return answer.Coded{Data: answerData{database}, Rest: answer.Drafter{Model: memberModel{source: gate, kind: models.NamedTask("draft_answers").Work, class: "background", vacancy: []int64{vacancy}}}}
	}
	r.Register(runner.Kind{
		Name: "classify_facts",
		Run: func(runCtx context.Context, j *runner.Job) error {
			account, err := strconv.ParseInt(j.Subject, 10, 64)
			if err != nil {
				return fmt.Errorf("classify_facts: bad subject %q: %w", j.Subject, err)
			}
			return candidate.ClassifyNew(runCtx, database, account, gate.ForAccount(models.NamedTask("classify_facts").Work, "background", account), func(me candidate.MeData) func(string) string { return answer.Scrubber(privateTerms(me)) })
		},
	})

	r.Register(runner.Kind{
		Name: formread.Kind,
		Run: forAccount(func(runCtx context.Context, j *runner.Job) error {
			return application.Prepare(runCtx, j, database, vacancyCatalogue{database}, forms, answerer, now)
		}),
	})
	r.Register(runner.Kind{
		Name: formread.AnswerKind,
		Run: forAccount(func(runCtx context.Context, j *runner.Job) error {
			return application.AnswerStored(runCtx, j, database, vacancyCatalogue{database}, answerer)
		}),
	})

	r.Register(runner.Kind{
		Name:   "retention",
		Resume: true,
		Run: func(runCtx context.Context, j *runner.Job) error {
			return runRetention(runCtx, j, cat, database, logger, filesDir, logsDir, now(), store.Get().Collection.MaxAgeMonths)
		},
	})
	return rules
}
