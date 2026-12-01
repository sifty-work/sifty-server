package main

import (
	"cmp"
	"context"
	"database/sql"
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
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/locate"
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
	logMaxBytes  = 10 << 20
	lockFileName = "sifty.lock"
	logDir       = "logs"
	logFileName  = "sifty.log"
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

	secrets, secretsErr := models.OpenSecrets(filepath.Join(dataDir, "secrets.env"))
	keys := heldKeys(store, secrets)
	scrubErr := scrubLogs(filepath.Join(dataDir, logDir), keys())

	logger, setLogKeys, logClose, err := openLog(dataDir, stderr)
	if err != nil {
		return fmt.Errorf("opening log: %w", err)
	}
	defer logClose()
	setLogKeys(keys)

	if scrubErr != nil {
		logger.Warn("old log lines not scrubbed", "err", scrubErr)
	}
	if secretsErr != nil {
		logger.Warn("secrets.env load failed", "err", secretsErr)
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
		recovered = append(recovered, server.RecoveredFile{File: "sites.yaml", Text: sitesRecoveryText(brokenSite, siteErr)})
	}

	templates, brokenForms, formsErr := formread.LoadTemplates(filepath.Join(dataDir, "vocab", "forms.yaml"))
	if formsErr != nil {
		recovered = append(recovered, server.RecoveredFile{File: "forms.yaml", Text: formsRecoveryText(brokenForms, formsErr)})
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
	database, err := db.Open(dbPath, db.Migrations)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}
	defer database.Close()
	if err := ownPersonalRows(ctx, database, filepath.Join(dataDir, filesDirName)); err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}

	gate := models.NewGate(database, store, offline, secrets, logger)
	defer gate.Stop(context.Background())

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

	rules := registerJobKinds(r, database, store, gate, cat, fetcher, logger, offline, time.Now, formread.NewReader(fetcher, templates), search)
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
		if err := queueShortlistChecks(context.Background(), now, r, database, gate); err != nil {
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

	filesDir := filepath.Join(dataDir, filesDirName)

	extensionOrigin, err := extension.Origin()
	if err != nil {
		return err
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
		Pending: func(ctx context.Context) (int, error) {
			waiting, err := accounts.List(ctx, true, 0)
			return len(waiting), err
		},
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
		registerAllRoutes(mux, logger, gate, database, time.Now, collectActive, sourceNames, rules, recomputeFit, filesDir, candidate.Readers{PDF: candidate.ProgramText{Program: "pdftotext", Args: []string{"-", "-"}}, Pages: fetcher}, col, r, gate.Ready, filepath.Join(dataDir, logDir, logFileName), keys, rd, gate, search, accounts, flags.site)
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

func lowestAccount(ctx context.Context, database *db.DB) (int64, error) {
	var id sql.NullInt64
	err := database.QueryRowContext(ctx, `SELECT min(id) FROM account`).Scan(&id)
	return id.Int64, err
}

func ownPersonalRows(ctx context.Context, database *db.DB, filesDir string) error {
	owner, err := lowestAccount(ctx, database)
	if err != nil {
		return err
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"me", "profile", "document", "qa", "said", "exclusion", "vacancy_seen", "application_form"} {
		res, err := tx.ExecContext(ctx, `UPDATE `+table+` SET account=? WHERE account IS NULL`, sql.NullInt64{Int64: owner, Valid: owner != 0})
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 && owner == 0 {
			return errors.New("Create an account first: sifty account add <login>")
		}
	}
	if owner != 0 {
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO account_setting (account, key, value) SELECT ?, key, value FROM settings WHERE key='active_profile'`, owner)
		if err == nil {
			_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE key='active_profile'`)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if old, kept := filepath.Join(filesDir, "me_photo"), filepath.Join(filesDir, strconv.FormatInt(owner, 10), "me_photo"); err == nil && owner != 0 {
		if _, statErr := os.Stat(old); statErr == nil {
			if _, keptErr := os.Stat(kept); keptErr != nil {
				err = errors.Join(os.MkdirAll(filepath.Dir(kept), 0700), os.Rename(old, kept))
			}
		}
	}
	return err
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

func sitesRecoveryText(broken string, err error) string {
	var refused source.SitesRefused
	return vocabRecoveryText("site descriptions", "sites.yaml", broken, errors.As(err, &refused), refused.Reason)
}

func formsRecoveryText(broken string, err error) string {
	var refused formread.Refused
	return vocabRecoveryText("form templates", "forms.yaml", broken, errors.As(err, &refused), refused.Reason)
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

func openLog(dataDir string, stderr io.Writer) (*slog.Logger, func(func() []string), func(), error) {
	logsDir := filepath.Join(dataDir, logDir)
	if err := os.MkdirAll(logsDir, 0700); err != nil {
		return nil, nil, nil, err
	}

	logPath := filepath.Join(logsDir, logFileName)

	if info, err := os.Stat(logPath); err == nil && info.Size() > logMaxBytes {
		rotated := filepath.Join(logsDir, logFileName+".1")
		os.Rename(logPath, rotated)
	}

	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, nil, nil, err
	}

	opts := &slog.HandlerOptions{Level: slog.LevelDebug}
	mask := &keyMask{}
	logger := slog.New(slog.NewMultiHandler(slog.NewTextHandler(maskedWriter{stderr, mask}, opts), slog.NewJSONHandler(maskedWriter{logFile, mask}, opts)))

	return logger, mask.setKeys, func() { logFile.Close() }, nil
}

func runRetention(ctx context.Context, j *runner.Job, cat *catalog.Catalog, database *db.DB, log *slog.Logger, now time.Time, maxAgeMonths int) error {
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

	modelCallCutoff := now.UTC().Add(-90 * 24 * time.Hour)
	if _, err := database.ExecContext(ctx, `DELETE FROM model_call WHERE created_at < ?`, modelCallCutoff.Format(time.RFC3339)); err != nil {
		return fmt.Errorf("retention: model_call: %w", err)
	}
	if err := auth.Purge(ctx, database, now); err != nil {
		return fmt.Errorf("retention: sessions: %w", err)
	}
	return nil
}

func due(now time.Time, r *runner.Runner, kind string, period time.Duration, never bool) bool {
	last, ok := r.Last(kind)
	return !ok && never || ok && now.After(last.Created.Add(period))
}

func queueShortlistChecks(ctx context.Context, now time.Time, r *runner.Runner, database *db.DB, gate modelSource) error {
	last, ok := r.Last("recompute_fit")
	if !ok || len(r.Active("recompute_fit", analysis.Kind, analysis.ReadKind)) > 0 || now.Before(last.Updated.Add(2*time.Minute)) || gate.Ready(models.NamedTask("shortlist_check").Work) != nil {
		return nil
	}
	return inbox.QueueDueChecks(ctx, database, func(kind, subject string) (int64, error) {
		if err := mayQueue(ctx, database, kind, subject); err != nil {
			return 0, err
		}
		return r.Enqueue(runner.Spec{Kind: kind, Subject: subject})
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
	CountSearch(ctx context.Context, class string, vacancy int64) error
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

func registerJobKinds(r *runner.Runner, database *db.DB, store *config.Store, gate modelSource, cat *catalog.Catalog, fetcher fetch.Fetcher, logger *slog.Logger, offline bool, now func() time.Time, forms formread.FormReader, search websearch.WebSearch) func() fit.Rules {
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
		Name:   shortlistcheck.Kind,
		Resume: true,
		Serial: true,
		Run: func(runCtx context.Context, j *runner.Job) error {
			return runShortlistCheck(runCtx, j, database,
				func(vid int64) models.Model {
					return gate.For(models.NamedTask("shortlist_check").Work, "background", vid)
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
			return runAnalyzeDocument(runCtx, j, database, gate.For(models.NamedTask("document_proposals").Work, "background"))
		},
	})

	answerer := func(vacancy int64) answer.Answerer {
		model := gate.For(models.NamedTask("draft_answers").Work, "background", vacancy)
		return answer.Coded{Data: answerData{database}, Rest: answer.Drafter{Model: memberModel{model, database}}}
	}
	r.Register(runner.Kind{
		Name: "classify_facts",
		Run: func(runCtx context.Context, j *runner.Job) error {
			account, err := strconv.ParseInt(j.Subject, 10, 64)
			if err != nil {
				return fmt.Errorf("classify_facts: bad subject %q: %w", j.Subject, err)
			}
			return candidate.ClassifyNew(runCtx, database, account, gate.For(models.NamedTask("classify_facts").Work, "background"), func(me candidate.MeData) func(string) string { return answer.Scrubber(privateTerms(me)) })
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
			return runRetention(runCtx, j, cat, database, logger, now(), store.Get().Collection.MaxAgeMonths)
		},
	})
	return rules
}
